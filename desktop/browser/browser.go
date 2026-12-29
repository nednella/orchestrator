// Package browser runs one browser per project and one window per thread.
package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nednella/orchestrator/internal/environ"
	"github.com/nednella/orchestrator/internal/thread"
)

const (
	defaultViewWidth  = 1280
	defaultViewHeight = 800
	consoleShown      = 20
	consolePublishGap = 500 * time.Millisecond
	browserStartLimit = 15 * time.Second
	callLimit         = 15 * time.Second
	stopLimit         = 5 * time.Second
	// dialogWait is how long a JavaScript dialog may stay open before orchestrator dismisses it: a dialog blocks every
	// call to its page, including the ones that would answer it.
	dialogWait  = 5 * time.Second
	dialogShown = 80
)

// BrowserState is what the front end shows of a thread's browser: the state of its active page.
type BrowserState struct {
	ID       string `json:"id"`
	Open     bool   `json:"open"`
	URL      string `json:"url"`
	Title    string `json:"title"`
	Loading  bool   `json:"loading"`
	Error    string `json:"error"`
	LoadedAt int64  `json:"loadedAt"` // unix ms the main frame last finished loading, 0 if it never has
	Pages    int    `json:"pages"`    // how many pages the thread has open; the rest of the state is of the active one
	// Console is the page's last few console errors, failed requests and dismissed dialogs, oldest first.
	Console []string `json:"console"`
}

// chromeForTesting is the browser orchestrator drives, relative to an Applications folder. Its bundle ID is its own: macOS
// sends a clicked link to any running copy of the default browser's app, so a copy orchestrator runs would catch the
// owner's links.
const chromeForTesting = "Google Chrome for Testing.app/Contents/MacOS/Google Chrome for Testing"

var errNoBrowser = errors.New("no Chrome for Testing found: run install.sh again, or set ORCHESTRATOR_BROWSER")

// findBrowser returns the browser to drive: ORCHESTRATOR_BROWSER, else Chrome for Testing in ~/Applications or
// /Applications, with env as the environment.
func findBrowser(env []string) string {
	if p := environ.Get(env, "ORCHESTRATOR_BROWSER"); p != "" {
		return p
	}
	dirs := []string{"/Applications"}
	if home := environ.Get(env, "HOME"); home != "" {
		dirs = append([]string{filepath.Join(home, "Applications")}, dirs...)
	}
	for _, dir := range dirs {
		p := filepath.Join(dir, chromeForTesting)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// Browsers runs one browser per project and one window per thread. ORCHESTRATOR_BROWSER_HEADLESS=1 starts the
// browser without windows, for tests. agentBrowser is the command the threads' agents drive their tab with.
type Browsers struct {
	dataDir      string
	binary       string
	agentBrowser string
	env          []string
	headless     bool
	emit         func(event string, payload any)
	dialogWait   time.Duration
	labelFor     func(id string) string // names the thread in its window's title
	onTabs       func()                 // a tab opened or closed
	launchMu     sync.Mutex
	portMu       sync.Mutex

	mu      sync.Mutex
	procs   map[string]*browserProc // by project key
	tabs    map[string]*tab         // by thread id
	opening map[string]*sync.Mutex  // by thread id: one Open at a time per thread
}

// New runs the browsers with their profiles under dataDir, and reads the environment env.
func New(dataDir string, emit func(string, any), env []string) *Browsers {
	return &Browsers{
		dataDir: dataDir, binary: findBrowser(env), agentBrowser: findAgentBrowser(env), env: env, headless: environ.Get(env, "ORCHESTRATOR_BROWSER_HEADLESS") == "1",
		emit: emit, dialogWait: dialogWait,
		labelFor: func(string) string { return "" }, onTabs: func() {},
		procs: map[string]*browserProc{}, tabs: map[string]*tab{}, opening: map[string]*sync.Mutex{},
	}
}

// Available says whether there is a browser to drive.
func (b *Browsers) Available() bool { return b != nil && b.binary != "" }

// Has says whether the thread has a tab.
func (b *Browsers) Has(id string) bool {
	if b == nil {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tabs[id] != nil
}

// PIDs are the processes of the browsers that run.
func (b *Browsers) PIDs() []int {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var pids []int
	for _, p := range b.procs {
		pids = append(pids, p.pid)
	}
	return pids
}

// browserProc is one project's browser: started by this app, or reclaimed in start when a run of it was left
// behind.
type browserProc struct {
	key  string
	pid  int
	port int
	gone chan struct{} // closed when the process has ended

	mu  sync.Mutex
	cdp *cdp // the connection in use; a dropped one is replaced by reconnect

	tabs int // guarded by Browsers.mu
}

func (p *browserProc) conn() *cdp {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.cdp
}

func (p *browserProc) setConn(c *cdp) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.cdp = c
}

// tab is one thread's browser: the pages it owns, and the state the front end shows.
type tab struct {
	b      *Browsers
	proc   *browserProc
	id     string
	prefix string // what the title script puts before a page's title

	mu        sync.Mutex
	state     BrowserState
	pages     []*page     // oldest first
	recent    []string    // the last consoleShown lines, from every page
	recentPub *time.Timer // set while a coalesced publish of recent is pending
}

func (t *tab) snapshotState() BrowserState {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.state
	st.Console = slices.Clone(t.recent)
	if st.Console == nil {
		st.Console = []string{}
	}
	return st
}

// publish sends the tab's state to the front end.
func (t *tab) publish() { t.b.emit("browser:state", t.snapshotState()) }

func (t *tab) logConsole(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.recent = append(t.recent, line)
	if len(t.recent) > consoleShown {
		t.recent = t.recent[len(t.recent)-consoleShown:]
	}
	// A noisy page would otherwise publish a state event per line.
	if t.recentPub == nil {
		t.recentPub = time.AfterFunc(consolePublishGap, func() {
			t.mu.Lock()
			t.recentPub = nil
			t.mu.Unlock()
			t.publish()
		})
	}
}

// start launches the project's browser unless it runs already.
func (b *Browsers) start(ctx context.Context, key string) (*browserProc, error) {
	b.launchMu.Lock()
	defer b.launchMu.Unlock()
	b.mu.Lock()
	p := b.procs[key]
	b.mu.Unlock()
	if p != nil {
		return p, nil
	}
	if b.binary == "" {
		return nil, errNoBrowser
	}
	profile := filepath.Join(b.dataDir, key, "browser")
	if err := os.MkdirAll(profile, 0o700); err != nil {
		return nil, fmt.Errorf("creating the browser profile: %w", err)
	}
	if p := b.reclaim(ctx, key, profile); p != nil {
		b.mu.Lock()
		b.procs[key] = p
		b.mu.Unlock()
		return p, nil
	}
	stopStrayBrowser(profile)
	// A browser that ended with pages open restores them at its next start, into the first thread's window, which
	// then adopts them as its own.
	if err := os.RemoveAll(filepath.Join(profile, "Default", "Sessions")); err != nil {
		return nil, fmt.Errorf("clearing the browser's last session: %w", err)
	}
	port, err := b.launchPort(key)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(b.binary, b.launchArgs(profile, port)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("starting the browser: %w", err)
	}
	p = &browserProc{key: key, pid: cmd.Process.Pid, port: port, gone: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.gone)
		b.exited(p)
	}()
	if err := b.connect(ctx, p); err != nil {
		p.kill()
		return nil, err
	}
	b.mu.Lock()
	b.procs[key] = p
	b.mu.Unlock()
	return p, nil
}

// reclaim takes over a browser that still runs on the profile and answers on the project's saved port: one this app
// forgot when its connection dropped and could not be made again in time. Its windows are matched to threads by
// their labels when each thread next opens its browser.
func (b *Browsers) reclaim(ctx context.Context, key, profile string) *browserProc {
	pid, running := lockedPID(profile)
	port := b.savedPort(key)
	if !running || port == 0 {
		return nil
	}
	if _, err := endpoint(port); err != nil {
		return nil
	}
	p := &browserProc{key: key, pid: pid, port: port, gone: make(chan struct{})}
	if err := b.connect(ctx, p); err != nil {
		log.Printf("orchestrator: the browser of %s (pid %d) answers on port %d but could not be reconnected: %v", key, pid, port, err)
		return nil
	}
	go func() {
		for processRuns(pid) {
			time.Sleep(500 * time.Millisecond)
		}
		close(p.gone)
		b.exited(p)
	}()
	log.Printf("orchestrator: reconnected to the browser of %s (pid %d) that was left running", key, pid)
	return p
}

func processRuns(pid int) bool { return syscall.Kill(pid, 0) == nil }

// connect dials the browser once it answers on its port, asks it for its targets, and has reconnect remake the
// connection when it drops.
func (b *Browsers) connect(ctx context.Context, p *browserProc) error {
	wsURL, err := waitForEndpoint(ctx, p.port, p.gone)
	if err != nil {
		return err
	}
	c, err := dialCDP(ctx, wsURL, func(sessionID, method string, params json.RawMessage) { b.event(p, sessionID, method, params) })
	if err != nil {
		return err
	}
	// Set before the browser is asked for its targets: their events reach the pages over this connection.
	p.setConn(c)
	if _, err := c.call(ctx, "", "Target.setDiscoverTargets", map[string]any{"discover": true}); err != nil {
		c.close()
		return err
	}
	go func() {
		<-c.done
		b.reconnect(p, c)
	}()
	return nil
}

// reconnect remakes a connection the browser dropped, as after the Mac slept, and attaches the threads' pages again:
// the browser keeps running with every window, and the pages keep their target ids. A browser that does not answer
// in time is forgotten; the next start ends it as a stray if it still does not answer, and reclaims it if it does.
func (b *Browsers) reconnect(p *browserProc, dropped *cdp) {
	b.launchMu.Lock()
	defer b.launchMu.Unlock()
	b.mu.Lock()
	current := b.procs[p.key] == p
	b.mu.Unlock()
	if !current || p.conn() != dropped {
		return
	}
	dropped.close()
	b.mu.Lock()
	var tabs []*tab
	for _, t := range b.tabs {
		if t.proc == p {
			tabs = append(tabs, t)
		}
	}
	b.mu.Unlock()
	for _, t := range tabs {
		t.mu.Lock()
		for _, pg := range t.pages {
			pg.detach()
		}
		t.mu.Unlock()
	}
	ctx, cancel := context.WithTimeout(context.Background(), browserStartLimit)
	defer cancel()
	if err := b.connect(ctx, p); err != nil {
		select {
		case <-p.gone:
		default:
			log.Printf("orchestrator: forgetting the browser of %s (pid %d): its connection dropped and %v", p.key, p.pid, err)
			b.exited(p)
		}
		for _, t := range tabs {
			for _, pg := range t.pagesCopy() {
				t.drop(pg)
			}
		}
		return
	}
	for _, t := range tabs {
		for _, pg := range t.pagesCopy() {
			if err := t.attach(ctx, pg); err != nil {
				t.drop(pg)
			}
		}
		if len(t.pagesCopy()) == 0 {
			b.Close(ctx, t.id)
			continue
		}
		t.refreshAll(ctx)
		t.change(func() {})
	}
	log.Printf("orchestrator: reconnected to the browser of %s (pid %d) after its connection dropped", p.key, p.pid)
}

func (b *Browsers) launchArgs(profile string, port int) []string {
	// macOS blocks a child of orchestrator that writes into an app bundle and reports it as "orchestrator was prevented from
	// modifying apps". Brave's updater installs into Brave's bundle, and the code sign clone that Chromium makes at
	// each start hard-links the bundle's executable. Other browsers ignore the Brave flag.
	// A new profile asks the login keychain for its key, which a browser under the tmux server cannot reach, so macOS
	// shows "Keychain Not Found". The profile is the agents' own, so a fixed key is safe.
	args := []string{"--remote-debugging-port=" + strconv.Itoa(port), "--user-data-dir=" + profile, "--no-first-run", "--no-default-browser-check",
		"--disable-brave-update", "--disable-features=MacAppCodeSignClone", "--use-mock-keychain"}
	if b.headless {
		return append(args, "--headless=new", "--hide-scrollbars", "about:blank")
	}
	// Without these a window hidden behind others stops painting and running timers, and agent screenshots hang.
	return append(args, "--disable-backgrounding-occluded-windows", "--disable-renderer-backgrounding",
		"--disable-background-timer-throttling", "--no-startup-window", "--hide-crash-restore-bubble")
}

// Port is the project's remote debugging port: the one saved for it, else a free one it saves now, 0 when that fails.
// It starts no browser, so a thread can name the port in its agent's tool config before the first page opens.
func (b *Browsers) Port(key string) int {
	b.portMu.Lock()
	defer b.portMu.Unlock()
	if port := b.savedPort(key); port != 0 {
		return port
	}
	port, err := freePort()
	if err != nil || b.savePort(key, port) != nil {
		return 0
	}
	return port
}

// launchPort is the port the project's browser listens on at this start: the saved one, unless something else holds
// it now, then a new one that is saved instead.
func (b *Browsers) launchPort(key string) (int, error) {
	b.portMu.Lock()
	defer b.portMu.Unlock()
	if port := b.savedPort(key); port != 0 && portFree(port) {
		return port, nil
	}
	port, err := freePort()
	if err != nil {
		return 0, fmt.Errorf("finding a port for the browser: %w", err)
	}
	if err := b.savePort(key, port); err != nil {
		return 0, err
	}
	return port, nil
}

func (b *Browsers) portFile(key string) string { return filepath.Join(b.dataDir, key, "browser-port") }

func (b *Browsers) savedPort(key string) int {
	data, err := os.ReadFile(b.portFile(key))
	if err != nil {
		return 0
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || port < portMin || port > portMax {
		return 0
	}
	return port
}

func (b *Browsers) savePort(key string, port int) error {
	if err := os.MkdirAll(filepath.Dir(b.portFile(key)), 0o700); err != nil {
		return fmt.Errorf("saving the browser port: %w", err)
	}
	return os.WriteFile(b.portFile(key), []byte(strconv.Itoa(port)+"\n"), 0o600)
}

// The ports sit below the range the system gives to outgoing connections, so one of them stays free between runs.
const (
	portMin = 20000
	portMax = 29999
)

// portFree dials the port, since a probe that listened on it would itself hold it: a process the app starts at that
// moment has a copy of the listener until its exec, also after the app closed its own.
func portFree(port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), time.Second)
	if err == nil {
		_ = conn.Close()
	}
	return errors.Is(err, syscall.ECONNREFUSED)
}

func freePort() (int, error) {
	for range 100 {
		if port := portMin + rand.IntN(portMax-portMin+1); portFree(port) {
			return port, nil
		}
	}
	return 0, errors.New("no free port")
}

// endpoint asks the browser on port for the websocket to its protocol.
func endpoint(port int) (string, error) {
	client := &http.Client{Timeout: time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) + "/json/version")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var info struct {
		WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&info); err != nil {
		return "", err
	}
	if info.WebSocketDebuggerURL == "" {
		return "", errors.New("the browser named no websocket")
	}
	return info.WebSocketDebuggerURL, nil
}

// waitForEndpoint polls the browser on port until it names the websocket to its protocol.
func waitForEndpoint(ctx context.Context, port int, gone <-chan struct{}) (string, error) {
	deadline := time.After(browserStartLimit)
	for {
		if wsURL, err := endpoint(port); err == nil {
			return wsURL, nil
		}
		select {
		case <-gone:
			return "", errors.New("the browser stopped at start; is its profile in use by another copy?")
		case <-deadline:
			return "", errors.New("the browser did not start in time")
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// stop asks the browser to quit, so it writes its profile out, and kills it only if it has not gone within stopLimit.
func (p *browserProc) stop() {
	if c := p.conn(); c != nil {
		ctx, cancel := context.WithTimeout(context.Background(), stopLimit)
		defer cancel()
		_, _ = c.call(ctx, "", "Browser.close", nil)
		select {
		case <-p.gone:
		case <-ctx.Done():
		}
	}
	p.kill()
}

func (p *browserProc) kill() {
	// The whole group: the browser's helper processes go with it.
	_ = syscall.Kill(-p.pid, syscall.SIGKILL)
	if c := p.conn(); c != nil {
		c.close()
	}
}

// exited forgets a browser that stopped and marks its tabs closed.
func (b *Browsers) exited(p *browserProc) {
	b.mu.Lock()
	if b.procs[p.key] == p {
		delete(b.procs, p.key)
	}
	var lost []*tab
	for id, t := range b.tabs {
		if t.proc == p {
			lost = append(lost, t)
			delete(b.tabs, id)
		}
	}
	b.mu.Unlock()
	for _, t := range lost {
		t.mu.Lock()
		t.state.Open = false
		for _, pg := range t.pages {
			pg.stopDialog()
		}
		t.mu.Unlock()
		t.publish()
	}
	if len(lost) > 0 {
		b.onTabs()
	}
}

// openLock is the lock that keeps two Opens of one thread from each making a tab.
func (b *Browsers) openLock(id string) *sync.Mutex {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.opening[id] == nil {
		b.opening[id] = &sync.Mutex{}
	}
	return b.opening[id]
}

// Open gives the thread a browser with one page, starting the project's browser if needed, and goes to url when it
// is not empty. When the first page cannot be opened the page stays, and Open returns the state with the error.
func (b *Browsers) Open(ctx context.Context, id, url string) (BrowserState, error) {
	lock := b.openLock(id)
	lock.Lock()
	defer lock.Unlock()
	if t := b.tab(id); t != nil {
		if url != "" {
			if err := b.Goto(ctx, id, url); err != nil {
				return BrowserState{}, err
			}
		}
		return t.snapshotState(), nil
	}
	key := thread.ProjectKey(id)
	p, err := b.start(ctx, key)
	if err != nil {
		return BrowserState{ID: id, Error: err.Error()}, err
	}
	t := &tab{b: b, proc: p, id: id, prefix: windowLabel(b.labelFor(id)), state: BrowserState{ID: id, Open: true, URL: "about:blank"}}
	targets := b.labelledTargets(ctx, p, t.prefix)
	if len(targets) == 0 {
		target := map[string]any{"url": "about:blank", "newWindow": true, "background": true, "width": defaultViewWidth, "height": defaultViewHeight}
		raw, err := p.conn().call(ctx, "", "Target.createTarget", target)
		if err != nil {
			b.stopIfIdle(p)
			return BrowserState{}, err
		}
		var created struct {
			TargetID string `json:"targetId"`
		}
		_ = json.Unmarshal(raw, &created)
		targets = []string{created.TargetID}
	}
	for _, targetID := range targets {
		t.pages = append(t.pages, t.newPage(targetID))
	}
	t.state.Pages = len(t.pages)
	b.mu.Lock()
	b.tabs[id] = t
	p.tabs++
	b.mu.Unlock()
	b.onTabs()

	for _, pg := range t.pagesCopy() {
		if err := t.attach(ctx, pg); err != nil {
			b.Close(ctx, id)
			return BrowserState{}, err
		}
	}
	if err := b.bindAgent(ctx, id, targets[0]); err != nil {
		log.Printf("orchestrator: %v", err)
	}
	go t.watch()
	if url != "" {
		if err := b.Goto(ctx, id, url); err != nil {
			t.publish()
			return t.snapshotState(), err
		}
	}
	t.publish()
	return t.snapshotState(), nil
}

// labelledTargets are the pages that carry the thread's label in their title and belong to no thread: the windows
// of a thread that the app lost track of, in a browser that start reclaimed.
func (b *Browsers) labelledTargets(ctx context.Context, p *browserProc, prefix string) []string {
	raw, err := p.conn().call(ctx, "", "Target.getTargets", nil)
	if err != nil {
		return nil
	}
	var res struct {
		TargetInfos []targetInfo `json:"targetInfos"`
	}
	if json.Unmarshal(raw, &res) != nil {
		return nil
	}
	var ids []string
	for _, info := range res.TargetInfos {
		labelled := info.Title == prefix || strings.HasPrefix(info.Title, prefix+" ")
		if info.Type == "page" && labelled && b.pageOfTarget(info.TargetID) == nil {
			ids = append(ids, info.TargetID)
		}
	}
	return ids
}

// windowLabel is the bracketed label before a window's title. Whitespace is collapsed the way document.title
// collapses it, so the label read back from the page still matches and pageTitle can strip it.
func windowLabel(label string) string {
	return "[" + strings.Join(strings.Fields(label), " ") + "]"
}

// titleScript keeps prefix before the page's document title, and is the whole title when the page has none.
func titleScript(prefix string) string {
	quoted, _ := json.Marshal(prefix)
	return `(() => {
  if (window !== top) return
  const prefix = ` + string(quoted) + `
  const watch = () => observer.observe(document, { subtree: true, childList: true, characterData: true })
  const apply = () => {
    const own = document.title === prefix ? '' : document.title.startsWith(prefix + ' ') ? document.title.slice(prefix.length + 1) : document.title
    const want = own ? prefix + ' ' + own : prefix
    if (document.title === want) return
    // Unwatched while writing, so a title that reads back different from what was set cannot retrigger apply forever.
    observer.disconnect()
    document.title = want
    watch()
  }
  const observer = new MutationObserver(apply)
  watch()
  apply()
})()`
}

// pageTitle is the title the page set, without the label the window shows before it.
func (t *tab) pageTitle(title string) string {
	if t.prefix == "" {
		return title
	}
	if title == t.prefix {
		return ""
	}
	return strings.TrimPrefix(title, t.prefix+" ")
}

func (b *Browsers) tab(id string) *tab {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tabs[id]
}

func (b *Browsers) need(id string) (*tab, error) {
	if t := b.tab(id); t != nil {
		return t, nil
	}
	return nil, errors.New("this thread has no browser tab yet")
}

// State is the thread's tab state; a thread without a tab reports it closed.
func (b *Browsers) State(id string) BrowserState {
	if t := b.tab(id); t != nil {
		return t.snapshotState()
	}
	return BrowserState{ID: id, Console: []string{}}
}

// webAddress turns what the user typed into an address the browser can open.
func webAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", errors.New("no address")
	}
	if strings.HasPrefix(strings.ToLower(s), "javascript:") {
		return "", errors.New("javascript: addresses are not allowed")
	}
	if strings.Contains(s, "://") || strings.HasPrefix(s, "about:") || strings.HasPrefix(s, "data:") {
		return s, nil
	}
	host := s
	if i := strings.IndexAny(host, "/?#"); i >= 0 {
		host = host[:i]
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	if host == "localhost" || strings.HasSuffix(host, ".local") || net.ParseIP(strings.Trim(host, "[]")) != nil {
		return "http://" + s, nil
	}
	return "https://" + s, nil
}

// Goto starts loading an address in the thread's active page.
func (b *Browsers) Goto(ctx context.Context, id, address string) error {
	t, err := b.need(id)
	if err != nil {
		return err
	}
	pg, err := t.activePage()
	if err != nil {
		return err
	}
	return pg.goTo(ctx, address)
}

// Show brings the window of the thread's active page to the front.
func (b *Browsers) Show(ctx context.Context, id string) error {
	t, err := b.need(id)
	if err != nil {
		return err
	}
	pg, err := t.refreshActive(ctx)
	if err != nil {
		return err
	}
	return pg.activate(ctx)
}

// Close closes all the thread's pages, and stops the project's browser when no other thread has a window in it. The
// thread's agent-browser is left bound to no tab, its daemon stopped; with no window, only when the daemon runs, so a
// thread that never ran agent-browser runs no agent-browser close.
func (b *Browsers) Close(ctx context.Context, id string) {
	b.mu.Lock()
	t := b.tabs[id]
	delete(b.tabs, id)
	b.mu.Unlock()
	if t != nil || b.agentRuns(id) {
		if err := b.bindAgent(ctx, id, ""); err != nil {
			log.Printf("orchestrator: %v", err)
		}
	}
	if t == nil {
		return
	}
	t.mu.Lock()
	pages := slices.Clone(t.pages)
	t.mu.Unlock()
	for _, pg := range pages {
		_, _ = t.proc.conn().call(ctx, "", "Target.closeTarget", map[string]any{"targetId": pg.targetID})
	}
	t.mu.Lock()
	t.state.Open = false
	for _, pg := range pages {
		pg.stopDialog()
	}
	t.mu.Unlock()
	t.publish()
	b.onTabs()

	b.mu.Lock()
	t.proc.tabs--
	b.mu.Unlock()
	b.stopIfIdle(t.proc)
}

// stopIfIdle stops the browser when no thread has a window in it.
func (b *Browsers) stopIfIdle(p *browserProc) {
	b.mu.Lock()
	// Forgotten before it stops, so an Open meanwhile starts a new browser rather than reuse this one.
	idle := p.tabs <= 0 && b.procs[p.key] == p
	if idle {
		delete(b.procs, p.key)
	}
	b.mu.Unlock()
	if idle {
		p.stop()
	}
}

// CloseAll stops every thread's agent-browser daemon and every browser: the app is quitting.
func (b *Browsers) CloseAll() {
	b.stopAgents()
	b.mu.Lock()
	procs := slices.Collect(maps.Values(b.procs))
	// Forgotten first, so reconnect does not take a stopping browser for one that dropped its connection.
	clear(b.procs)
	b.mu.Unlock()
	for _, p := range procs {
		p.stop()
		<-p.gone
	}
}

// Screenshot returns a PNG of the viewport or the whole page of the thread's active page.
func (b *Browsers) Screenshot(ctx context.Context, id string, full bool) ([]byte, error) {
	t, err := b.need(id)
	if err != nil {
		return nil, err
	}
	pg, err := t.refreshActive(ctx)
	if err != nil {
		return nil, err
	}
	params := map[string]any{"format": "png"}
	if full {
		raw, err := pg.call(ctx, "Page.getLayoutMetrics", nil)
		if err != nil {
			return nil, err
		}
		var m struct {
			Size struct {
				Width  float64 `json:"width"`
				Height float64 `json:"height"`
			} `json:"cssContentSize"`
		}
		if err := json.Unmarshal(raw, &m); err != nil || m.Size.Width == 0 {
			return nil, errors.New("could not measure the page")
		}
		params["clip"] = map[string]any{"x": 0, "y": 0, "width": m.Size.Width, "height": min(m.Size.Height, 16000), "scale": 1}
		params["captureBeyondViewport"] = true
	}
	raw, err := pg.call(ctx, "Page.captureScreenshot", params)
	if err != nil {
		return nil, err
	}
	var shot struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(raw, &shot); err != nil {
		return nil, fmt.Errorf("reading the screenshot: %w", err)
	}
	data, err := base64.StdEncoding.DecodeString(shot.Data)
	if err != nil {
		return nil, fmt.Errorf("decoding the screenshot: %w", err)
	}
	return data, nil
}

// lockedPID is the process the profile's lock names, and whether it still runs on this profile.
func lockedPID(profile string) (pid int, running bool) {
	target, err := os.Readlink(filepath.Join(profile, "SingletonLock"))
	if err != nil {
		return 0, false
	}
	i := strings.LastIndexByte(target, '-')
	pid, err = strconv.Atoi(target[i+1:])
	if i < 0 || err != nil || pid <= 1 {
		return 0, false
	}
	cmdline, err := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "command=").Output()
	return pid, err == nil && strings.Contains(string(cmdline), "--user-data-dir="+profile)
}

// stopStrayBrowser ends a browser that an earlier run of the app left on the profile (the app was killed
// without stopping it), and clears its lock.
func stopStrayBrowser(profile string) {
	if pid, running := lockedPID(profile); running {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
		_ = syscall.Kill(pid, syscall.SIGKILL)
		time.Sleep(200 * time.Millisecond)
	}
	for _, f := range []string{"SingletonLock", "SingletonSocket", "SingletonCookie"} {
		_ = os.Remove(filepath.Join(profile, f))
	}
}

// StopStrays ends the browsers that an earlier run of the app left on any project's profile. Left alone, one runs
// until its project opens a browser again, with the launch flags of the app that started it.
func (b *Browsers) StopStrays() {
	profiles, _ := filepath.Glob(filepath.Join(b.dataDir, "*", "browser"))
	for _, profile := range profiles {
		stopStrayBrowser(profile)
	}
}

// Hook sets what the browsers ask of the app: the label that names a thread in its window's title, and a nudge when
// a tab opens or closes.
func (b *Browsers) Hook(labelFor func(id string) string, onTabs func()) {
	b.labelFor, b.onTabs = labelFor, onTabs
}

// Eval runs JavaScript in the thread's page and returns its JSON result.
func (b *Browsers) Eval(ctx context.Context, id, js string) (string, error) {
	t, err := b.need(id)
	if err != nil {
		return "", err
	}
	raw, err := t.eval(ctx, js)
	return string(raw), err
}

// SetDialogWait sets how long a JavaScript dialog may stay open before it is dismissed.
func (b *Browsers) SetDialogWait(d time.Duration) { b.dialogWait = d }
