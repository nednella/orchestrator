// Package threads tracks the agents in the private tmux server: their state, their pull requests and their clean-up.
package threads

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nednella/orchestrator/desktop/github"
	"github.com/nednella/orchestrator/desktop/internal/media"
	"github.com/nednella/orchestrator/desktop/internal/run"
	"github.com/nednella/orchestrator/desktop/internal/scoped"
	"github.com/nednella/orchestrator/desktop/internal/warn"
	"github.com/nednella/orchestrator/internal/activity"
	"github.com/nednella/orchestrator/internal/agent"
	"github.com/nednella/orchestrator/internal/agents"
	"github.com/nednella/orchestrator/internal/atomicfile"
	"github.com/nednella/orchestrator/internal/bus"
	"github.com/nednella/orchestrator/internal/chat"
	"github.com/nednella/orchestrator/internal/control"
	"github.com/nednella/orchestrator/internal/environ"
	"github.com/nednella/orchestrator/internal/folder"
	"github.com/nednella/orchestrator/internal/host"
	"github.com/nednella/orchestrator/internal/mcp"
	"github.com/nednella/orchestrator/internal/procs"
	"github.com/nednella/orchestrator/internal/project"
	"github.com/nednella/orchestrator/internal/prompts"
	"github.com/nednella/orchestrator/internal/term"
	"github.com/nednella/orchestrator/internal/thread"
	"github.com/nednella/orchestrator/internal/usage"
	"github.com/nednella/orchestrator/internal/util"
)

const (
	defaultPollEvery  = 2 * time.Second
	defaultStopSettle = time.Second // Claude Code may write a turn's last reply just after the turn's end
	tmuxTimeout       = 5 * time.Second
	defaultTitle      = "agent"
	endedSettle       = 15 * time.Second // a state file this fresh may belong to a thread tmux has not listed yet
	startCols         = 120
	startRows         = 32
	hostWait          = 10 * time.Second       // for a new thread's host to listen
	sessionWait       = 30 * time.Second       // for the session of an agent that opens it before it takes a message
	hostTry           = 500 * time.Millisecond // before a look whether that host has ended already
	hostStarting      = 3 * time.Second        // for a host that is still starting to listen, before a later message is dropped
)

var (
	errNotThread = errors.New("the shell is not a thread")
)

// Thread is one agent as the front end sees it.
type Thread struct {
	ID      string `json:"id"`
	Project string `json:"project"` // the key of the project the thread belongs to
	N       int    `json:"n"`
	Title   string `json:"title"`
	Agent
	State       thread.State  `json:"state"`
	Detail      string        `json:"detail"`
	LastEventAt int64         `json:"lastEventAt"`
	CreatedAt   int64         `json:"createdAt"` // when the thread first started
	Issue       int           `json:"issue"`
	Access      thread.Access `json:"access"`
	Action      string        `json:"action"` // the queue action the thread was started with, "" when none
	ForkOf      string        `json:"forkOf"` // the thread this one was forked from, "" when none
	ForkAt      string        `json:"forkAt"` // the uuid of the reply the fork's chat was cut at, "" when none
	Pin         string        `json:"pin"`    // the order key of the owner's pin, the smallest first; "" when not pinned
	Side        bool          `json:"side"`   // a side chat of the thread ForkOf names: it shows only in that thread's panel
	Grant       thread.Access `json:"grant"`  // set only for an orchestrator, which runs Read: the most access a thread it starts may have
	Parent      string        `json:"parent"` // the thread that delegated to this one, "" for a thread the owner started
	Model       string        `json:"model"`  // the model the agent runs: the start choice until its first turn, then what it used last; "" when unknown
	Effort      string        `json:"effort"` // the effort the agent runs, kept like Model; "" when unknown
	Fast        bool          `json:"fast"`   // the agent runs in its faster mode
	Evidence    int           `json:"evidence"`
	Browser     bool          `json:"browser"`

	Branch        string        `json:"branch"`
	Worktree      string        `json:"worktree"`
	PR            *PR           `json:"pr"`
	Git           *BranchStatus `json:"git"` // nil when git cannot read the branch
	PRAttention   string        `json:"prAttention"`
	Cleanup       string        `json:"cleanup"`
	CleanupReason string        `json:"cleanupReason"`

	Tokens   int64   `json:"tokens"`   // what its agent and its descendants' agents used, 0 when not known
	Cost     float64 `json:"cost"`     // what those tokens cost at list prices, in US dollars
	Unpriced int64   `json:"unpriced"` // how many of the tokens have no known price, which Cost leaves out

	Memory int64 `json:"memory"` // bytes held by the processes of the thread and its descendants, each rounded up; 0 when not known

	Subagents int `json:"subagents"` // the tasks other than shells that its Claude runs in the background, which a settle stops

	WorkingSince int64 `json:"workingSince"` // when the stretch of work it shows began, in unix ms; 0 unless its state is working

	Start        StartState `json:"start"`        // "" once the thread runs; else how far its start has got, while its row is shown as working or waiting
	StartError   string     `json:"startError"`   // why the start failed, "" unless Start is failed
	FirstMessage string     `json:"firstMessage"` // the message the thread starts with, shown as sent while it starts; "" when none
	FirstFiles   []string   `json:"firstFiles"`   // the paths of the images that go with it; [] when none
	Setup        SetupState `json:"setup"`        // the thread's set-up command: "running", or "failed" when it exited with a code other than 0; "" when it did not run or ended well
	SetupExit    int        `json:"setupExit"`    // the exit code of a failed set-up command
	SetupProblem string     `json:"setupProblem"` // why a set-up command that could not start did not
	SetupShell   string     `json:"setupShell"`   // the terminal the set-up command runs in, which stays open for a failed one
	StartQueue   []string   `json:"startQueue"`   // what the owner sent while it started, which the agent gets after the first message; [] when none
}

// Agent is what the front end knows of the agent a thread runs: its name, its name in a sentence for the owner, and the
// features it has.
type Agent struct {
	Provider     string             `json:"provider"`
	Label        string             `json:"providerLabel"`
	Capabilities agent.Capabilities `json:"capabilities"`
}

// agentOf is the agent of the name a thread keeps. One this build does not know has no features.
func (s *Threads) agentOf(name string) Agent {
	p, err := s.agents.Named(name)
	if err != nil {
		return Agent{Provider: name, Label: name}
	}
	return Agent{Provider: p.Name(), Label: p.Label(), Capabilities: p.Capabilities()}
}

// Agents are the agents a thread can run, the default first. Another one is left out while its command is not installed.
func (s *Threads) Agents() []Agent {
	var list []Agent
	for _, p := range s.agents.Installed() {
		list = append(list, s.agentOf(p.Name()))
	}
	return list
}

// modelsWait is how long an agent may take to give its models.
const modelsWait = 5 * time.Second

// Models are the models the model menu offers for the agent provider. They come one agent at a time, so a slow agent
// holds up no other, and one that fails is not taken for one with no models.
func (s *Threads) Models(ctx context.Context, provider string) ([]agent.Model, error) {
	p, err := s.agents.Named(provider)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, modelsWait)
	defer cancel()
	models, err := p.Models(ctx)
	if err != nil {
		log.Printf("orchestrator: the models of %s: %v", p.Label(), err)
		var notReady *agent.NotReady
		if errors.As(err, &notReady) {
			return nil, notReady
		}
		return nil, fmt.Errorf("%s did not give its models", p.Label())
	}
	models = append([]agent.Model{}, models...)
	for i, m := range models {
		models[i].Efforts = append([]agent.Effort{}, m.Efforts...)
	}
	return models, nil
}

// Project is a project as the front end sees it.
type Project struct {
	Key   string `json:"key"` // the project's key, as in the project field of events and in thread ids
	Name  string `json:"name"`
	Dir   string `json:"dir"`
	Repo  string `json:"repo"`
	Color string `json:"color"` // the colour of its tile, one of project.Colors or a hue from 0 to 359; "" for a project the config does not hold
}

// Threads tracks the agents in the private tmux server and tells the front end when they change.
type Threads struct {
	tmux       *term.Tmux
	pollEvery  time.Duration // how often tmux is listed
	stopSettle time.Duration // how long after a turn's end its usage is counted
	agents     agents.Registry
	binary     string
	run        run.Runner
	stateDir   string
	localDir   string
	emit       func(event string, payload any)
	warn       *warn.Warnings

	createMu  sync.Mutex           // one creation, or one refresh of the list from tmux, at a time: a list read before a creation must not be applied after it
	stateRead map[string]fileStamp // each state file as the last refresh read it, under createMu
	shellMu   sync.Mutex           // one shell check-and-create at a time: two callers at once would both find no shell and start two
	issueMu   sync.Mutex           // one issue check-and-create at a time: two starts at once would both find no thread and start two
	childMu   sync.Mutex           // one child check-and-create at a time: two delegations at once would both pass the limits
	sideMu    sync.Mutex           // one side chat start at a time
	treeMu    sync.Mutex           // one new thread picks its branch and makes its worktree at a time

	settling map[string]chan struct{} // under mu, the threads a settle stops now, each closed once that settle ends: one settle of a thread at a time

	shellStart map[thread.Name]time.Time // under mu, when startShell added each shell it started since a refresh's list was read

	mu         sync.Mutex
	ctx        context.Context
	project    project.Project
	configured ProjectList
	activity   Activity
	closeTerm  func(id string)
	evidence   Evidence
	browsers   Browsers
	github     GitHub
	awake      Awake
	keepAwake  func() bool
	editorApp  func() string
	newPlace   func() string
	info       []term.Info              // the live threads under a host, and those that are still starting
	setups     map[string]*setupRun     // under mu, the set-up command of each thread that runs one or whose command failed
	quitWait   time.Duration            // how long a quit waits for them
	deletes    sync.WaitGroup           // the deletes that run, which a quit lets end first
	deleteWait map[string]chan struct{} // under mu, for each thread a delete runs for, the channel closed when that delete ends
	hidden     map[string]bool          // under mu, the threads a delete takes off the list before it has run
	forgetting map[string]string        // under mu, by key, the name of each project a Forget runs for, which is off the rail
	starting   map[string]*starting     // under mu, the threads whose start runs or failed, until their agent runs and has its first message
	shells     []term.Shell             // every project's shells
	sentShells map[string][]Shell       // by project key, the shells last sent
	known      map[string]term.Info     // the last info of every thread seen, for when it ends
	afterList  func()                   // see AfterList
	ended      map[string]*endedThread  // settled threads, whose tmux session is gone, until deleted
	nums       map[string]int           // the number each thread shows: its state file's
	lastNum    map[string]int           // the highest number given or recorded in each project
	deleted    map[string]bool          // the threads the owner deleted in this run: nothing brings them back
	deleting   map[string]bool          // the threads a delete runs for: they are not woken, forked or given children
	waking     map[string]chan struct{} // the threads a wake runs for, each closed once that wake ends: one wake of a thread at a time, and no clean-up starts on them
	records    map[string]thread.Record
	cwds       map[string]string // the working directory each thread's last event reported
	seen       map[string]thread.State
	history    map[string][]thread.Change
	loaded     bool                // the first refresh is in, so later changes may raise attention
	synced     bool                // the first refresh is synced, so a thread seen from now on is a new one
	lastSent   map[string][]Thread // by project key
	lastProjs  []Project
	lastIssues string
	life       *Lifecycle
	made       *madeTrees
	pins       *pinStore
	procs      *procs.Table
	repoOf     func(dir string) string
	onIssues   func()
	wakes      map[string][]heldPrompt  // what waits for each thread to take it, oldest first: its PR's commands, each once, and the messages threads told it
	afterTurn  map[string][]func()      // what waits for a thread's turn to end or the thread to go, oldest first: the settle after its PR merged or closed
	slept      func(id string)          // hears of each thread that stopped running or was found asleep; OnSlept sets it before Run
	onDelete   func(id string)          // hears of each thread deleted; OnDelete sets it before Run
	found      []string                 // the threads a Refresh took in as asleep, for slept to hear of once it ends
	readers    map[string]*reader       // each thread's transcript reader
	spent      map[string]usage.Tokens  // what each thread's agent used
	usageReads atomic.Int64             // how many times countUsage ran, which a test counts
	held       map[string]int64         // the memory each live thread held at the last sample
	delivering map[string]bool          // the threads whose held prompts, or a message told to them, are being sent now
	idling     map[string]bool          // the threads SettleIdle puts to sleep now: what they are told waits until they sleep
	keepWindow map[string]bool          // the threads SettleIdle put to sleep, until sync sees them go: their browser window stays open for the owner
	tokens     map[string]string        // the SHA-256, in hex, of the token each thread's host was last started with
	refused    map[refusedFlag]bool     // the flags an agent did not know in this run of the app, which it now starts without
	restarting map[string]bool          // the threads settled for a change of access, agent or model until they wake again: what they are told waits
	changing   map[string]chan struct{} // the threads whose agent or model is changed now, each closed once that ends
	background map[string]Background    // what each live thread's Claude does beside its turns, as its host's chat log says
	memory     Memory
	serverPID  int // the tmux server's, as tmux gave it; asked again once the process listing no longer has it
}

// ProjectList is the configured projects.
type ProjectList interface {
	List() []project.Project
	Remove(key string) error
}

// Activity records what the user, the agents and the app do.
type Activity interface {
	Record(projectKey string, e activity.Event)
	Since(projectKey, day string, each func(activity.Event))
}

// Evidence is what the threads need of the evidence store.
type Evidence interface {
	Count(id string) int
	Purge(id string) int
}

// Browsers is what the threads need of the browsers.
type Browsers interface {
	AgentReady() bool
	AgentEnv(id, tmpDir string) ([]string, error)
	Has(id string) bool
	Close(ctx context.Context, id string)
	Forget(ctx context.Context, id string)
	PIDs() []int
	AgentDaemon(id string) (pid int, written time.Time)
}

// GitHub gives each thread its own way to GitHub, which holds no token of the owner's.
type GitHub interface {
	Grant(ctx context.Context, id, dir string) error
	Granted(id string) bool
	Way(id string) github.Way
	Revoke(id string)
}

// Awake holds off idle sleep.
type Awake interface {
	Hold(on bool)
}

// Options is what a Threads needs from outside.
type Options struct {
	Tmux          *term.Tmux
	Agents        agents.Registry
	Binary        string // this app's own binary, whose host command hosted agents run under
	StateDir      string
	LocalDir      string // pull-request tracking and the clean-up log: never synced
	Projects      ProjectList
	Current       project.Project
	Emit          func(event string, payload any)
	Run           run.Runner
	Activity      Activity
	CloseTerminal func(id string)
	Evidence      Evidence
	Browsers      Browsers
	GitHub        GitHub
	Awake         Awake
	KeepAwake     func() bool
	EditorApp     func() string // the macOS app that opens a thread's folder
	ThreadPlace   func() string // where a thread with no issue and no place picked runs: worktree or project, "" for a worktree
}

// New tracks the threads of o.Tmux, and follows their pull requests.
func New(o Options) *Threads {
	s := newThreads(o)
	s.life = newLifecycle(o.Run, o.LocalDir, o.StateDir, s, o.Activity, o.Emit)
	return s
}

// Stop ends the clean-ups that are running and waits for them.
func (s *Threads) Stop() { s.life.stopCleanups() }

// DeleteQuitWait is the longest a quit waits for the deletes that run, which it lets end before it cancels what they
// run on. A delete that takes longer stops where it is, and its thread stays as it was or asleep.
const DeleteQuitWait = 5 * time.Second

// SetDeleteQuitWait sets how long a quit waits for the deletes that run, DeleteQuitWait by default.
func (s *Threads) SetDeleteQuitWait(wait time.Duration) { s.quitWait = wait }

// QuitDeletes is what a quit does with the deletes that run: it waits for them, for the time set.
func (s *Threads) QuitDeletes() { s.FinishDeletes(s.quitWait) }

// FinishDeletes waits for the deletes that run to end, for at most wait.
func (s *Threads) FinishDeletes(wait time.Duration) {
	ended := make(chan struct{})
	go func() {
		s.deletes.Wait()
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(wait):
		log.Printf("orchestrator: a delete is still running after %v; the quit goes on without it", wait)
	}
}

// Hook sets what the threads ask of the issues: the repo of a folder, a nudge when the
// threads tied to issues change, and what the pull request watch needs.
func (s *Threads) Hook(repoOf func(dir string) string, onIssues func(), repos Repos) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.repoOf, s.onIssues = repoOf, onIssues
	s.life.repos = repos
}

// Touch tells the front end that something shown in the thread list changed.
func (s *Threads) Touch() { s.changed() }

func newThreads(o Options) *Threads {
	return &Threads{
		pollEvery: defaultPollEvery, stopSettle: defaultStopSettle, quitWait: DeleteQuitWait,
		tmux: o.Tmux, agents: o.Agents, binary: o.Binary, run: o.Run, stateDir: o.StateDir, localDir: o.LocalDir, emit: o.Emit, warn: warn.New(o.Emit),
		project: o.Current, configured: o.Projects, activity: o.Activity, closeTerm: o.CloseTerminal, evidence: o.Evidence, browsers: o.Browsers, github: o.GitHub, awake: o.Awake, keepAwake: o.KeepAwake, editorApp: o.EditorApp, newPlace: o.ThreadPlace,
		repoOf: func(string) string { return "" }, onIssues: func() {},
		known: map[string]term.Info{}, ended: map[string]*endedThread{}, deleted: map[string]bool{}, deleting: map[string]bool{}, waking: map[string]chan struct{}{},
		nums: map[string]int{}, lastNum: map[string]int{}, restarting: map[string]bool{}, changing: map[string]chan struct{}{}, keepWindow: map[string]bool{}, shellStart: map[thread.Name]time.Time{},
		records:    map[string]thread.Record{},
		starting:   map[string]*starting{},
		hidden:     map[string]bool{},
		forgetting: map[string]string{},
		deleteWait: map[string]chan struct{}{},
		setups:     map[string]*setupRun{},
		cwds:       map[string]string{},
		seen:       map[string]thread.State{},
		history:    map[string][]thread.Change{},
		wakes:      map[string][]heldPrompt{},
		delivering: map[string]bool{},
		idling:     map[string]bool{},
		settling:   map[string]chan struct{}{},
		afterTurn:  map[string][]func(){},
		slept:      func(string) {},
		onDelete:   func(string) {},
		readers:    map[string]*reader{},
		spent:      map[string]usage.Tokens{},
		held:       map[string]int64{},
		tokens:     map[string]string{},
		refused:    map[refusedFlag]bool{},
		background: map[string]Background{},
		stateRead:  map[string]fileStamp{},
		sentShells: map[string][]Shell{},
		made:       newMadeTrees(o.LocalDir),
		pins:       newPinStore(o.LocalDir),
		procs:      procs.New(control.SocketPath(o.StateDir), anyDir(o.Run)),
		ctx:        context.Background(),
	}
}

// Start polls tmux until ctx ends.
func (s *Threads) Start(ctx context.Context) error {
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
	s.Refresh()
	s.restoreStarts()
	s.endChanges()
	go s.sweepServers()
	go func() {
		tick := time.NewTicker(s.pollEvery)
		defer tick.Stop()
		sample := time.NewTicker(sampleEvery)
		defer sample.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.Refresh()
			case <-sample.C:
				s.SampleMemory()
			}
		}
	}()
	go s.SampleMemory()
	return nil
}

// Refresh reads tmux and the state files. A state file with no tmux session
// behind it is a thread that ended. When tmux cannot be listed the state stays as it was:
// a failed listing says nothing about which threads are gone.
func (s *Threads) Refresh() {
	s.createMu.Lock()
	defer s.createMu.Unlock()
	s.mu.Lock()
	parent := s.ctx
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(parent, tmuxTimeout)
	defer cancel()
	listing := time.Now()
	infos, shells, err := s.tmux.ListAll(ctx)
	if s.afterList != nil {
		s.afterList()
	}
	if err != nil {
		if parent.Err() == nil {
			s.warn.Report("tmux", util.FirstLine(err.Error()))
		}
		return
	}
	s.warn.Clear("tmux")
	stamps := map[string]fileStamp{}
	records := bus.ReadAll(s.stateDir, func(name string, info fs.FileInfo) bool {
		// A shell is no thread.
		if n, err := thread.ParseName(name); err == nil && n.IsShell() {
			return true
		}
		stamps[name] = stampOf(info)
		return s.stateRead[name] == stamps[name]
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	// A settle that ran while tmux was listed took its thread out of the list's world: the list still has it live.
	infos = slices.DeleteFunc(infos, func(in term.Info) bool {
		e := s.ended[in.Name.String()]
		return e != nil && e.at.After(listing)
	})
	s.info = s.listedStarts(infos)
	// A shell started while tmux was listed is not in the list.
	for name, at := range s.shellStart {
		i := slices.IndexFunc(s.shells, func(sh term.Shell) bool { return sh.Name == name })
		switch {
		case !at.After(listing):
			delete(s.shellStart, name)
		case i >= 0 && !slices.ContainsFunc(shells, func(sh term.Shell) bool { return sh.Name == name }):
			shells = append(shells, s.shells[i])
		}
	}
	s.shells = shells
	s.announceShells()
	for _, in := range s.info {
		if name := in.Name.String(); s.ended[name] != nil {
			records[name] = s.revive(name, in)
		}
	}
	for name, rec := range records {
		s.holdNumber(name, rec)
		switch {
		case slices.ContainsFunc(s.info, func(i term.Info) bool { return i.Name.String() == name }):
			s.take(rec)
		default:
			s.adoptEnded(name, rec)
		}
	}
	s.markRead(records, stamps, s.info)
	s.readTokens()
	s.regrantGitHub()
	s.number()
	s.loaded = true
	s.sync()
	s.synced = true
	if found := s.found; len(found) > 0 {
		s.found = nil
		slices.Sort(found)
		go s.heardAsleep(found)
	}
}

// fileStamp tells whether a file changed since it was read.
type fileStamp struct {
	mod  time.Time
	size int64
}

func stampOf(info fs.FileInfo) fileStamp { return fileStamp{info.ModTime(), info.Size()} }

// markRead keeps the stamps the state files had when they were read, so the next refresh reads a file again only once
// it changes. A file of a thread that is neither live, ended nor deleted, such as one still settling, is read each
// time. It needs createMu and mu.
func (s *Threads) markRead(records map[string]thread.Record, stamps map[string]fileStamp, infos []term.Info) {
	for name := range records {
		if s.ended[name] != nil || s.deleted[name] || slices.ContainsFunc(infos, func(i term.Info) bool { return i.Name.String() == name }) {
			s.stateRead[name] = stamps[name]
		} else {
			delete(s.stateRead, name)
		}
	}
	for name := range s.stateRead {
		if _, ok := stamps[name]; !ok {
			delete(s.stateRead, name)
		}
	}
}

// revive takes back a thread that tmux lists although it was marked settled, as a wake takes it back: its state file
// keeps its identity and history and says it runs from when tmux started it. It returns the record to take in. It
// needs mu.
func (s *Threads) revive(name string, in term.Info) thread.Record {
	rec := s.woken(name, in)
	delete(s.ended, name)
	if err := bus.WriteState(s.stateDir, rec); err != nil {
		fmt.Fprintf(os.Stderr, "orchestrator: saving a thread that runs again: %v\n", err)
	}
	return rec
}

// woken is the record of the settled thread id once it runs again as in, started at in.Created: idle, with what the
// thread was started as and its conversation, and its history, which gets the change. It needs mu.
func (s *Threads) woken(id string, in term.Info) thread.Record {
	e := s.ended[id]
	rec := e.record()
	at := in.Created
	rec.State, rec.Event, rec.At, rec.Detail, rec.Notify, rec.Tool, rec.Command, rec.SettledAt = thread.Idle, "", at, "", "", "", "", 0
	rec.Identity = keptFrom(identityOf(in), rec)
	rec.Woke = at.UnixMilli()
	history := s.history[id]
	if len(history) == 0 {
		history = rec.Changes
	}
	rec.Changes = thread.AddChange(history, thread.Change{State: thread.Idle, At: at.UnixMilli()})
	return rec
}

// endedThread is a thread that is gone but whose row stays, settled, until deleted.
type endedThread struct {
	info term.Info
	rec  thread.Record
	at   time.Time
}

// persist saves what the row needs to outlive the app. It needs mu.
func (e *endedThread) record() thread.Record {
	rec := e.rec
	rec.State, rec.SettledAt = thread.Settled, e.at.UnixMilli()
	rec.Identity = keptFrom(identityOf(e.info), e.rec)
	return rec
}

// identityOf is what the thread was started as, with its tmux session's start as both its first and latest start.
func identityOf(in term.Info) thread.Identity {
	id := thread.Identity{Title: in.Title, Access: in.Access, Action: in.Action, Provider: in.Provider, Model: in.Model, Effort: in.Effort, Fast: in.Fast, Path: in.Path, Fork: in.Fork, Side: in.Side, Grant: in.Grant, Branch: in.Branch, Parent: in.Parent}
	id.Issue, _ = strconv.Atoi(in.Issue)
	if !in.Created.IsZero() {
		id.Created = in.Created.UnixMilli()
		id.Woke = id.Created
	}
	return id
}

// keptFrom is id with the number, the first and latest start and the result reported that rec holds: tmux knows no
// number and no result, a wake leaves the first start where it was and sets the latest itself, and tmux dates a
// thread only to the second.
func keptFrom(id thread.Identity, rec thread.Record) thread.Identity {
	id.N, id.ForkAt = cmp.Or(rec.N, id.N), rec.ForkAt
	id.Created, id.Woke = cmp.Or(rec.Created, id.Created), cmp.Or(rec.Woke, id.Woke)
	id.Reported = max(rec.Reported, id.Reported)
	return id
}

// recordOf is the record of the thread, live or settled. It needs mu.
func (s *Threads) recordOf(id string) thread.Record {
	if e, ok := s.ended[id]; ok {
		return e.rec
	}
	return s.records[id]
}

// startsOf are when the thread first started and when it last started, its first start or its latest wake, as its
// state file holds them, else when its tmux session started. It needs mu.
func (s *Threads) startsOf(id string, in term.Info) (created, woke time.Time) {
	rec := s.recordOf(id)
	created, woke = in.Created, in.Created
	if rec.Created > 0 {
		created = time.UnixMilli(rec.Created)
	}
	if rec.Woke > 0 {
		woke = time.UnixMilli(rec.Woke)
	}
	return created, woke
}

// saveIdentity writes what a live thread was started as into its state file, which the events keep. Without it, a
// thread that ends while the app is closed comes back with no title, access or issue.
func (s *Threads) saveIdentity(in term.Info) {
	id := in.Name.String()
	rec, err := bus.ReadState(s.stateDir, id)
	if err != nil {
		return
	}
	want := keptFrom(identityOf(in), rec)
	want.N = cmp.Or(want.N, s.nums[id])
	if rec.Identity == want {
		return
	}
	if rec.Thread == "" {
		// Dated when the thread was created, so its first event is not taken for one that came too late.
		rec = thread.Record{Thread: id, State: thread.Idle, At: in.Created}
	}
	rec.Identity = want
	if err := bus.WriteState(s.stateDir, rec); err != nil {
		fmt.Fprintf(os.Stderr, "orchestrator: saving a thread's identity: %v\n", err)
	}
}

// adoptEnded takes in a state file whose tmux session is gone, as a settled row. A deleted thread has no row. It needs mu.
func (s *Threads) adoptEnded(name string, rec thread.Record) {
	n, err := thread.ParseName(name)
	if err != nil || s.deleted[name] {
		return
	}
	if e, ok := s.ended[name]; ok {
		if rec.Title == "" && e.info.Title != "" { // a late event overwrote the file
			_ = bus.WriteState(s.stateDir, e.record())
		}
		return
	}
	at := time.UnixMilli(rec.SettledAt)
	if rec.SettledAt == 0 {
		at = rec.At
	}
	// A change of agent that a quit cut off is ended once, as the app starts, so its thread is taken in at once.
	cutOff := rec.Before != nil && s.changing[name] == nil
	if time.Since(rec.At) < endedSettle && rec.SettledAt == 0 && !cutOff {
		return
	}
	stale := rec.SettledAt == 0 || rec.State != thread.Settled
	info := term.Info{Name: n, Title: rec.Title, Path: rec.Path, Provider: rec.Provider, Model: rec.Model, Effort: rec.Effort, Fast: rec.Fast, Access: thread.StoredAccess(string(rec.Access)), Action: rec.Action, Fork: rec.Fork, Side: rec.Side, Grant: thread.StoredGrant(string(rec.Grant)), Branch: rec.Branch, Parent: rec.Parent}
	if rec.Issue > 0 {
		info.Issue = strconv.Itoa(rec.Issue)
	}
	if started := cmp.Or(rec.Woke, rec.Created); started > 0 {
		info.Created = time.UnixMilli(started)
	}
	e := &endedThread{info: info, rec: rec, at: at}
	s.ended[name] = e
	s.forgetToken(n)
	s.found = append(s.found, name)
	go s.countUsage(name, rec, true)
	if stale {
		_ = bus.WriteState(s.stateDir, e.record())
	}
	if len(s.history[name]) == 0 {
		s.history[name] = slices.Clone(rec.Changes)
	}
	if h := s.history[name]; len(h) == 0 || h[len(h)-1].State != thread.Settled {
		s.history[name] = append(h, thread.Change{State: thread.Settled, At: at.UnixMilli()})
	}
}

// endThread turns a thread that is gone into a settled row that stays, and saves it. It needs mu.
func (s *Threads) endThread(id string, at time.Time) {
	if _, ok := s.ended[id]; ok || s.deleted[id] {
		return
	}
	n, err := thread.ParseName(id)
	if err != nil {
		return
	}
	info, ok := s.known[id]
	if !ok {
		info = term.Info{Name: n}
	}
	rec := s.records[id]
	if rec.Thread == "" {
		rec = thread.Record{Thread: id, At: at}
	}
	rec.N = cmp.Or(rec.N, s.nums[id]) // no event may have come since the number was saved
	// Nor since SetReported wrote the file.
	if cur, err := bus.ReadState(s.stateDir, id); err == nil {
		rec.Reported = max(rec.Reported, cur.Reported)
	}
	if rec.State == thread.Settled && !rec.At.IsZero() {
		at = rec.At
	}
	e := &endedThread{info: info, rec: rec, at: at}
	s.ended[id] = e
	s.forgetToken(n)
	if err := bus.WriteState(s.stateDir, e.record()); err != nil {
		fmt.Fprintf(os.Stderr, "orchestrator: saving a settled thread: %v\n", err)
	}
	if h := s.history[id]; len(h) == 0 || h[len(h)-1].State != thread.Settled {
		s.history[id] = append(h, thread.Change{State: thread.Settled, At: at.UnixMilli()})
	}
}

// number gives each thread that has no number the next one of its project, oldest first, and saves it in its state
// file. It needs mu.
func (s *Threads) number() {
	var fresh []term.Info
	for _, in := range s.info {
		if _, ok := s.nums[in.Name.String()]; !ok {
			fresh = append(fresh, in)
		}
	}
	for id, e := range s.ended {
		if _, ok := s.nums[id]; !ok {
			fresh = append(fresh, e.info)
		}
	}
	first := func(in term.Info) time.Time {
		created, _ := s.startsOf(in.Name.String(), in)
		return created
	}
	slices.SortFunc(fresh, func(a, b term.Info) int {
		return cmp.Or(first(a).Compare(first(b)), cmp.Compare(a.Name.String(), b.Name.String()))
	})
	for _, in := range fresh {
		id, key := in.Name.String(), in.Name.Project
		s.nums[id] = s.nextNumber(key)
		s.saveNumber(id, s.nums[id])
	}
}

// holdNumber takes the number a state file records as the thread's, and keeps the project from giving it again. It
// needs mu.
func (s *Threads) holdNumber(id string, rec thread.Record) {
	if rec.N == 0 {
		return
	}
	key := thread.ProjectKey(id)
	s.lastNum[key] = max(s.lastNum[key], rec.N)
	if !s.deleted[id] && s.nums[id] == 0 {
		s.nums[id] = rec.N
	}
}

// nextNumber is the project's next thread number. It is saved as the project's last one before any thread holds it, so
// no restart gives it again, also after the thread is deleted. It needs mu.
func (s *Threads) nextNumber(key string) int {
	n := max(s.lastNum[key], s.savedLastNumber(key)) + 1
	if err := atomicfile.Write(s.lastNumberPath(key), []byte(strconv.Itoa(n)+"\n"), 0o600); err != nil {
		log.Printf("orchestrator: saving the last thread number of %s: %v", key, err)
	}
	s.lastNum[key] = n
	return n
}

func (s *Threads) lastNumberPath(key string) string {
	return filepath.Join(s.localDir, key, "last-thread-number")
}

// savedLastNumber is the project's last thread number as saved, which outlives the state file of a deleted thread; 0
// when none is saved.
func (s *Threads) savedLastNumber(key string) int {
	data, _ := os.ReadFile(s.lastNumberPath(key))
	n, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	return n
}

// saveNumber writes the thread's number into its state file and the records the app holds of it. A new thread has no
// state file yet; saveIdentity writes it with the number. It needs mu.
func (s *Threads) saveNumber(id string, n int) {
	if rec, ok := s.records[id]; ok {
		rec.N = n
		s.records[id] = rec
	}
	if e, ok := s.ended[id]; ok {
		e.rec.N = n
	}
	rec, err := bus.ReadState(s.stateDir, id)
	if err != nil || rec.Thread == "" {
		return
	}
	rec.N = n
	if err := bus.WriteState(s.stateDir, rec); err != nil {
		log.Printf("orchestrator: saving the number of thread %s: %v", id, err)
	}
}

// tmpDir is the thread's own TMPDIR, and Claude's scratchpad. It sits in a folder the agent may use
// without asking, so the screenshots and scratch files it makes there need no approval. It goes at the thread's
// clean-up or delete. A shell's name has no token, and would name the folder of every thread's.
func (s *Threads) tmpDir(name thread.Name) string {
	return filepath.Join(s.localDir, name.Project, "tmp", name.Token)
}

// chatLogPath is the chat log the thread's host keeps.
func (s *Threads) chatLogPath(name thread.Name) string {
	return filepath.Join(s.localDir, name.Project, "chats", name.Token+".jsonl")
}

// chatMediaDir holds the images sent in the thread's chat.
func (s *Threads) chatMediaDir(name thread.Name) string {
	return filepath.Join(s.localDir, name.Project, media.ChatFolder, name.Token)
}

// hostSocket is where the thread's host listens. A unix socket's path is short, so it sits in the state folder, in a
// folder named by a hash of the project key: its length does not depend on the project's name.
func (s *Threads) hostSocket(name thread.Name) string {
	sum := sha256.Sum256([]byte(name.Project))
	return filepath.Join(s.stateDir, "hosts", hex.EncodeToString(sum[:4]), name.Token+".sock")
}

// handoverPath is where the handover a thread started with is kept: a wake that resumes its conversation needs it
// again, since --resume does not bring back the system prompt.
func (s *Threads) handoverPath(name thread.Name) string {
	return filepath.Join(s.localDir, name.Project, "handovers", name.Token+".md")
}

// handoverOf is the handover the thread started with, "" when none.
func (s *Threads) handoverOf(id string) string {
	name, err := thread.ParseName(id)
	if err != nil {
		return ""
	}
	data, _ := os.ReadFile(s.handoverPath(name))
	return string(data)
}

// Delete stops the thread when it runs, as a settle does, and removes it for good: its row, state file, chat log, chat
// images, evidence, handover, usage mark, temp folder, browser window and host socket. Its clean-up log entries
// and its events stay, and so does its branch. With worktree, the worktree orchestrator made for it goes first, by a clean-
// up with every check, and only when no other thread or shell works in it; a worktree that stays refuses the Delete,
// and no thread goes. Without, the worktree stays on disk as it is, and the record that orchestrator made it goes with the
// thread, so no clean-up removes it later. Its asleep descendants go with it, each as it would alone, the deepest
// first, so none is left without the parent that reaches it. With worktree their worktrees go with the thread's, all or
// none. A descendant's worktree that a thread outside the family works in stays on disk, and goes over to that thread,
// so a Delete of it can take the worktree later. A thread with a running descendant is refused. While the delete runs,
// neither the thread nor a descendant can be woken or forked, and none starts a child.
//
// Delete returns as soon as the delete is allowed to start: the rows of the thread and its descendants leave the list
// at once, and the checks, the stop, the clean-up and the removal of the files run after, on a goroutine of their
// own. A check that keeps a worktree, or any other refusal, brings the rows back that are left and tells the front end
// with the delete:refused event, with the text DeleteAndWait gives. A delete the app did not finish, because it quit
// first, leaves the thread as it was, asleep when the delete had put it to sleep, and showing again.
func (s *Threads) Delete(id string, worktree bool) error {
	family, done, err := s.beginDelete(id, worktree)
	if err != nil {
		return err
	}
	if done {
		s.emit("delete:done", map[string]string{"id": id, "project": thread.ProjectKey(id)})
		return nil
	}
	s.deletes.Add(1)
	go func() {
		defer s.deletes.Done()
		if err := s.finishDelete(id, family, worktree); err != nil {
			s.emit("delete:refused", map[string]string{"id": id, "project": thread.ProjectKey(id), "error": err.Error()})
			return
		}
		s.emit("delete:done", map[string]string{"id": id, "project": thread.ProjectKey(id)})
	}()
	return nil
}

// DeleteAndWait is Delete that returns once the thread is gone, with the refusal when it is not.
func (s *Threads) DeleteAndWait(id string, worktree bool) error {
	family, done, err := s.beginDelete(id, worktree)
	if err != nil || done {
		return err
	}
	return s.finishDelete(id, family, worktree)
}

// beginDelete takes the thread and its family into the delete and takes their rows off the list. done says that a start
// that had not run its agent was stopped, which was the whole delete.
func (s *Threads) beginDelete(id string, worktree bool) (family []string, done bool, err error) {
	name, err := thread.ParseName(id)
	if err != nil {
		return nil, false, err
	}
	if name.IsShell() {
		return nil, false, errNotThread
	}
	if took, err := s.abortStart(id, worktree); err != nil {
		return nil, false, err
	} else if took {
		return nil, true, nil
	}
	if family, err = s.startDelete(id); err != nil {
		return nil, false, err
	}
	s.mu.Lock()
	ended := make(chan struct{})
	for _, d := range family {
		s.hidden[d] = true
		s.deleteWait[d] = ended
	}
	s.sync()
	s.mu.Unlock()
	return family, false, nil
}

// finishDelete is the rest of a delete: what the checks and the stops and the removal need. It puts the rows that are
// left back when it fails.
func (s *Threads) finishDelete(id string, family []string, worktree bool) (err error) {
	defer s.endDelete(family)
	defer func() {
		if r := recover(); r != nil {
			log.Printf("orchestrator: the delete of thread %s failed: %v\n%s", id, r, debug.Stack())
			err = errors.New("The delete failed unexpectedly")
		}
		if err != nil {
			s.unhide(family)
		}
	}()
	trees := s.familyWorktrees(s.context(), family)
	// stopped is the thread this Delete has put to sleep, so an error after that says it is asleep now.
	stopped := ""
	if worktree {
		if stopped, err = s.removeWorktrees(family, trees); err != nil {
			return err
		}
	}
	for d, heir := range trees.heirs {
		s.handOverWorktree(d, heir)
	}
	for _, d := range family {
		settled, err := s.remove(d)
		if settled {
			stopped = d
		}
		if err != nil {
			return s.asleepNow(err, stopped)
		}
	}
	return nil
}

// remove stops the thread id of a Delete, and removes it with its files, and says whether it stopped the thread.
func (s *Threads) remove(id string) (settled bool, err error) {
	name, err := thread.ParseName(id)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	rec := s.records[id]
	if e, ok := s.ended[id]; ok {
		rec = e.rec
	}
	s.mu.Unlock()
	live := s.isLive(id)
	s.stopSetup(id)
	if err := s.settleToDelete(name); err != nil {
		return false, err
	}
	// Counted here: the count sync starts when the thread goes, also at the settle of the clean-up, may run after the
	// delete and find no thread.
	s.countUsage(id, rec, true)
	if err := s.dropThread(name); err != nil {
		return live, err
	}
	s.onDelete(id)

	ctx, cancel := context.WithTimeout(s.context(), tmuxTimeout)
	defer cancel()
	s.browsers.Forget(ctx, id)
	s.evidence.Purge(id)
	// A forget never deletes a branch: projects() leaves out a project being forgotten, so ProjectByKey finds none.
	if proj, ok := s.ProjectByKey(name.Project); ok {
		s.life.dropBranch(s.context(), proj, id)
	}
	if err := s.made.Forget(name.Project, id); err != nil {
		log.Printf("orchestrator: forgetting the worktree of deleted thread %s: %v", id, err)
	}
	if err := s.pins.Set(name.Project, id, ""); err != nil {
		log.Printf("orchestrator: unpinning deleted thread %s: %v", id, err)
	}
	s.awaitHostExit(name)
	s.stopServers(true, id) // before its host socket goes, which says whether it runs elsewhere
	for _, path := range []string{s.chatLogPath(name), s.chatMediaDir(name), s.handoverPath(name), s.usageMarkPath(name), s.tmpDir(name), s.hostSocket(name)} {
		if err := os.RemoveAll(path); err != nil {
			log.Printf("orchestrator: removing %s of deleted thread %s: %v", path, id, err)
		}
	}
	return live, nil
}

// startDelete marks the thread id and its descendants as being deleted and returns them, the deepest first and id
// last, or says why they cannot be: it was deleted, a delete of it or of a descendant runs, one of its
// descendants runs, or a clean-up of one of them runs. It takes childMu, so a child whose start passed its
// checks is running before the descendants are looked at. A clean-up marks itself before it looks for a delete.
func (s *Threads) startDelete(id string) ([]string, error) {
	s.childMu.Lock()
	defer s.childMu.Unlock()
	family, err := s.markDeleting(id)
	if err != nil {
		return nil, err
	}
	for _, d := range family {
		if s.life.CleaningUp(d) {
			s.endDelete(family)
			return nil, fmt.Errorf("Thread %d is being cleaned up; delete it when that ends", s.Number(d))
		}
	}
	return family, nil
}

// endDelete takes off the marks startDelete put on the family. It takes mu.
func (s *Threads) endDelete(family []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range family {
		delete(s.deleting, d)
		delete(s.hidden, d)
		if ended, ok := s.deleteWait[d]; ok {
			delete(s.deleteWait, d)
			select {
			case <-ended:
			default:
				close(ended)
			}
		}
	}
}

// unhide puts the rows of a delete that failed back on the list, those that are left. It takes mu.
func (s *Threads) unhide(family []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range family {
		delete(s.hidden, d)
	}
	s.sync()
}

// markDeleting is startDelete's checks and marks, under mu.
func (s *Threads) markDeleting(id string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	family, err := s.deletable(id)
	if err != nil {
		return nil, err
	}
	for _, d := range family {
		s.deleting[d] = true
	}
	return family, nil
}

// deletable is the family a Delete of the thread id takes, as familyOf orders it, or why the Delete is refused: the
// thread was deleted or is being deleted, or a descendant runs or is being deleted. It needs mu.
func (s *Threads) deletable(id string) ([]string, error) {
	switch {
	case s.deleted[id]:
		return nil, fmt.Errorf("Thread %s was deleted", id)
	case s.deleting[id]:
		return nil, fmt.Errorf("Thread %d is being deleted", s.nums[id])
	}
	family := s.familyOf(id)
	for _, d := range family[:len(family)-1] {
		// A side chat goes with its thread, running or not.
		if in, live := s.liveInfo(d); live && !in.Side {
			return nil, fmt.Errorf("Thread %d has a running child, %s; stop it first", s.nums[id], cmp.Or(in.Title, defaultTitle))
		}
		if s.deleting[d] {
			return nil, fmt.Errorf("Thread %d is being deleted", s.nums[d])
		}
	}
	return family, nil
}

// familyOf is the thread id and its descendants in the order a Delete takes them: the deepest first and id last, each
// after its side chats. It needs mu.
func (s *Threads) familyOf(id string) []string {
	threads := s.descendants(id)
	slices.Reverse(threads)
	var family []string
	for _, t := range append(threads, id) {
		family = append(family, s.sideChatsOf(t)...)
		family = append(family, t)
	}
	return family
}

// SideChat says whether the thread id is a side chat. It takes mu.
func (s *Threads) SideChat(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, _ := s.infoOf(id)
	return in.Side
}

// cleanupRefused says why a clean-up of the thread, marked pending already, must not go on, or nil when it may: a delete
// of the thread runs or has run, unless by is that delete, a wake of it runs, or, for the sweep, which only acts on an
// asleep thread, it runs again. It takes mu.
func (s *Threads) cleanupRefused(id string, by cleanupBy) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, live := s.liveInfo(id)
	switch {
	case by != byDelete && (s.deleting[id] || s.deleted[id]):
		return fmt.Errorf("Thread %d is being deleted", s.nums[id])
	case s.waking[id] != nil:
		return fmt.Errorf("Thread %d is waking; clean it up once it runs", s.nums[id])
	case by == bySweep && live:
		return fmt.Errorf("Thread %d runs again", s.nums[id])
	}
	return nil
}

// dropThread removes the settled thread's state file and row, and marks it deleted, so nothing brings it back. It
// holds createMu, so a refresh that read the state file before it went does not apply it after.
func (s *Threads) dropThread(name thread.Name) error {
	id := name.String()
	s.createMu.Lock()
	defer s.createMu.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.ended[id]; !ok {
		return fmt.Errorf("No thread %s", id)
	}
	if err := bus.RemoveState(s.stateDir, id); err != nil {
		return fmt.Errorf("deleting the thread: %w", err)
	}
	s.forgetDeleted(name)
	s.sync()
	return nil
}

// forgetDeleted marks the thread deleted and drops everything the app holds for it. It needs mu.
func (s *Threads) forgetDeleted(name thread.Name) {
	id := name.String()
	s.deleted[id] = true
	delete(s.deleting, id)
	delete(s.ended, id)
	delete(s.starting, id)
	s.dropStartRecord(name)
	delete(s.setups, id)
	delete(s.history, id)
	delete(s.known, id)
	delete(s.nums, id)
	delete(s.readers, id)
	delete(s.spent, id)
	s.dropTold(id, ErrToldDeleted)
	s.dropResultsOf(id)
	delete(s.wakes, id)
	delete(s.afterTurn, id)
	delete(s.cwds, id)
	delete(s.stateRead, id)
	s.life.forget(id)
	s.forgetToken(name)
}

// settleToDelete settles the thread when it runs. It holds createMu, so a refresh with a list read before the settle
// does not take the thread back as live.
func (s *Threads) settleToDelete(name thread.Name) error {
	s.createMu.Lock()
	defer s.createMu.Unlock()
	s.mu.Lock()
	live := slices.ContainsFunc(s.info, func(in term.Info) bool { return in.Name == name })
	s.mu.Unlock()
	if !live {
		return nil
	}
	return s.settleBy(name.String(), "")
}

// OnSlept has fn hear of each thread that stops running while the app runs, other than for a restart, once its host has
// logged Claude's exit or hostWait has passed, and of each one the app finds asleep, as it starts. fn runs on a
// goroutine of its own for a thread that stops, and on one for all the threads a Refresh found asleep, one after
// another. It comes before Run.
func (s *Threads) OnSlept(fn func(id string)) { s.slept = fn }

// OnDelete has fn hear of each thread once it is deleted. It comes before Run.
func (s *Threads) OnDelete(fn func(id string)) { s.onDelete = fn }

// heardAsleep tells the function OnSlept set of each of the threads ids found asleep, in turn.
func (s *Threads) heardAsleep(ids []string) {
	for _, id := range ids {
		s.slept(id)
	}
}

// heardSleep tells the thread's stop to the function OnSlept set, once the thread's host is gone.
func (s *Threads) heardSleep(id string) {
	name, err := thread.ParseName(id)
	if err != nil {
		return
	}
	s.awaitHostExit(name)
	s.slept(id)
}

// awaitHostExit waits, for at most hostWait, until the thread's host is gone: it logs Claude's exit as it stops, and
// a chat log removed before that would be made again. It holds its socket until then too, which a wake needs.
func (s *Threads) awaitHostExit(name thread.Name) {
	ctx, cancel := context.WithTimeout(s.context(), hostWait)
	defer cancel()
	if err := host.Gone(ctx, s.hostSocket(name)); err != nil {
		log.Printf("orchestrator: the host of thread %s still runs after it stopped: %v", name, err)
	}
}

// familyTrees are the worktrees orchestrator made for the threads of a Delete's family that are on disk, as a Delete with the
// box would take them. The box offers count of them, and a refusal counts the same.
type familyTrees struct {
	own     []string          // the threads whose worktrees only the family works in, the deepest first
	kept    []keptTree        // the descendants' worktrees that a shell or a thread outside the family works in
	topKept string            // why the thread's own worktree is kept, as kept's are; "" when it is not
	heirs   map[string]string // by descendant, the fork outside the family that takes its worktree over
}

// keptTree is a worktree of a descendant that a Delete with the box keeps, and why.
type keptTree struct{ id, reason string }

// count is how many worktrees the box offers: the thread's own worktree when only the family works in it, and every
// descendant's but one a fork takes over. A thread whose own worktree is shared gets no box, as without children, since
// a Delete with it would always be refused.
func (t familyTrees) count() int {
	if t.topKept != "" {
		return 0
	}
	return len(t.own) + len(t.kept)
}

// familyWorktrees sorts the worktrees of family, the deepest first and the thread last, by who else works in them: no
// one outside the family, a fork outside it that takes a descendant's over (heirOf), or a shell or another thread,
// which keeps it. A shell keeps a worktree a fork takes over too, but the fork still gets it when the Delete runs
// without the box.
func (s *Threads) familyWorktrees(ctx context.Context, family []string) familyTrees {
	top := family[len(family)-1]
	trees := familyTrees{heirs: map[string]string{}}
	for _, id := range family {
		path := s.madeWorktree(id)
		if path == "" {
			continue
		}
		key := thread.ProjectKey(id)
		heir := ""
		if id != top {
			heir = s.heirOf(key, path, family)
		}
		reason := s.life.shellIn(ctx, key, path)
		if user := s.usersOf(path, true, family...); reason == "" && user != "" && heir == "" {
			reason = fmt.Sprintf("Thread %s also works in this worktree", user)
		}
		switch {
		case heir != "":
			trees.heirs[id] = heir
			if reason != "" {
				trees.kept = append(trees.kept, keptTree{id, reason})
			}
		case reason != "" && id == top:
			trees.topKept = reason
		case reason != "":
			trees.kept = append(trees.kept, keptTree{id, reason})
		default:
			trees.own = append(trees.own, id)
		}
	}
	return trees
}

// removeWorktrees removes the worktrees of a Delete's family, trees, once every one has passed every check of a
// clean-up, so a worktree kept refuses the Delete before any goes; each that goes is checked for shells in it.
// A worktree kept because a shell or a thread outside the family works in it refuses the Delete with no check run; one
// a fork takes over stays for the fork. When the thread runs and works in a worktree that is to go, its own or a
// descendant's, the Delete puts it to sleep after the checks and runs them again, since its agent may have changed the
// worktree until it stopped; a refusal then says it is asleep. The family and its shells do not count as others in a
// worktree. asleep is the thread it put to sleep, "" when none.
func (s *Threads) removeWorktrees(family []string, trees familyTrees) (asleep string, err error) {
	ctx := s.context()
	top := family[len(family)-1]
	switch {
	case trees.topKept != "":
		return "", fmt.Errorf("Thread %d keeps its worktree: %s. Delete it without the worktree", s.Number(top), trees.topKept)
	case len(trees.kept) > 0:
		return "", s.keptBy(trees.kept[0].id, trees.kept[0].reason, "", trees.count())
	}
	own := trees.own
	if err := s.checkWorktrees(ctx, family, own, "", trees.count()); err != nil {
		return "", err
	}
	// The thread, and each side chat of the family, that runs in a worktree that is to go stops before the checks run
	// again. A side chat goes with the family either way.
	var stop []string
	for _, d := range family {
		if (d == top || s.SideChat(d)) && s.isLive(d) && slices.ContainsFunc(own, func(id string) bool { return id == d || s.worksIn(d, s.madeWorktree(id)) }) {
			stop = append(stop, d)
		}
	}
	if len(stop) > 0 {
		for _, d := range stop {
			name, _ := thread.ParseName(d)
			if err := s.settleToDelete(name); err != nil {
				return asleep, s.asleepNow(err, asleep)
			}
			if d == top {
				asleep = top
			}
		}
		// A stopped thread's Claude must have ended before the worktree is checked again and removed: it may write to it
		// until its host has logged its exit.
		for _, d := range stop {
			name, _ := thread.ParseName(d)
			s.awaitHostExit(name)
		}
		if err := s.checkWorktrees(ctx, family, own, asleep, trees.count()); err != nil {
			return asleep, err
		}
	}
	for _, id := range own {
		_, reason, err := s.life.cleanupNow(ctx, id, false, byDelete, family...)
		switch {
		case err != nil:
			return asleep, s.asleepNow(err, asleep)
		case reason != "":
			return asleep, s.keptBy(id, reason, asleep, trees.count())
		}
	}
	return asleep, nil
}

// checkWorktrees runs the checks of a clean-up for each thread of own, and refuses the Delete of family and its
// worktrees worktrees with the first worktree one keeps. asleep is the thread the Delete has put to sleep, "" before it
// has.
func (s *Threads) checkWorktrees(ctx context.Context, family, own []string, asleep string, worktrees int) error {
	for _, id := range own {
		reason, err := s.life.checkCleanup(ctx, id, family...)
		switch {
		case err != nil:
			return s.asleepNow(err, asleep)
		case reason != "":
			return s.keptBy(id, reason, asleep, worktrees)
		}
	}
	return nil
}

// handOverWorktree gives the worktree orchestrator made for the thread id of a Delete's family to heir, the fork outside the
// family that works in it, so the record does not go with id and the worktree is still orchestrator's to remove. The heir was
// found before the Delete's checks, so it gets the worktree only while it is still a fork, live or asleep, with no
// worktree orchestrator made for it.
func (s *Threads) handOverWorktree(id, heir string) {
	key := thread.ProjectKey(id)
	w, ok := s.made.Of(key, id)
	if !ok || w.Removed != 0 || gone(w.Path) {
		return
	}
	s.mu.Lock()
	in, live := s.liveInfo(heir)
	e, asleep := s.ended[heir]
	if asleep {
		in = e.info
	}
	going := s.deleting[heir] || s.deleted[heir]
	s.mu.Unlock()
	if _, made := s.made.Of(key, heir); !live && !asleep || going || in.Fork == "" || made {
		return
	}
	if err := s.life.handOver(s.context(), key, w.Path, id, heir); err != nil {
		log.Printf("orchestrator: giving the worktree %s of %s to %s: %v", w.Path, id, heir, err)
	}
}

// keptBy is the refusal of a Delete of worktrees worktrees whose clean-up of the thread id kept its worktree for reason.
// asleep is the thread the Delete has put to sleep, "" when none.
func (s *Threads) keptBy(id, reason, asleep string, worktrees int) error {
	n := s.Number(id)
	keep := "the worktree"
	if worktrees > 1 {
		keep = "the worktrees"
	}
	untick := fmt.Sprintf("Untick the box to keep %s, or clean Thread %d up first", keep, n)
	switch asleep {
	case "":
		return fmt.Errorf("Thread %d keeps its worktree: %s. %s", n, reason, untick)
	case id:
		return fmt.Errorf("Thread %d keeps its worktree: %s. It is asleep now. %s", n, reason, untick)
	}
	return fmt.Errorf("Thread %d keeps its worktree: %s. Thread %d is asleep now. %s", n, reason, s.Number(asleep), untick)
}

// asleepNow adds to err, from a Delete that failed after it put the thread asleep to sleep, that the thread is asleep
// now. With asleep "" it is err.
func (s *Threads) asleepNow(err error, asleep string) error {
	if asleep == "" {
		return err
	}
	return fmt.Errorf("%w. Thread %d is asleep now", err, s.Number(asleep))
}

// isLive says whether the thread id runs under a host. It takes mu.
func (s *Threads) isLive(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, live := s.liveInfo(id)
	return live
}

// DeletePlan is what a Delete of a thread would take with it, for its confirm.
type DeletePlan struct {
	Worktrees  int      `json:"worktrees"`  // the worktrees orchestrator made for the thread and its descendants that are on disk and that the box would take, as a Delete counts them
	Children   []string `json:"children"`   // the titles of the asleep descendants that go with the thread, nearest first
	Kept       string   `json:"kept"`       // which worktree a check that needs no network keeps from a Delete with the box, and why; "" when none
	Refused    string   `json:"refused"`    // why a Delete is refused now, as the Delete says it, as while a child runs; "" when it may start
	BranchGoes string   `json:"branchGoes"` // how the thread's branch goes, when orchestrator cut it, it has no commits and origin has no copy of it: BranchGoesWithWorktree or BranchGoesWithThread; "" when it stays
}

// How a Delete takes the thread's branch, in DeletePlan.
const (
	BranchGoesWithWorktree = "worktree" // with the worktree, when the box takes it; only while no check keeps a worktree, so the box starts ticked
	BranchGoesWithThread   = "thread"   // with the thread, as its worktree went before
)

// DeletePlan is what a Delete of the thread id would take with it, or why it would be refused.
func (s *Threads) DeletePlan(id string) DeletePlan {
	s.mu.Lock()
	family, err := s.deletable(id)
	in, _ := s.infoOf(id)
	branch := in.Branch
	if st := s.starting[id]; st != nil && branch == "" {
		// A start whose worktree was undone lists no branch, but keeps the one it cut for its retry.
		branch = st.branch
	}
	s.mu.Unlock()
	if err != nil {
		return DeletePlan{Children: []string{}, Refused: err.Error()}
	}
	ctx := s.context()
	trees := s.familyWorktrees(ctx, family)
	p := DeletePlan{Children: []string{}, Worktrees: trees.count()}
	if p.Worktrees > 0 {
		p.Kept = s.keptNow(ctx, trees)
	}
	if proj, ok := s.ProjectByKey(thread.ProjectKey(id)); ok {
		if w, ok := s.made.Of(proj.Key(), id); ok && w.Branch == branch {
			_, droppable, _ := s.life.droppable(ctx, proj, id)
			switch {
			case slices.Contains(trees.own, id) && p.Kept == "" && s.life.emptyBranch(ctx, proj.Dir, w):
				p.BranchGoes = BranchGoesWithWorktree
			case droppable:
				p.BranchGoes = BranchGoesWithThread
			}
		}
	}
	for _, d := range family[:len(family)-1] {
		if !s.SideChat(d) {
			p.Children = append(p.Children, s.titleOf(d))
		}
	}
	slices.Reverse(p.Children)
	return p
}

// keptNow says which worktree of trees a check that needs no network keeps from a Delete with the box, and why, "" when
// none does. It looks at them in the order the Delete does and fetches nothing, so commits not on origin are left to
// the Delete.
func (s *Threads) keptNow(ctx context.Context, trees familyTrees) string {
	if len(trees.kept) > 0 {
		return fmt.Sprintf("Thread %d keeps its worktree: %s", s.Number(trees.kept[0].id), trees.kept[0].reason)
	}
	for _, id := range trees.own {
		t, err := s.target(id)
		if err != nil {
			continue
		}
		if reason := s.life.localKept(ctx, t); reason != "" {
			return fmt.Sprintf("Thread %d keeps its worktree: %s", s.Number(id), reason)
		}
	}
	return ""
}

// OwnWorktree is the worktree orchestrator made for the thread id that only it uses, which a Delete may take with it; ""
// when there is none.
func (s *Threads) OwnWorktree(id string) string {
	path, shared := s.ownWorktree(s.context(), id)
	if shared != "" {
		return ""
	}
	return path
}

// ownWorktree is the worktree orchestrator made for the thread id that is on disk, "" when there is none or the thread's
// clean-up finished, and why it is not the thread's alone, "" when it is: another thread, running or asleep, works in
// it, as a fork does, or a shell is open in it. Its descendants do not count, as a Delete takes them with it.
func (s *Threads) ownWorktree(ctx context.Context, id string) (path, shared string) {
	path = s.madeWorktree(id)
	if path == "" {
		return "", ""
	}
	family := append(s.Descendants(id), id)
	if user := s.usersOf(path, true, family...); user != "" {
		return path, fmt.Sprintf("Thread %s also works in this worktree", user)
	}
	return path, s.life.shellIn(ctx, thread.ProjectKey(id), path)
}

// madeWorktree is the worktree orchestrator made for the thread id that is on disk, "" when there is none or the thread's
// clean-up finished.
func (s *Threads) madeWorktree(id string) string {
	w, ok := s.made.Of(thread.ProjectKey(id), id)
	if !ok || w.Removed != 0 || gone(w.Path) || s.life.cleanedUp(id) {
		return ""
	}
	return w.Path
}

// take folds a record read from the state file in, unless the app holds a later one. It needs mu.
func (s *Threads) take(rec thread.Record) {
	if _, ended := s.ended[rec.Thread]; ended || s.deleted[rec.Thread] {
		return
	}
	if prev, ok := s.records[rec.Thread]; ok && !rec.At.After(prev.At) {
		return
	}
	s.records[rec.Thread] = rec
	s.follow(rec, endsTurn(rec.Event), rec.Event == "PostToolUse")
}

// follow does what a record that is the thread's latest calls for: the branch, the PR and the usage. It needs mu.
func (s *Threads) follow(rec thread.Record, turnEnded, toolDone bool) {
	s.followBranch(rec, turnEnded, toolDone)
	// Each event moves the row's cost. The event log gets a turn's usage once the turn is over, and the
	// first refresh's usage at once: it catches up on turns while the app was closed.
	if turnEnded {
		time.AfterFunc(s.stopSettle, func() {
			s.mu.Lock()
			now := s.recordOf(rec.Thread) // the thread may have changed its agent since
			s.mu.Unlock()
			s.countUsage(rec.Thread, now, true)
		})
	} else {
		go s.countUsage(rec.Thread, rec, !s.loaded)
	}
}

// endsTurn says whether a record's event ends the agent's turn: its Stop, or its TurnError.
func endsTurn(event string) bool { return event == "Stop" || event == thread.TurnError }

// followBranch has the lifecycle look up the PR of the thread's branch when its turn ends, since the agent may just
// have opened it, and read the branch's git status again after each tool call. It needs mu.
func (s *Threads) followBranch(rec thread.Record, turnEnded, toolDone bool) {
	if rec.Cwd != "" {
		s.cwds[rec.Thread] = rec.Cwd
	}
	for _, in := range s.info {
		if in.Name.String() != rec.Thread || in.Fork != "" || in.Branch == "" {
			continue
		}
		proj, ok := s.projectOf(in)
		if !ok {
			continue
		}
		if turnEnded {
			go s.life.track(s.ctx, rec.Thread, proj, in.Branch)
		}
		if toolDone {
			go s.life.restatus(s.ctx, rec.Thread, proj)
		}
	}
}

// sync updates history and attention from what is known, and tells the front
// end if the list changed. It needs mu.
func (s *Threads) sync() {
	s.keepStarts()
	var attention [][2]string // thread id and the attention state
	live := map[string]bool{}
	for _, in := range s.info {
		id := in.Name.String()
		live[id] = true
		// A thread whose agent has not started has no identity to save and no start to record yet; register does both.
		if st := s.starting[id]; st != nil && !st.launched {
			continue
		}
		s.known[id] = in
		state, at := s.stateOf(id), time.Now()
		if rec, ok := s.records[id]; ok {
			at = rec.At
		}
		if b, ok := s.background[id]; ok && b.At.After(at) {
			at = b.At
		}
		prev, known := s.seen[id]
		if !known {
			if s.synced {
				s.recordStart(id, in)
			}
			created, _ := s.startsOf(id, in)
			s.adoptHistory(id, created)
			s.saveIdentity(in)
		}
		opened := s.loaded && state == thread.Idle && s.life.opened(id) && !in.Side
		if opened {
			attention = append(attention, [2]string{id, "opened"})
		}
		if known && prev == state {
			continue
		}
		s.seen[id] = state
		if known && prev == thread.Working {
			s.worked(id, at)
		}
		if h := s.history[id]; len(h) == 0 || h[len(h)-1].State != state {
			s.history[id] = thread.AddChange(h, thread.Change{State: state, At: at.UnixMilli()})
		}
		rec := s.records[id]
		// A child's reply goes to its parent, which reads it; the owner hears of the parent's.
		replied := known && prev == thread.Working && state == thread.Idle && rec.Event == "Stop" && in.Parent == ""
		// A side chat's state shows only on its tab.
		if s.loaded && !in.Side {
			switch {
			case state == thread.Waiting:
				attention = append(attention, [2]string{id, "waiting"})
			case replied && !opened:
				attention = append(attention, [2]string{id, "replied"})
			}
		}
	}
	for id := range s.seen {
		if !live[id] {
			if s.seen[id] == thread.Working {
				s.worked(id, time.Now())
			}
			if in := s.known[id]; !in.Created.IsZero() {
				s.record(id, activity.Event{At: time.Now().UnixMilli(), Kind: activity.ThreadEnd, Ms: time.Since(in.Created).Milliseconds()})
			}
			go s.countUsage(id, s.records[id], true)
			delete(s.background, id)
			if !s.keepWindow[id] {
				go s.closeBrowser(id)
			}
			delete(s.keepWindow, id)
			if !s.restarting[id] {
				go s.stopServers(true, id)
				go s.heardSleep(id)
			}
			s.endThread(id, time.Now())
			delete(s.seen, id)
			delete(s.records, id)
		}
	}
	s.endTurns()
	s.deliverWakes()
	s.holdAwake()

	s.announceProjects()
	list := s.list()
	s.announceIssues(list)
	byProject := map[string][]Thread{}
	for _, v := range list {
		byProject[v.Project] = append(byProject[v.Project], v)
	}
	changed := false
	for _, k := range slices.Sorted(maps.Keys(byProject)) {
		if !reflect.DeepEqual(byProject[k], s.lastSent[k]) {
			s.emit("threads", scoped.Of(k, byProject[k]))
			changed = true
		}
	}
	for _, k := range slices.Sorted(maps.Keys(s.lastSent)) {
		if _, ok := byProject[k]; !ok {
			s.emit("threads", scoped.Of(k, []Thread{}))
			changed = true
		}
	}
	if !changed {
		return
	}
	s.lastSent = byProject
	for _, a := range attention {
		s.emit("attention", map[string]string{"id": a[0], "state": a[1]})
	}
}

// recordStart records that the thread started, labelled resumed when a wake started it again. It needs mu.
func (s *Threads) recordStart(id string, in term.Info) {
	e := activity.Event{At: time.Now().UnixMilli(), Kind: activity.ThreadStart, Model: in.Model, Effort: in.Effort}
	e.Issue, _ = strconv.Atoi(in.Issue)
	if rec := s.records[id]; rec.Created > 0 && rec.Woke > rec.Created {
		e.Label = activity.Resumed
	}
	s.record(id, e)
}

// adoptHistory takes the timeline the state file kept for a thread first seen, and records the working
// stretches in it that ended while the app was closed. It needs mu.
func (s *Threads) adoptHistory(id string, created time.Time) {
	changes := s.records[id].Changes
	if len(changes) == 0 || len(s.history[id]) > 0 {
		return
	}
	s.history[id] = slices.Clone(changes)
	if len(changes) > 1 {
		go s.catchUpWorked(id, created, changes)
	}
}

// catchUpWorked records the working stretches of changes that end after the latest one the event
// log holds for the thread: the app records a stretch at the change that ends it, so the ones
// before that were counted by a run of the app that saw them.
func (s *Threads) catchUpWorked(id string, created time.Time, changes []thread.Change) {
	last := changes[len(changes)-1].At
	var counted int64
	s.activity.Since(thread.ProjectKey(id), created.In(time.Local).Format(time.DateOnly), func(e activity.Event) {
		if e.Kind == activity.Worked && e.Thread == id && e.At <= last { // a later one is this run's
			counted = max(counted, e.At)
		}
	})
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, c := range changes[:len(changes)-1] {
		if end := changes[i+1].At; c.State == thread.Working && end > counted {
			s.record(id, activity.Event{At: end, Kind: activity.Worked, Ms: end - c.At})
		}
	}
}

// worked counts the time since the thread last changed state as time it spent working. It needs mu.
func (s *Threads) worked(id string, end time.Time) {
	if h := s.history[id]; len(h) > 0 {
		if ms := end.UnixMilli() - h[len(h)-1].At; ms > 0 {
			s.record(id, activity.Event{At: end.UnixMilli(), Kind: activity.Worked, Ms: ms})
		}
	}
}

// record adds an event of the thread to the activity record.
func (s *Threads) record(id string, e activity.Event) {
	e.Thread = id
	s.activity.Record(thread.ProjectKey(id), e)
}

// holdAwake keeps the Mac awake while a thread is working, or a subagent of one that waits may be, unless the config
// says no. It needs mu.
func (s *Threads) holdAwake() {
	if s.awake == nil {
		return
	}
	working := s.keepAwake() && slices.ContainsFunc(s.info, func(in term.Info) bool {
		id := in.Name.String()
		return s.stateOf(id) == thread.Working || s.background[id].working()
	})
	s.awake.Hold(working)
}

// announceProjects tells the front end when a project appears, goes or changes. It needs mu.
func (s *Threads) announceProjects() {
	views := s.projectViews()
	if reflect.DeepEqual(views, s.lastProjs) {
		return
	}
	s.lastProjs = views
	s.emit("projects", views)
}

// announceIssues asks for a fresh issues event when the threads tied to issues change. It needs mu.
func (s *Threads) announceIssues(list []Thread) {
	var sig strings.Builder
	sig.WriteString(s.project.Key())
	for _, v := range list {
		if v.Project == s.project.Key() && v.Issue > 0 && v.State != thread.Settled && v.ForkOf == "" {
			fmt.Fprintf(&sig, " %d=%s", v.Issue, v.ID)
		}
	}
	if sig.String() == s.lastIssues {
		return
	}
	first := s.lastIssues == ""
	s.lastIssues = sig.String()
	if !first {
		go s.onIssues()
	}
}

// projectViews lists every known project. It needs mu.
func (s *Threads) projectViews() []Project {
	var views []Project
	for _, p := range s.projects() {
		views = append(views, Project{Key: p.Key(), Name: p.Name, Dir: p.Dir, Repo: s.repoOf(p.Dir), Color: p.TileColor()})
	}
	return views
}

// list is every project's threads, each project's in rail order. It needs mu.
func (s *Threads) list() []Thread {
	var rail []thread.Thread
	byName := map[thread.Name]term.Info{}
	for _, in := range s.info {
		if s.hidden[in.Name.String()] {
			continue
		}
		byName[in.Name] = in
		ss := thread.Thread{Name: in.Name, N: s.nums[in.Name.String()], State: s.shownState(in.Name.String())}
		if rec, ok := s.records[in.Name.String()]; ok {
			ss.At, ss.Detail = rec.At, rec.Detail
		}
		rail = append(rail, ss)
	}
	for _, e := range s.ended {
		if s.hidden[e.info.Name.String()] {
			continue
		}
		byName[e.info.Name] = e.info
		rail = append(rail, thread.Thread{Name: e.info.Name, N: s.nums[e.info.Name.String()], State: thread.Settled, At: e.at})
	}
	thread.Sort(rail)
	out := make([]Thread, 0, len(rail))
	for _, ss := range rail {
		in := byName[ss.Name]
		id := ss.Name.String()
		issue, _ := strconv.Atoi(in.Issue)
		created, _ := s.startsOf(id, in)
		rec := s.recordOf(id)
		view := Thread{
			ID: id, Project: ss.Name.Project, N: ss.N, Title: cmp.Or(in.Title, defaultTitle), Agent: s.agentOf(in.Provider),
			State: ss.State, Detail: ss.Detail, StartQueue: []string{}, FirstFiles: []string{},
			CreatedAt: created.UnixMilli(), Issue: issue, Access: in.Access, Action: in.Action, ForkOf: in.Fork, Side: in.Side, Grant: in.Grant, Parent: in.Parent, Model: in.Model, Effort: cmp.Or(in.Effort, rec.AgentEffort), Fast: in.Fast, Evidence: s.evidence.Count(id), Browser: s.browsers.Has(id),
			ForkAt: rec.ForkAt,
		}
		if !ss.At.IsZero() {
			view.LastEventAt = ss.At.UnixMilli()
		}
		if ss.State == thread.Working {
			view.WorkingSince = s.workingSince(id)
		}
		f := s.life.fields(id)
		view.Branch, view.PR, view.Git = in.Branch, f.pr, f.git
		if w, ok := s.made.Of(ss.Name.Project, id); ok && w.Removed == 0 {
			view.Worktree = w.Path
		}
		view.Pin = s.pins.Of(ss.Name.Project, id)
		view.PRAttention, view.Cleanup, view.CleanupReason = f.attention, f.cleanup, f.reason
		spent, held := s.spent[id], s.held[id]
		for _, d := range s.descendants(id) {
			spent.Add(s.spent[d])
			held += s.held[d]
		}
		view.Tokens, view.Cost, view.Unpriced = spent.Total(), spent.Dollars(), spent.Unpriced
		view.Memory = held
		view.Subagents = s.background[id].Subagents
		if run := s.setups[id]; run != nil {
			view.Setup, view.SetupExit, view.SetupProblem = run.status, run.code, run.problem
			if run.shell != (thread.Name{}) {
				view.SetupShell = run.shell.String()
			}
		}
		if st := s.starting[id]; st != nil && st.quiet {
			view.StartError = st.failure
		} else if st != nil {
			view.Start, view.StartError, view.FirstMessage, view.FirstFiles = st.status, st.failure, st.shownText(), st.shownFiles()
			for _, m := range st.queue {
				view.StartQueue = append(view.StartQueue, cmp.Or(m.Body, m.Text))
			}
			view.Detail = cmp.Or(st.failure, st.step, "Starting")
		}
		out = append(out, view)
	}
	return out
}

func (s *Threads) List() []Thread {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.list()
}

// ListOf is the threads of one project, in rail order.
func (s *Threads) ListOf(key string) []Thread {
	return slices.DeleteFunc(s.List(), func(v Thread) bool { return v.Project != key })
}

// Title is the title of the thread with the given id, live or asleep, or "" when there is none.
func (s *Threads) Title(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, in := range s.info {
		if in.Name.String() == id {
			return cmp.Or(in.Title, defaultTitle)
		}
	}
	if e := s.ended[id]; e != nil {
		return cmp.Or(e.info.Title, defaultTitle)
	}
	return ""
}

// Number is the number the app shows for the thread with the given id, or 0 when there is none.
func (s *Threads) Number(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nums[id]
}

// Current is the current project as the config holds it now, so a setting saved from the panel applies at once.
func (s *Threads) Current() project.Project {
	s.mu.Lock()
	defer s.mu.Unlock()
	configured := s.configured.List()
	if i := slices.IndexFunc(configured, func(p project.Project) bool { return p.Key() == s.project.Key() }); i >= 0 {
		return configured[i]
	}
	return s.project
}

// Projects lists every known project: the configured ones, the current one, and any other with live threads.
func (s *Threads) Projects() []Project {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.projectViews()
}

func (s *Threads) projects() []project.Project {
	out := s.configured.List()
	if !slices.ContainsFunc(out, func(p project.Project) bool { return p.Key() == s.project.Key() }) {
		out = append(out, s.project)
	}
	for _, in := range s.info {
		if !slices.ContainsFunc(out, func(p project.Project) bool { return p.Key() == in.Name.Project }) {
			out = append(out, project.Project{Name: in.Name.Project, Dir: in.Path})
		}
	}
	return slices.DeleteFunc(out, func(p project.Project) bool {
		_, forgetting := s.forgetting[p.Key()]
		return forgetting
	})
}

// SwitchProject makes the named project current and returns it.
func (s *Threads) SwitchProject(name string) (project.Project, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.projects() {
		if strings.EqualFold(p.Name, name) || p.Key() == name {
			s.project = p
			s.sync()
			return p, nil
		}
	}
	return project.Project{}, fmt.Errorf("no project %q", name)
}

var errAskerNotLive = errors.New("Only a running thread can start an issue's thread")

var errFullFromThread = errors.New("A thread that is not Full access cannot start one that is")

// grantOf is the most access the thread may give a thread it starts, wakes or messages: an orchestrator's grant, and
// every other thread's own access.
func grantOf(in term.Info) thread.Access { return cmp.Or(in.Grant, in.Access) }

// liveGrantOf is the grant of the running thread id, and whether it runs. It takes mu.
func (s *Threads) liveGrantOf(id string) (thread.Access, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, in := range s.info {
		if in.Name.String() == id {
			return grantOf(in), true
		}
	}
	return "", false
}

// mayGive refuses a thread the asker starts or wakes Full access unless the asker is a live Full thread, so a thread
// cannot give itself every tool without the owner. An asker that names no live thread is not Full. It takes mu.
func (s *Threads) mayGive(asker string, access thread.Access) error {
	if asker == "" || access != thread.Full {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, in := range s.info {
		if in.Name.String() == asker && grantOf(in) == thread.Full {
			return nil
		}
	}
	return errFullFromThread
}

// liveIssueThread is the id of the running thread of the project for the issue, whatever its access, "" when none. A
// fork only shows its source's issue. It takes mu.
func (s *Threads) liveIssueThread(key string, issue int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, in := range s.info {
		if in.Name.Project == key && in.Issue == strconv.Itoa(issue) && in.Fork == "" {
			return in.Name.String()
		}
	}
	return ""
}

// threadOn is the number of a thread of the project other than except that works on branch, live or settled, and
// whether there is one. A deleted thread has let its branch go. It takes mu.
func (s *Threads) threadOn(key, branch, except string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	infos := slices.Clone(s.info)
	for _, e := range s.ended {
		infos = append(infos, e.info)
	}
	for _, in := range infos {
		if id := in.Name.String(); in.Name.Project == key && in.Branch == branch && id != except {
			return s.nums[id], true
		}
	}
	return 0, false
}

// threadIn is the number of a thread of the project other than except whose folder, or the worktree orchestrator made for
// it, is dir, live or settled, and whether there is one. A fork and a child with no worktree run in a folder that is
// not theirs alone and are left out. It takes mu.
func (s *Threads) threadIn(key, dir, except string) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	infos := slices.Clone(s.info)
	for _, e := range s.ended {
		infos = append(infos, e.info)
	}
	for _, in := range infos {
		id := in.Name.String()
		if in.Name.Project != key || inOthersFolder(in) || id == except {
			continue
		}
		if in.Path != "" && samePath(in.Path, dir) {
			return s.nums[id], true
		}
		if w, ok := s.made.Of(key, id); ok && w.Removed == 0 && samePath(w.Path, dir) {
			return s.nums[id], true
		}
	}
	return 0, false
}

// IssueThreads maps issue numbers to the live thread started for each, whatever its access, in the current project.
func (s *Threads) IssueThreads() map[int]string {
	out := map[int]string{}
	for _, v := range s.ListOf(s.Current().Key()) {
		if v.Issue > 0 && v.State != thread.Settled && v.ForkOf == "" {
			out[v.Issue] = v.ID
		}
	}
	return out
}

// ProjectByKey is the project with that key among the known ones: the configured, the current and those with live threads.
func (s *Threads) ProjectByKey(key string) (project.Project, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.projects(), func(p project.Project) bool { return p.Key() == key })
	if i < 0 {
		return project.Project{}, false
	}
	return s.projects()[i], true
}

// Create starts the agent in proj with the access given. A non-empty text is sent to the agent through its host.
func (s *Threads) Create(proj project.Project, title, text string, issue int, access thread.Access) (Thread, error) {
	return s.createIn(proj, title, text, issue, "", "", "", forkStart{}, StartOptions{Access: access, Place: placeFor(s.placeSetting(), issue, "")})
}

// placeSetting is the config's new_thread_place, "" when it is unset.
func (s *Threads) placeSetting() Place {
	if s.newPlace == nil {
		return ""
	}
	return Place(s.newPlace())
}

// StartOptions is what the owner chose for a new thread: the first message, sent as it is, the model and effort,
// which win over every other choice, the access and where it runs. Empty fields leave the choice to the defaults; an
// empty access is Supervised, and an empty place is placeFor's. Asker is the thread that asks for this one, "" when the
// owner asks from the app, the shell or a terminal. Parent is the thread that delegated to this one, "" for a thread
// the owner started, and Base the commit a new branch in its worktree starts at, "" for the default branch on origin.
// Images go with the first message: they are saved in the thread's chat folder before its row is listed. Grant is set
// only for an orchestrator, which runs Read: the most access a thread it starts, wakes or messages may have.
type StartOptions struct {
	Prompt string
	Images []media.Image
	Model  project.Model
	Access thread.Access
	Grant  thread.Access
	Place  Place
	Asker  string
	// Provider is the agent a fork goes on with, its source's; "" leaves it to the model.
	Provider string
	Parent   string
	Base     string
	// Later lists the thread at once and starts it after: its worktree, its host, its agent and its first message,
	// each of which may take seconds, come after the call returns, and the thread's row says how far they have got.
	Later bool

	dir string // the folder a thread in the project place runs in, "" for the project folder
}

const titleLength = 60

// titleFromPrompt is the first line of the prompt, cut to the length of a title.
func titleFromPrompt(prompt string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(prompt), "\n")
	title := []rune(strings.TrimSpace(first))
	if len(title) > titleLength {
		title = title[:titleLength]
	}
	return strings.TrimSpace(string(title))
}

// checkModel reports a model that no agent takes, or an effort or fast mode its agent does not take.
func (s *Threads) checkModel(m project.Model) error {
	if err := s.agents.ValidModel(m.Model, m.Effort); err != nil {
		return err
	}
	p, err := s.agents.Of(m.Model)
	if err == nil && m.Fast {
		err = hasFastMode(p)
	}
	return err
}

// checkNamed is checkModel for a model an agent asks for. It has the model's agent list its models first, and for a model
// that none has the error names those there are.
func (s *Threads) checkNamed(ctx context.Context, m project.Model) error {
	if p, err := s.agents.Of(m.Model); err == nil && m.Model != "" {
		_, _ = s.Models(ctx, p.Name())
	}
	err := s.checkModel(m)
	if err == nil || s.agents.ValidModel(m.Model, "") == nil {
		return err
	}
	var lists []string
	for _, a := range s.Agents() {
		models, failed := s.Models(ctx, a.Provider)
		if failed != nil {
			lists = append(lists, failed.Error())
			continue
		}
		ids := make([]string, len(models))
		for i, m := range models {
			ids[i] = m.ID
		}
		lists = append(lists, a.Label+" has "+strings.Join(ids, ", "))
	}
	return fmt.Errorf("%w. %s", err, strings.Join(lists, "; "))
}

// CreateThread starts a thread in the current project as Create does, with the owner's first message sent through the
// same path and the owner's model, effort and access. A blank title is the first line of the prompt.
func (s *Threads) CreateThread(title string, o StartOptions) (Thread, error) {
	if err := s.checkModel(o.Model); err != nil {
		return Thread{}, err
	}
	access, err := thread.ParseAccess(string(o.Access))
	if err != nil {
		return Thread{}, err
	}
	place, err := parsePlace(string(o.Place))
	if err != nil {
		return Thread{}, err
	}
	title = cmp.Or(strings.TrimSpace(title), titleFromPrompt(o.Prompt))
	return s.createIn(s.Current(), title, strings.TrimSpace(o.Prompt), 0, "", "", "", forkStart{}, StartOptions{Model: o.Model, Access: access, Place: placeFor(s.placeSetting(), 0, place), Images: o.Images, Later: true})
}

var (
	errGrant              = errors.New("An orchestrator's children get Supervised or Full access")
	errOrchestratorAccess = errors.New("An orchestrator stays Read")
)

// CreateOrchestrator starts an orchestrator in the current project, as CreateThread starts a thread where the config's
// new_thread_place says: a Read thread briefed to plan the owner's task, delegate it to children with up to the
// access o.Grant names and review their results. It starts pinned at pin, an order key the front end makes.
func (s *Threads) CreateOrchestrator(o StartOptions, pin string) (Thread, error) {
	if err := s.checkModel(o.Model); err != nil {
		return Thread{}, err
	}
	if !validPinOrder(pin) {
		return Thread{}, fmt.Errorf("%q is not a pin order", pin)
	}
	view, err := s.createOrchestratorIn(s.Current(), titleFromPrompt(o.Prompt), strings.TrimSpace(o.Prompt), StartOptions{Model: o.Model, Grant: o.Grant, Images: o.Images, Later: true})
	if err != nil {
		return Thread{}, err
	}
	if err := s.pins.Set(view.Project, view.ID, pin); err != nil {
		log.Printf("orchestrator: pinning orchestrator %s: %v", view.ID, err)
		return view, nil
	}
	view.Pin = pin
	s.changed()
	return view, nil
}

// createOrchestratorIn starts an orchestrator in proj, not pinned, with the choices o makes but its access, which is
// Read, and its place, which new_thread_place says.
func (s *Threads) createOrchestratorIn(proj project.Project, title, text string, o StartOptions) (Thread, error) {
	if o.Grant != thread.Supervised && o.Grant != thread.Full {
		return Thread{}, errGrant
	}
	o.Access, o.Place = thread.Read, placeFor(s.placeSetting(), 0, "")
	return s.createIn(proj, title, text, 0, "", "", "", forkStart{}, o)
}

// CreateBriefed is Create for a Supervised thread with a job of its own, in the project folder: brief is added to the
// agent's system prompt, and the project says whether text is sent.
func (s *Threads) CreateBriefed(title, text, brief string) (Thread, error) {
	proj := s.Current()
	return s.createIn(proj, title, FromApp(text), 0, brief, "", "", forkStart{}, StartOptions{Access: thread.Supervised, Place: InProject})
}

// IssueStart is what a start of an issue did.
type IssueStart int

const (
	Kept    IssueStart = iota // gave back the issue's live thread, with nothing given to it
	Woken                     // woke the issue's settled thread and gave it the command and the handover
	Created                   // started a new thread
)

// CreateIssue starts the agent for an issue, with the access the action says, and gives it text; the project says
// whether that is sent. The labels and the action pick the model it takes. A handover from the thread that asked for
// this one is added to the agent's system prompt. An issue has one thread: one that has a live thread gets it back with
// nothing given to it; one whose thread has settled gets that thread woken, with the handover in place of the one it
// had when one is given, and given text. The owner's prompt follows the action's command in the same first message,
// and the owner's model and effort win over the labels' and the action's; a thread that is live or woken keeps its
// own, and its access.
func (s *Threads) CreateIssue(proj project.Project, title, text string, issue int, action project.Action, labels []string, handover string, o StartOptions) (view Thread, did IssueStart, err error) {
	text = FromApp(text)
	if extra := strings.TrimSpace(o.Prompt); extra != "" {
		text = strings.TrimSpace(text + " " + extra)
	}
	place, err := parsePlace(string(o.Place))
	if err != nil {
		return Thread{}, Kept, err
	}
	access := action.ThreadAccess()
	if o.Asker != "" {
		asker, live := s.liveGrantOf(o.Asker)
		if !live {
			return Thread{}, Kept, errAskerNotLive
		}
		if asker = cmp.Or(asker, thread.Read); asker.Rank() < access.Rank() {
			access = asker
		}
	}
	view, did, err = s.createForIssue(proj, title, text, issue, action, labels, handover, access, place, o)
	if err != nil || did == Created {
		return view, did, err
	}
	view, err = s.row(view.ID)
	return view, did, err
}

// issueModel is the model a new thread for an issue starts with: the owner's, else the labels', else the action's.
func (s *Threads) issueModel(owners project.Model, action project.Action, labels []string) (project.Model, error) {
	picked, _ := project.Pick(action, labels, s.agents.ValidModel)
	model := project.Model{Model: cmp.Or(owners.Model, picked.Model), Effort: owners.Effort, Fast: owners.Fast}
	if err := s.checkModel(model); err != nil {
		return project.Model{}, err
	}
	if model.Effort == "" && s.agents.ValidModel(model.Model, picked.Effort) == nil {
		model.Effort = picked.Effort
	}
	if model.Effort == "" && model.Model == action.Model {
		if err := s.agents.ValidModel(action.Model, action.Effort); err != nil {
			return project.Model{}, fmt.Errorf("The action %s cannot start: %w", action.Name, err)
		}
	}
	return model, nil
}

// row is the thread's row.
func (s *Threads) row(id string) (Thread, error) {
	for _, v := range s.List() {
		if v.ID == id {
			return v, nil
		}
	}
	return Thread{}, fmt.Errorf("Thread %s is gone", id)
}

// Wake starts the settled thread id again under its own id: in the folder it started in, where Claude finds its
// conversation, under a host that goes on with the same chat log at the same socket, and with Claude resuming the
// conversation when the thread has one. The thread keeps its row, number, state file, history, handover and usage, and
// starts with its model, effort, browser and fork tag. It returns the thread's chat once its host listens.
func (s *Threads) Wake(id string) (Chat, error) { return s.wakeWith(id, "") }

// wakeWith is Wake with a handover that takes the place of the one the thread had, unless it is "".
func (s *Threads) wakeWith(id, handover string) (Chat, error) {
	name, err := thread.ParseName(id)
	if err != nil {
		return Chat{}, err
	}
	before, err := s.startAgain(name, handover)
	if err != nil {
		return Chat{}, err
	}
	if err := s.awaitHost(name, before); err != nil {
		s.Refresh()
		return Chat{}, err
	}
	return s.ChatOf(id)
}

// awaitHost waits, for at most hostWait, until the host that the thread just started listens. The error is the agent's
// own reason when it ended before that. before is the last event of the runs before this one.
func (s *Threads) awaitHost(name thread.Name, before int64) error {
	ctx, cancel := context.WithTimeout(s.context(), hostWait)
	defer cancel()
	for {
		try, stop := context.WithTimeout(ctx, hostTry)
		err := host.Ready(try, s.hostSocket(name))
		stop()
		if err == nil {
			return nil
		}
		if last := s.lastRunEvent(name, before); last.Kind == chat.KindExit && last.Text != "" {
			return errors.New(util.FirstLine(last.Text))
		}
		if ctx.Err() != nil {
			log.Printf("orchestrator: the host of thread %s did not listen: %v", name, err)
			return fmt.Errorf("Thread %s did not start", name)
		}
	}
}

// wakeOrJoin wakes the settled thread id as wakeWith does, or gives its chat when another wake started it first.
func (s *Threads) wakeOrJoin(id, handover string) (Chat, error) {
	ch, err := s.wakeWith(id, handover)
	if err == nil {
		return ch, nil
	}
	if live, again := s.ChatOf(id); again == nil && live.Live {
		return live, nil
	}
	return Chat{}, err
}

// startWake marks a wake of the thread as running, once any other wake of it has ended, and gives the func that ends the
// mark. The mark goes on before the wake looks for a running clean-up, as a clean-up marks itself before it looks for a
// wake: one of the two always sees the other. No clean-up starts while the worktree is restored and the agent starts in
// it. A thread shows asleep once tmux has lost its session, which is before the settle that stops it has removed what it
// started with, and its host may outlive the session by the time its agent takes to end, so startWake waits for both.
// The caller holds no lock that another thread needs.
func (s *Threads) startWake(name thread.Name) func() {
	id := name.String()
	s.mu.Lock()
	for running := cmp.Or(s.waking[id], s.settling[id]); running != nil; running = cmp.Or(s.waking[id], s.settling[id]) {
		s.mu.Unlock()
		<-running
		s.mu.Lock()
	}
	running := make(chan struct{})
	s.waking[id] = running
	_, settled := s.ended[id]
	s.mu.Unlock()
	if settled {
		s.awaitHostExit(name)
	}
	return func() {
		s.mu.Lock()
		delete(s.waking, id)
		s.mu.Unlock()
		close(running)
	}
}

// startAgain starts the tmux session of the settled thread again and takes the thread back as live. Its state file says
// it runs before Claude starts, so the first event builds on it; a launch that fails writes back the settled one. It
// returns the last event of the thread's runs before this one.
func (s *Threads) startAgain(name thread.Name, handover string) (before int64, err error) {
	defer s.startWake(name)()
	return s.startMarked(name, handover)
}

// startMarked is startAgain for a caller that holds the mark of a wake.
func (s *Threads) startMarked(name thread.Name, handover string) (before int64, err error) {
	id := name.String()
	s.createMu.Lock()
	defer s.createMu.Unlock()

	s.mu.Lock()
	e, settled := s.ended[id]
	var in term.Info
	if settled {
		in = e.info
	}
	deleted, deleting := s.deleted[id], s.deleting[id]
	proj, known := s.projectOf(in)
	source, _ := s.infoOf(in.Fork)
	n := s.nums[id]
	ctx := s.ctx
	s.mu.Unlock()
	conversation := s.conversationOf(id)
	switch {
	case deleted:
		return 0, fmt.Errorf("Thread %s was deleted", id)
	case deleting:
		return 0, fmt.Errorf("Thread %d is being deleted", n)
	case !settled:
		return 0, fmt.Errorf("Thread %s is not asleep", id)
	case !known:
		return 0, fmt.Errorf("The project of thread %s is gone", id)
	case s.life.CleaningUp(id):
		return 0, fmt.Errorf("Thread %d is being cleaned up; wake it when that ends", n)
	}

	p, err := s.agents.Named(in.Provider)
	if err != nil {
		return 0, err
	}
	if err := s.agents.CheckInstalled(p); err != nil {
		return 0, err
	}
	restored, err := s.life.restore(ctx, proj, id)
	if err != nil {
		return 0, err
	}
	dir := cmp.Or(in.Path, proj.Dir)
	// After the agent, as at a start, and also when that does not start: a worktree made again holds only what git
	// tracks, as a new one does, and the next wake finds it there.
	if restored {
		defer s.runSetup(ctx, proj, name, dir, in.Branch)
	}
	if _, err := os.Stat(dir); err != nil {
		return 0, fmt.Errorf("%s is gone, so this thread cannot start there", dir)
	}
	model := fill(p, proj.Dir, modelOf(in))
	in.Created, in.Provider, in.Model, in.Effort = time.Now(), p.Name(), model.Model, model.Effort
	s.mu.Lock()
	rec, asleep := s.woken(id, in), e.record()
	s.mu.Unlock()
	if err := bus.WriteState(s.stateDir, rec); err != nil {
		return 0, fmt.Errorf("saving the thread's state: %w", err)
	}
	issue, _ := strconv.Atoi(in.Issue)
	fork := forkStart{of: in.Fork, title: cmp.Or(source.Title, defaultTitle), side: in.Side}
	if before, err = s.launch(ctx, p, name, cmp.Or(in.Title, defaultTitle), proj, dir, in.Branch, issue, model, conversation, "", cmp.Or(handover, s.handoverOf(id)), in.Access, in.Grant, in.Action, fork, in.Parent); err != nil {
		_ = bus.WriteState(s.stateDir, asleep)
		return 0, err
	}
	s.life.unretire(id)
	s.mu.Lock()
	delete(s.ended, id)
	s.records[id] = rec
	s.info = append(s.info, in)
	s.sync()
	s.mu.Unlock()
	if in.Branch != "" {
		s.life.ensureWatchers(ctx)
	}
	return before, nil
}

// Delegation stops here, so it cannot run away: a thread three delegations from one the owner started, a grandchild's
// child, cannot delegate, and a thread has at most eight children running at once.
const (
	maxDepth        = 3
	maxLiveChildren = 8
)

// Where a child works. In another project than its parent's, the folder is that project's, and a new branch starts at
// that project's default branch on origin.
const (
	WhereFolder   = "folder"   // its parent's folder, on no branch of its own
	WhereWorktree = "worktree" // a new worktree, on a new branch that starts at the commit its parent's folder is at
	WhereIssue    = "issue"    // the worktree of an issue, on the issue's branch
)

// ChildOptions is what a thread asks for when it delegates a task: the child's title, "" for the task's first line,
// its access and model, its project, a configured project's name or key or "" for the parent's, and where it works in
// that project, with the issue's number for WhereIssue.
type ChildOptions struct {
	Parent, Task, Title string
	Access              thread.Access
	Model               project.Model
	Project             string
	Where               string
	Issue               int
}

// CreateChild starts a thread for the task the live thread o.Parent delegates, and gives it the task as its first
// message before it returns, so the child's chat holds the task once the parent has its id. A child never gets more
// access than its parent has. A parent too many delegations deep, or with too many children running, starts none, and
// so does a parent that asks for an issue that has a thread, or for its own folder while a clean-up of it runs, which
// may be removing that folder.
func (s *Threads) CreateChild(ctx context.Context, o ChildOptions) (Thread, error) {
	task := strings.TrimSpace(o.Task)
	if task == "" {
		return Thread{}, errors.New("A child needs a task")
	}
	view, parentTitle, err := s.startChild(ctx, o)
	if err != nil {
		return Thread{}, err
	}
	name, _ := thread.ParseName(view.ID)
	if err := s.awaitHost(name, 0); err != nil {
		return Thread{}, fmt.Errorf("Thread %s did not take its task: %w", view.ID, err)
	}
	if err := toHost(s.context(), s.hostSocket(name), host.Message{Text: FromApp(prompts.Delegated(parentTitle, task))}, hostWait); err != nil {
		log.Printf("orchestrator: child %s did not take its task: %v", view.ID, err)
		return Thread{}, fmt.Errorf("Thread %s started but did not take its task: send it again", view.ID)
	}
	return view, nil
}

// startChild checks that the parent may start the child o asks for, then starts it unless ctx has ended, and returns it
// and its parent's title. It holds childMu, so two delegations at once cannot both pass the limits, and the parent's
// access cannot change between the check and the start.
func (s *Threads) startChild(ctx context.Context, o ChildOptions) (Thread, string, error) {
	var err error
	if err := s.checkNamed(ctx, o.Model); err != nil {
		return Thread{}, "", err
	}
	if o.Access == "" {
		return Thread{}, "", errors.New("A child needs an access")
	}
	if _, err := thread.ParseAccess(string(o.Access)); err != nil {
		return Thread{}, "", err
	}
	s.childMu.Lock()
	defer s.childMu.Unlock()
	s.mu.Lock()
	parent, live := s.liveInfo(o.Parent)
	live = live && !s.deleted[o.Parent] && !s.deleting[o.Parent]
	depth, running := s.depthOf(o.Parent), 0
	for _, in := range s.info {
		if in.Parent == o.Parent {
			running++
		}
	}
	proj, known := s.projectOf(parent)
	s.mu.Unlock()
	switch {
	case !live:
		return Thread{}, "", fmt.Errorf("Thread %s is not running, so it cannot delegate", o.Parent)
	case o.Access.Rank() > grantOf(parent).Rank():
		return Thread{}, "", fmt.Errorf("A thread with %s access cannot start a child with %s access", grantOf(parent), o.Access)
	case depth >= maxDepth:
		return Thread{}, "", fmt.Errorf("This thread is %d delegations from one the owner started, and a thread that deep cannot delegate", depth)
	case running >= maxLiveChildren:
		return Thread{}, "", fmt.Errorf("This thread has %d children running, the most it may have: wait for one to finish or stop one", running)
	case o.Where != WhereIssue && o.Issue != 0:
		return Thread{}, "", fmt.Errorf("An issue number goes with where %s", WhereIssue)
	}
	if !known {
		return Thread{}, "", fmt.Errorf("The project of thread %s is gone", o.Parent)
	}
	home := proj
	if o.Project != "" {
		if proj, err = s.configuredProject(o.Project, home); err != nil {
			return Thread{}, "", err
		}
	}
	own := proj.Key() == home.Key()
	start := StartOptions{Model: o.Model, Access: o.Access, Parent: o.Parent, Place: InWorktree}
	switch o.Where {
	case WhereFolder:
		start.Place = InProject
		if own {
			if s.life.CleaningUp(o.Parent) {
				return Thread{}, "", fmt.Errorf("Thread %d is being cleaned up; start a child in its folder when that ends", s.Number(o.Parent))
			}
			start.dir = parent.Path
		}
	case WhereWorktree:
		if own {
			if start.Base, err = s.headOf(proj, parent.Path); err != nil {
				return Thread{}, "", err
			}
		}
	case WhereIssue:
		if o.Issue <= 0 {
			return Thread{}, "", fmt.Errorf("Where %s needs the issue's number", WhereIssue)
		}
	default:
		return Thread{}, "", fmt.Errorf("where must be %s, %s or %s, not %q", WhereFolder, WhereWorktree, WhereIssue, o.Where)
	}
	title := cmp.Or(strings.TrimSpace(o.Title), titleFromPrompt(o.Task))
	parentTitle := cmp.Or(parent.Title, defaultTitle)
	if err := ctx.Err(); err != nil {
		return Thread{}, "", fmt.Errorf("The call ended, so no child started: %w", err)
	}
	if o.Where == WhereIssue {
		s.issueMu.Lock()
		defer s.issueMu.Unlock()
		if err := ctx.Err(); err != nil {
			return Thread{}, "", fmt.Errorf("The call ended, so no child started: %w", err)
		}
		thread := s.liveIssueThread(proj.Key(), o.Issue)
		if thread == "" {
			thread, _ = s.settledIssueThread(proj.Key(), o.Issue)
		}
		if thread != "" {
			return Thread{}, "", fmt.Errorf("Issue #%d has thread %s: send to it instead", o.Issue, thread)
		}
	}
	view, err := s.createIn(proj, title, "", o.Issue, "", "", "", forkStart{}, start)
	if err == nil && !own {
		// The owner may not have that project on screen, so the log says who started work there.
		log.Printf("orchestrator: thread %s %q in project %s started child %s %q in project %s", o.Parent, parentTitle, home.Name, view.ID, title, proj.Name)
	}
	return view, parentTitle, err
}

// configuredProject is the project that name, a project's name or key, names: home, the parent's, or a configured
// one. A name never becomes a folder, so a child runs only where the owner's config points.
func (s *Threads) configuredProject(name string, home project.Project) (project.Project, error) {
	names := func(p project.Project) bool { return strings.EqualFold(p.Name, name) || p.Key() == name }
	if names(home) {
		return home, nil
	}
	list := s.configured.List()
	if i := slices.IndexFunc(list, names); i >= 0 {
		return list[i], nil
	}
	var known []string
	for _, p := range list {
		known = append(known, p.Name)
	}
	if !slices.ContainsFunc(list, func(p project.Project) bool { return p.Key() == home.Key() }) {
		known = append(known, home.Name)
	}
	return project.Project{}, fmt.Errorf("No project %q: the projects are %s", name, strings.Join(known, ", "))
}

// headOf is the commit dir, a folder of the project, stands at; "" in a project that is not a git repository, whose
// threads run in its folder.
func (s *Threads) headOf(proj project.Project, dir string) (string, error) {
	ctx := s.context()
	if _, err := s.life.git(ctx, proj.Dir, "rev-parse", "--git-dir"); err != nil {
		return "", nil
	}
	head, err := s.life.head(ctx, proj.Dir, dir, "")
	if err != nil {
		return "", fmt.Errorf("reading the commit %s is at: %w", dir, err)
	}
	return head, nil
}

// inOthersFolder says whether the thread runs in a folder that is not its own, with no branch of its own: a fork, or a
// child that delegate started with no worktree, in its parent's folder or another project's.
func inOthersFolder(in term.Info) bool { return in.Fork != "" || in.Parent != "" && in.Branch == "" }

// liveInfo is the live thread id's info, and whether it runs under a host. It needs mu.
func (s *Threads) liveInfo(id string) (term.Info, bool) {
	i := slices.IndexFunc(s.info, func(in term.Info) bool { return in.Name.String() == id })
	if i < 0 {
		return term.Info{}, false
	}
	return s.info[i], true
}

// depthOf is how many delegations the thread is from one the owner started, counted up to one past maxDepth. It needs
// mu.
func (s *Threads) depthOf(id string) int {
	depth := 0
	for parent := s.parentOf(id); parent != "" && depth <= maxDepth; parent = s.parentOf(parent) {
		depth++
	}
	return depth
}

// parentOf is the thread that delegated to the thread id, "" for one the owner started or one that is deleted. It
// needs mu.
func (s *Threads) parentOf(id string) string {
	in, _ := s.infoOf(id)
	return in.Parent
}

// ParentOf is the thread that delegated to the thread id, "" for one the owner started. It takes mu.
func (s *Threads) ParentOf(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.parentOf(id)
}

// ChildrenOf are the threads that the thread id delegated to, running or settled, by number. A deleted child is left
// out. It takes mu.
func (s *Threads) ChildrenOf(id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.childrenOf(id)
}

// childrenOf needs mu.
func (s *Threads) childrenOf(id string) []string {
	var out []string
	for _, in := range s.info {
		if in.Parent == id {
			out = append(out, in.Name.String())
		}
	}
	for child, e := range s.ended {
		if e.info.Parent == id {
			out = append(out, child)
		}
	}
	slices.SortFunc(out, func(a, b string) int { return cmp.Or(cmp.Compare(s.nums[a], s.nums[b]), cmp.Compare(a, b)) })
	return out
}

// Descendants are the thread's children, their children and so on, each once, nearest first. It takes mu.
func (s *Threads) Descendants(id string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.descendants(id)
}

// descendants needs mu.
func (s *Threads) descendants(id string) []string {
	seen := map[string]bool{id: true}
	var out []string
	for next := []string{id}; len(next) > 0; {
		var children []string
		for _, n := range next {
			for _, child := range s.childrenOf(n) {
				if !seen[child] {
					seen[child] = true
					children = append(children, child)
				}
			}
		}
		out = append(out, children...)
		next = children
	}
	return out
}

// AccessOf is the access of the thread id, running or settled; "" for none, which ranks as Read. It takes mu.
func (s *Threads) AccessOf(id string) thread.Access {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, _ := s.infoOf(id)
	return in.Access
}

// GrantOf is the grant of the thread id, running or settled, as grantOf says; "" for none, which ranks as Read. It
// takes mu.
func (s *Threads) GrantOf(id string) thread.Access {
	s.mu.Lock()
	defer s.mu.Unlock()
	in, _ := s.infoOf(id)
	return grantOf(in)
}

// titleOf is the title of the thread id, also of one whose row went, from its state file while it has one. It takes mu.
func (s *Threads) titleOf(id string) string {
	s.mu.Lock()
	in, ok := s.infoOf(id)
	s.mu.Unlock()
	if ok {
		return cmp.Or(in.Title, defaultTitle)
	}
	rec, _ := bus.ReadState(s.stateDir, id)
	return cmp.Or(rec.Title, defaultTitle)
}

// createForIssue starts a thread for the issue, in place or where placeFor says, unless the project has a live one for
// it, which it names, or a settled one, which it wakes with the handover and gives text to, and names.
func (s *Threads) createForIssue(proj project.Project, title, text string, issue int, action project.Action, labels []string, handover string, access thread.Access, place Place, o StartOptions) (Thread, IssueStart, error) {
	s.awaitIssueDelete(proj.Key(), issue)
	if settled, _ := s.settledIssueThread(proj.Key(), issue); settled != "" {
		if name, err := thread.ParseName(settled); err == nil {
			s.startWake(name)() // its old host ends before issueMu is held, which every issue's start needs
		}
	}
	s.issueMu.Lock()
	defer s.issueMu.Unlock()
	if live := s.liveIssueThread(proj.Key(), issue); live != "" {
		return Thread{ID: live}, Kept, nil
	}
	if settled, was := s.settledIssueThread(proj.Key(), issue); settled != "" {
		if err := s.mayGive(o.Asker, was); err != nil {
			return Thread{}, Kept, err
		}
		if o.Asker != "" {
			from, _ := s.liveGrantOf(o.Asker)
			if from = cmp.Or(from, thread.Read); was.Rank() > from.Rank() {
				return Thread{}, Kept, fmt.Errorf("A thread with %s access cannot wake a thread with %s access", from, was)
			}
		}
		name, err := thread.ParseName(settled)
		if err != nil {
			return Thread{}, Kept, err
		}
		files, err := media.SaveImages(s.chatMediaDir(name), o.Images)
		if err != nil {
			return Thread{}, Kept, err
		}
		ch, err := s.wakeOrJoin(settled, handover)
		if err != nil {
			return Thread{}, Kept, err
		}
		if handover != "" && s.keepsPrompt(settled) {
			text = FromApp(prompts.Handover(handover)) + "\n\n" + text
		}
		if text != "" || len(files) > 0 {
			if err := toHost(s.context(), ch.Socket, host.Message{Text: text, Files: files}, hostWait); err != nil {
				log.Printf("orchestrator: thread %s did not get the issue's command: %v", settled, err)
				return Thread{}, Woken, fmt.Errorf("Thread %s woke but did not take the issue's command", settled)
			}
		}
		return Thread{ID: settled}, Woken, nil
	}
	if err := s.mayGive(o.Asker, access); err != nil {
		return Thread{}, Kept, err
	}
	model, err := s.issueModel(o.Model, action, labels)
	if err != nil {
		return Thread{}, Kept, err
	}
	view, err := s.createIn(proj, title, text, issue, "", handover, action.Name, forkStart{}, StartOptions{Model: model, Access: access, Place: placeFor(s.placeSetting(), issue, place), Images: o.Images, Later: o.Later})
	return view, Created, err
}

// keepsPrompt says that a wake of the thread does not give its agent a new system prompt.
func (s *Threads) keepsPrompt(id string) bool {
	s.mu.Lock()
	in, _ := s.infoOf(id)
	s.mu.Unlock()
	p, err := s.agents.Named(in.Provider)
	return err == nil && p.Capabilities().KeepsPrompt
}

// settledIssueThread is the id and access of the settled thread of the project for the issue,
// the one that settled last, "" when none. A fork only shows its source's issue. It takes mu.
func (s *Threads) settledIssueThread(key string, issue int) (string, thread.Access) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, access, at := "", thread.Access(""), time.Time{}
	for name, e := range s.ended {
		in := e.info
		if in.Name.Project == key && in.Issue == strconv.Itoa(issue) && in.Fork == "" && (id == "" || e.at.After(at)) {
			id, access, at = name, in.Access, e.at
		}
	}
	return id, access
}

// AppPrompt starts each text the app writes to an agent but a slash command.
const AppPrompt = "APPLICATION_PROMPT: "

// FromApp marks text the app writes to the agent, so the agent does not take it for the owner's. A slash command
// stays as it is: Claude Code runs one only when it starts the prompt.
func FromApp(text string) string {
	if text == "" || strings.HasPrefix(text, "/") {
		return text
	}
	return AppPrompt + text
}

// createIn is Create in the project given, which need not be the current one, with the model, access, place and parent
// of o. A brief or a handover is added to the agent's system prompt. In a worktree the thread works on its issue's
// branch, or on a new one named from its title that starts at o.Base; else it runs in the project folder, or in the
// folder o names, on no branch.
func (s *Threads) createIn(proj project.Project, title, text string, issue int, brief, handover, action string, fork forkStart, o StartOptions) (Thread, error) {
	st, err := s.begin(proj, title, text, issue, brief, handover, action, fork, o)
	if err != nil {
		return Thread{}, err
	}
	if o.Later {
		return s.startLater(st)
	}
	view, err := s.startNow(st)
	if err != nil || fork.at == "" {
		return view, err
	}
	if err := s.forkOpens(st); err != nil {
		return Thread{}, err
	}
	return view, nil
}

// forkOpens waits until the agent of a new fork has the forked conversation, when it opens that before it takes
// anything. A fork whose agent does not open it goes: its chat would show what no conversation of the agent's holds.
func (s *Threads) forkOpens(st *starting) error {
	p, err := s.agents.Named(st.provider)
	if err != nil || !p.Capabilities().SessionFirst {
		return err
	}
	err = s.awaitSession(st.app, p.Label(), st.name, st.before)
	if err == nil || st.app.Err() != nil {
		return err
	}
	s.stopRun(st.app, st.name)
	s.Refresh()
	if left := s.DeleteAndWait(st.name.String(), false); left != nil {
		log.Printf("orchestrator: deleting the fork %s that did not open: %v", st.name, left)
	}
	return err
}

// DefaultModel is the model and effort a new thread in the current project gets from the agent's own settings
// when nothing else picks them; with model set, the effort is the one for that model.
func (s *Threads) DefaultModel(model string) project.Model {
	proj := s.Current()
	if proj.Dir == "" {
		return project.Model{}
	}
	p, err := s.agents.Of(model)
	if err != nil {
		return project.Model{Model: model}
	}
	return fill(p, proj.Dir, project.Model{Model: model})
}

// forkStart is what a fork starts from: the thread it forks and that thread's title, which a woken fork keeps, and for a
// new fork that thread's conversation, the message it forks at and its chat up to that message.
type forkStart struct {
	of, title, conversation, at string
	events                      []chat.Event
	side                        bool // the fork is a side chat of the thread it forks
}

// Fork starts a thread that continues the conversation of the thread id, live or ended, as a new conversation that
// ends at the message at: the uuid of a reply's last block. The fork has the same access, issue, model, effort and
// handover, starts in the folder the thread runs in, its worktree too, since Claude finds a conversation by its folder,
// and its chat starts as the source's does up to that reply. The issue is only shown: the fork has no branch and hears
// no pull request. It is refused while a clean-up of the thread runs, which may be removing that worktree.
func (s *Threads) Fork(id, at string) (Thread, error) {
	s.mu.Lock()
	in, found := s.infoOf(id)
	proj, known := s.projectOf(in)
	deleting := s.deleting[id]
	s.mu.Unlock()
	conversation := s.conversationOf(id)
	switch {
	case !found:
		return Thread{}, fmt.Errorf("No thread %s", id)
	case deleting:
		return Thread{}, fmt.Errorf("Thread %d is being deleted", s.Number(id))
	case conversation == "":
		return Thread{}, errors.New("This thread has no conversation to fork yet")
	case !known:
		return Thread{}, fmt.Errorf("The project of thread %s is gone", id)
	case s.life.CleaningUp(id):
		return Thread{}, fmt.Errorf("Thread %d is being cleaned up; fork it when that ends", s.Number(id))
	}
	p, err := s.agents.Named(in.Provider)
	if err != nil {
		return Thread{}, err
	}
	if !p.Capabilities().Fork {
		return Thread{}, fmt.Errorf("%s cannot fork a conversation", p.Label())
	}
	events, err := chat.ReadLog(s.chatLogPath(in.Name), 0)
	if err != nil {
		log.Printf("orchestrator: reading the chat log of %s: %v", id, err)
		return Thread{}, errors.New("Could not read the thread's chat")
	}
	cut, compacted := -1, -1
	for i, e := range events {
		switch {
		case e.UUID == at:
			cut = i
		case e.Kind == chat.KindCompact:
			compacted = i
		case e.Kind == chat.KindRewind && slices.IndexFunc(events, func(u chat.Event) bool { return u.Kind == chat.KindUser && u.ID == e.ID }) < cut:
			// The rewind took the message back, and an agent whose steps began again would find another one in its place.
			cut = -1
		}
	}
	if at == "" || cut < 0 {
		return Thread{}, errors.New("That message is not in the thread's chat")
	}
	if p.Capabilities().TurnsHoldJoined {
		if cut = lastOfTurn(events, cut); cut < 0 {
			return Thread{}, errors.New("Fork when the turn ends")
		}
	}
	if cut < chat.Began(events, p.Name()) {
		return Thread{}, fmt.Errorf("This reply is from before the thread changed to %s, so a fork cannot start there", p.Label())
	}
	// Claude resumes a compacted conversation from its last compaction, so --resume-session-at cannot find an earlier message.
	if cut < compacted {
		return Thread{}, errors.New("This message is from before the chat was compacted, so a fork cannot start there")
	}
	if _, err := os.Stat(in.Path); err != nil {
		return Thread{}, fmt.Errorf("%s is gone, so this thread cannot be forked there", in.Path)
	}
	issue, _ := strconv.Atoi(in.Issue)
	title, model := cmp.Or(in.Title, defaultTitle)+" (fork)", modelOf(in)
	fork := forkStart{of: id, title: cmp.Or(in.Title, defaultTitle), conversation: conversation, at: events[cut].UUID, events: forkedEvents(p, events, cut)}
	return s.createIn(proj, title, "", issue, "", s.handoverOf(id), "", fork, StartOptions{Provider: p.Name(), Model: model, Access: in.Access, Grant: in.Grant, Place: InProject, dir: in.Path})
}

// lastOfTurn is the last reply of the turn that the reply events[cut] is in, -1 while that turn runs.
func lastOfTurn(events []chat.Event, cut int) int {
	for i := cut + 1; i < len(events); i++ {
		switch e := events[i]; {
		case e.Kind == chat.KindTurnEnd || e.Kind == chat.KindExit || e.Kind == chat.KindStart:
			return cut
		case e.Kind == chat.KindMessage && e.Agent == "" && e.UUID != "":
			cut = i
		}
	}
	return -1
}

// forkedEvents are the source's events that the chat of a fork at its reply events[cut] starts with: those up to the
// reply, and for an agent that keeps whole turns also what it did after the reply and before the next message, or up to
// the turn's end when a message that joined the turn is part of it. The result of a tool may come after a message that did
// not wait for it. What comes after a denial, a subagent's too, may answer the reason, which is a message for the agent
// and which the log does not hold.
func forkedEvents(p agent.Provider, events []chat.Event, cut int) []chat.Event {
	kept := slices.Clone(events[:cut+1])
	if !p.Capabilities().WholeTurns {
		return kept
	}
	holds := func(call string) bool {
		return slices.ContainsFunc(kept, func(e chat.Event) bool { return e.Kind == chat.KindToolUse && e.ID == call && e.Agent == "" })
	}
	denied, over := false, false
	for _, e := range events[cut+1:] {
		own := e.Agent == ""
		switch {
		case e.Kind == chat.KindTurnEnd || e.Kind == chat.KindExit || e.Kind == chat.KindStart:
			return kept
		case e.Kind == chat.KindUser && (denied || !p.Capabilities().TurnsHoldJoined), own && e.Kind == chat.KindMessage, own && denied && e.Kind == chat.KindToolUse:
			over = true
		case e.Kind == chat.KindAnswer && e.Text == "deny":
			denied = true
		}
		if !over || e.Kind == chat.KindToolResult && holds(e.Parent) {
			kept = append(kept, e)
		}
	}
	return kept
}

// copyChat writes the fork's chat log before the fork's host opens it: the source's events, with the turn they stop in
// ended at the last of them, and copies the images they show into the fork's folder. Drafts are left out, and so are
// queued messages and those not sent, which only the source's host held: a message Claude took in is logged again as
// a user event. The source's run starts are left out too, since the fork's host logs its own, unless the source changed
// its agent: they then tell the runs apart, marked as copied. The tokens its model calls used are the source's row's. restore removes what it wrote, for a fork that did not start.
func (s *Threads) copyChat(fork forkStart, to thread.Name) (restore func(), err error) {
	from, err := thread.ParseName(fork.of)
	if err != nil {
		return nil, err
	}
	restore = func() {
		_ = os.Remove(s.chatLogPath(to))
		_ = os.RemoveAll(s.chatMediaDir(to))
	}
	chatLog, err := chat.OpenLog(s.chatLogPath(to))
	if err != nil {
		return nil, fmt.Errorf("copying the chat: %w", err)
	}
	err = s.copyEvents(chatLog, fork.events, from, to)
	if closeErr := chatLog.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		restore()
		return nil, fmt.Errorf("copying the chat: %w", err)
	}
	return restore, nil
}

// copyEvents appends the events and a turn's end to the fork's log, and copies each image they show from the source's
// folder, by its name. The events name the copies, since the source and its images may be deleted.
func (s *Threads) copyEvents(chatLog *chat.Log, events []chat.Event, from, to thread.Name) error {
	changed := slices.ContainsFunc(events, func(e chat.Event) bool { return e.Fresh })
	for _, e := range events {
		switch e.Kind {
		case chat.KindDraft, chat.KindQueued, chat.KindUnsent, chat.KindUsage:
			continue
		case chat.KindStart:
			if !changed {
				continue
			}
			e.Copied, e.Text = true, ""
		}
		e.Files = slices.Clone(e.Files)
		for i, file := range e.Files {
			e.Files[i] = filepath.Join(s.chatMediaDir(to), filepath.Base(file))
			data, err := os.ReadFile(filepath.Join(s.chatMediaDir(from), filepath.Base(file)))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return err
			}
			if err := atomicfile.Write(e.Files[i], data, 0o600); err != nil {
				return err
			}
		}
		if _, err := chatLog.Append(e); err != nil {
			return err
		}
	}
	_, err := chatLog.Append(chat.Event{Kind: chat.KindTurnEnd, At: events[len(events)-1].At})
	return err
}

// modelOf is the model, effort and fast mode a thread runs with.
func modelOf(in term.Info) project.Model {
	return project.Model{Model: in.Model, Effort: in.Effort, Fast: in.Fast}
}

// fill sets what model leaves unset from the agent's own settings, skipping a value the agent would not accept. An
// effort the model does not take is left out, as one picked before the agent's models changed.
func fill(p agent.Provider, dir string, model project.Model) project.Model {
	l := p.Fill(dir, agent.Launch{Model: model.Model, Effort: model.Effort})
	if p.ValidModel(l.Model, "") == nil {
		model.Model = l.Model
	}
	model.Effort = l.Effort
	if validEffort(p, model.Model, l.Effort) != nil {
		model.Effort = ""
	}
	return model
}

// validEffort reports an effort the agent would not accept for the model, or for any of its models when it does not know
// that one.
func validEffort(p agent.Provider, model, effort string) error {
	if p.ValidModel(model, "") != nil {
		model = ""
	}
	return p.ValidModel(model, effort)
}

// reserve mints the name of a new thread. It takes mu.
func (s *Threads) reserve(proj project.Project) (thread.Name, context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return thread.Name{Project: proj.Key(), Token: thread.NewToken()}, s.ctx
}

// launch starts the agent of the thread under its host in tmux, in dir, a worktree on branch when branch is set. The
// host gets a new token, which the token it had before no longer matches. A child, whose parent is set, learns which
// thread it works for. It returns the last event of the thread's runs before this one.
func (s *Threads) launch(ctx context.Context, p agent.Provider, name thread.Name, title string, proj project.Project, dir, branch string, issue int, model project.Model, conversation, brief, handover string, access, grant thread.Access, action string, fork forkStart, parent string) (before int64, err error) {
	env := []string{
		"ORCHESTRATOR_THREAD=" + name.String(),
		mcp.ControlEnv + "=" + control.SocketPath(s.stateDir),
	}
	tmp := s.tmpDir(name)
	if err := os.MkdirAll(tmp, 0o700); err != nil {
		return 0, fmt.Errorf("making the thread's temp folder: %w", err)
	}
	env = append(env, "TMPDIR="+tmp)
	if handover != "" {
		if err := atomicfile.Write(s.handoverPath(name), []byte(handover), 0o600); err != nil {
			return 0, fmt.Errorf("saving the handover: %w", err)
		}
	}
	browser := s.hasBrowser(proj, brief)
	if browser {
		agentEnv, err := s.browsers.AgentEnv(name.String(), tmp)
		if err != nil {
			log.Printf("orchestrator: thread %s starts without its browser: %v", name, err)
			browser = false
		}
		env = append(env, agentEnv...)
	}
	parentTitle := ""
	if parent != "" {
		parentTitle = s.titleOf(parent)
	}
	tctx, cancel := context.WithTimeout(ctx, tmuxTimeout)
	defer cancel()
	if err := s.github.Grant(tctx, name.String(), dir); err != nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			s.github.Revoke(name.String())
		}
	}()
	env = s.reachGitHub(name.String(), env)
	l := launchFor(p.AskTool(), model, conversation, brief, handover, access, grant, browser, fork, parentTitle, issue, isTempBranch(name, branch))
	l.TmpDir, l.ForkAt, l.MCPConfig, l.ShellFile = tmp, fork.at, s.mcpConfigPath(name), s.github.Way(name.String()).Shell
	if err := p.Prepare(l); err != nil {
		return 0, err
	}
	env = append(env, p.Env(l)...)
	launchFile := ""
	if p.Capabilities().LaunchFile {
		launchFile = s.launchPath(name)
	}
	argv, err := s.hosted(name, p.Name(), launchFile, s.withoutRefused(p.Name(), p.Command(l)), grant != "", s.changeFlags(name, p.Name(), model.Model, conversation))
	if err != nil {
		return 0, err
	}
	defer func() {
		if err != nil {
			s.mu.Lock()
			s.forgetToken(name)
			s.mu.Unlock()
		}
	}()
	if err := s.mintToken(name, p.Capabilities().ToolLimit); err != nil {
		return 0, err
	}
	if launchFile != "" {
		if err := writeLaunch(launchFile, l); err != nil {
			return 0, err
		}
	}
	runs := s.lastRunEvent(name, 0)
	if err := s.start(tctx, p.Name(), name, title, dir, branch, env, argv, issue, model, access, grant, action, fork, parent); err != nil {
		// An agent that ends at once takes its tmux session with it, and then its own reason says more than tmux's.
		if last := s.lastRunEvent(name, runs.Seq); last.Kind == chat.KindExit && last.Text != "" {
			return 0, errors.New(util.FirstLine(last.Text))
		}
		return 0, err
	}
	return runs.Seq, nil
}

// lastRunEvent is the last of the thread's events after the event after that begin a run or a session of its agent, or
// end a run.
func (s *Threads) lastRunEvent(name thread.Name, after int64) chat.Event {
	events, err := chat.ReadLog(s.chatLogPath(name), after, chat.KindStart, chat.KindInit, chat.KindExit)
	if err != nil || len(events) == 0 {
		return chat.Event{}
	}
	return events[len(events)-1]
}

// awaitSession waits, for at most sessionWait, until the agent, called label, that the thread's host runs has its
// session. The error is the agent's own reason. before is the last event of the runs before this one. It can take long,
// so the caller holds no lock that another thread needs.
func (s *Threads) awaitSession(ctx context.Context, label string, name thread.Name, before int64) error {
	if err := s.awaitHost(name, before); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, sessionWait)
	defer cancel()
	_ = host.Subscribe(ctx, s.hostSocket(name), before, func(e chat.Event) {
		if e.Kind == chat.KindInit || e.Kind == chat.KindExit {
			cancel()
		}
	})
	switch last := s.lastRunEvent(name, before); last.Kind {
	case chat.KindInit:
		return nil
	case chat.KindExit:
		return errors.New(cmp.Or(util.FirstLine(last.Text), label+" ended before its session began"))
	}
	return errors.New(label + " did not start its session in time")
}

// launchPath is the file that hands the thread's host what the agent's command line cannot carry.
func (s *Threads) launchPath(name thread.Name) string {
	return filepath.Join(filepath.Dir(s.hostSocket(name)), name.Token+".launch.json")
}

func writeLaunch(path string, l agent.Launch) error {
	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return fmt.Errorf("saving what the thread starts with: %w", err)
	}
	return nil
}

// reachGitHub is env with the way of the thread id to GitHub, whose gh goes first on its PATH.
func (s *Threads) reachGitHub(id string, env []string) []string {
	way := s.github.Way(id)
	path := cmp.Or(environ.Get(env, "PATH"), environ.Get(s.tmux.Env(), "PATH"))
	return environ.With(env, append(way.Env, "PATH="+way.Bin+string(os.PathListSeparator)+path)...)
}

// regrantGitHub gives each live thread that has no pass a new one: those another run of the app started, whose passes
// ended with it. It needs mu.
func (s *Threads) regrantGitHub() {
	for _, in := range s.info {
		id := in.Name.String()
		if s.starting[id] != nil || s.github.Granted(id) {
			continue
		}
		go func() {
			if err := s.github.Grant(s.context(), id, in.Path); err != nil {
				log.Printf("orchestrator: thread %s cannot reach GitHub: %v", id, err)
			}
			if !s.Has(id) { // it went to sleep meanwhile
				s.github.Revoke(id)
			}
		}()
	}
}

// hosted is argv run under this app's own host command as the agent provider, with the thread's chat log and socket, the
// launch file when there is one, kept in plan mode when planOnly, and with more of the host's flags. It makes the socket's folder private, as the host
// asks; a folder an older run made may be wider, and it is the app's own.
func (s *Threads) hosted(name thread.Name, provider, launchFile string, argv []string, planOnly bool, more []string) ([]string, error) {
	socket := s.hostSocket(name)
	if len(socket) > host.MaxSocketPath {
		return nil, fmt.Errorf("the thread socket path is too long: %d bytes, over the %d a unix socket takes", len(socket), host.MaxSocketPath)
	}
	dir := filepath.Dir(socket)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("making the thread's socket folder: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("making the thread's socket folder private: %w", err)
	}
	cmd := []string{s.binary, "host", "--log", s.chatLogPath(name), "--socket", socket, "--provider", provider}
	if launchFile != "" {
		cmd = append(cmd, "--launch", launchFile)
	}
	if planOnly {
		cmd = append(cmd, "--plan-only")
	}
	cmd = append(cmd, more...)
	return append(append(cmd, "--"), argv...), nil
}

// mcpConfig is the MCP config a thread's Claude starts the orchestrator server with.
type mcpConfig struct {
	Servers map[string]mcpServer `json:"mcpServers"`
}

type mcpServer struct {
	Command string            `json:"command"`
	Args    []string          `json:"args"`
	Env     map[string]string `json:"env"`
}

// mcpConfigPath is the MCP config of the thread's host, beside its socket in the private folder.
func (s *Threads) mcpConfigPath(name thread.Name) string {
	return filepath.Join(filepath.Dir(s.hostSocket(name)), name.Token+".mcp.json")
}

// mintToken makes a new token for the thread's host and writes the MCP config that hands it to the orchestrator server,
// in the host's private folder, so it is in no command line and in no environment but the server's. limit is how long the
// agent lets a call of the server's tools run, 0 for long enough. It takes mu.
func (s *Threads) mintToken(name thread.Name, limit time.Duration) error {
	raw := make([]byte, 32)
	rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	env := map[string]string{mcp.TokenEnv: token, mcp.ControlEnv: control.SocketPath(s.stateDir)}
	if limit > 0 {
		env[mcp.LimitEnv] = limit.String()
	}
	data, err := json.Marshal(mcpConfig{Servers: map[string]mcpServer{mcp.Server: {Command: s.binary, Args: []string{"mcp"}, Env: env}}})
	if err != nil {
		return err
	}
	if err := atomicfile.Write(s.mcpConfigPath(name), data, 0o600); err != nil {
		return fmt.Errorf("saving the thread's MCP config: %w", err)
	}
	s.mu.Lock()
	s.tokens[name.String()] = tokenSum(token)
	s.mu.Unlock()
	return nil
}

// forgetToken makes the token of the thread's host match no thread, and removes the config that holds it, with the
// thread's launch file and its pass to GitHub. It needs mu.
func (s *Threads) forgetToken(name thread.Name) {
	s.github.Revoke(name.String())
	delete(s.tokens, name.String())
	for _, path := range []string{s.mcpConfigPath(name), s.launchPath(name)} {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Printf("orchestrator: removing what thread %s started with: %v", name, err)
		}
	}
}

// readTokens takes the token of each live thread whose token it does not hold from the thread's MCP config: a thread
// the app started before it restarted keeps its token. It needs mu.
func (s *Threads) readTokens() {
	for _, in := range s.info {
		if _, ok := s.tokens[in.Name.String()]; ok {
			continue
		}
		data, err := os.ReadFile(s.mcpConfigPath(in.Name))
		if err != nil {
			continue
		}
		var c mcpConfig
		if json.Unmarshal(data, &c) != nil {
			continue
		}
		if token := c.Servers[mcp.Server].Env[mcp.TokenEnv]; token != "" {
			s.tokens[in.Name.String()] = tokenSum(token)
		}
	}
}

// tokenSum is what the app keeps of a token: the token itself is only in the host's MCP config.
func tokenSum(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ThreadOfToken is the live thread, under a host and not deleted, whose host the token was made for. A token from
// before the thread's latest start, or of a thread that settled, names none.
func (s *Threads) ThreadOfToken(token string) (string, bool) {
	if token == "" {
		return "", false
	}
	sum := tokenSum(token)
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, held := range s.tokens {
		if subtle.ConstantTimeCompare([]byte(held), []byte(sum)) == 1 && !s.deleted[id] && slices.ContainsFunc(s.info, func(in term.Info) bool { return in.Name.String() == id }) {
			return id, true
		}
	}
	return "", false
}

// register adds the new thread, which runs in work, to the list and returns its row. fork is what it was forked from
// and parent the thread that delegated to it, if any. It takes mu.
func (s *Threads) register(name thread.Name, title string, work workPlace, issue int, provider string, model project.Model, created time.Time, access, grant thread.Access, action string, fork forkStart, parent string) Thread {
	s.mu.Lock()
	defer s.mu.Unlock()
	if fork.at != "" {
		rec := thread.Record{Thread: name.String(), State: thread.Idle, At: created}
		// A later read of the state file has no newer At, so it never adds the start to this record, and tmux dates a
		// thread only to the second: a delete's heir is the fork that started last.
		rec.ForkAt, rec.Created, rec.Woke = fork.at, created.UnixMilli(), created.UnixMilli()
		if err := bus.WriteState(s.stateDir, rec); err != nil {
			log.Printf("orchestrator: saving where %s was forked: %v", name, err)
		}
		s.records[rec.Thread] = rec
	}
	in := term.Info{Name: name, Title: title, Path: work.dir, Branch: work.branch, Provider: provider, Model: model.Model, Effort: model.Effort, Fast: model.Fast, Access: access, Action: action, Fork: fork.of, Side: fork.side, Grant: grant, Parent: parent, Created: created}
	if issue > 0 {
		in.Issue = strconv.Itoa(issue)
	}
	if i := slices.IndexFunc(s.info, func(i term.Info) bool { return i.Name == name }); i < 0 {
		s.info = append(s.info, in)
	} else if st := s.starting[name.String()]; st != nil {
		s.info[i] = in
		st.launched = true
	}
	s.number()
	s.sync()
	for _, v := range s.list() {
		if v.ID == name.String() {
			return v
		}
	}
	return Thread{}
}

func (s *Threads) start(ctx context.Context, provider string, name thread.Name, title, dir, branch string, env, argv []string, issue int, model project.Model, access, grant thread.Access, action string, fork forkStart, parent string) error {
	if err := s.tmux.NewSession(ctx, name, title, dir, env, argv, startCols, startRows); err != nil {
		return err
	}
	tag := func(err error) error {
		if err == nil {
			return nil
		}
		// Without its tags the thread would be a stray: untracked, and tmux would still run it.
		killCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), tmuxTimeout)
		defer cancel()
		_ = s.tmux.Kill(killCtx, name)
		return err
	}
	if issue > 0 {
		if err := tag(s.tmux.SetIssue(ctx, name, issue)); err != nil {
			return err
		}
	}
	// The access tag makes the session a thread, so the agent comes before it: without its agent it would be taken for Claude's.
	if err := tag(s.tmux.SetProvider(ctx, name, provider)); err != nil {
		return err
	}
	if err := tag(s.tmux.SetAccess(ctx, name, access)); err != nil {
		return err
	}
	if action != "" {
		if err := tag(s.tmux.SetAction(ctx, name, action)); err != nil {
			return err
		}
	}
	if fork.of != "" {
		if err := tag(s.tmux.SetFork(ctx, name, fork.of)); err != nil {
			return err
		}
	}
	if fork.side {
		if err := tag(s.tmux.SetSide(ctx, name)); err != nil {
			return err
		}
	}
	if grant != "" {
		if err := tag(s.tmux.SetGrant(ctx, name, grant)); err != nil {
			return err
		}
	}
	if parent != "" {
		if err := tag(s.tmux.SetParent(ctx, name, parent)); err != nil {
			return err
		}
	}
	if branch != "" {
		if err := tag(s.tmux.SetBranch(ctx, name, branch)); err != nil {
			return err
		}
	}
	if model != (project.Model{}) {
		return tag(s.tmux.SetModel(ctx, name, model.Model, model.Effort, model.Fast))
	}
	return nil
}

// giveHost sends text to the agent through the thread's host once its socket takes connections.
func (s *Threads) giveHost(ctx context.Context, name thread.Name, text string) {
	if err := toHost(ctx, s.hostSocket(name), host.Message{Text: text}, hostWait); err != nil {
		log.Printf("orchestrator: thread %s did not get its first prompt: %v", name, err)
	}
}

// toHost sends m to the agent through the host at socket once its socket takes connections, waiting at most wait.
func toHost(ctx context.Context, socket string, m host.Message, wait time.Duration) error {
	ready, cancel := context.WithTimeout(ctx, wait)
	err := host.Ready(ready, socket)
	cancel()
	if err != nil {
		return err
	}
	_, err = host.SendMessage(ctx, socket, m)
	return err
}

// send gives text to the thread through its host, and reports whether the host takes it only later.
func (s *Threads) send(ctx context.Context, name thread.Name, text string) (later bool) {
	err := toHost(ctx, s.hostSocket(name), host.Message{Text: text}, hostStarting)
	if err != nil && !takesLater(err) {
		log.Printf("orchestrator: thread %s did not get a prompt: %v", name, err)
	}
	return takesLater(err)
}

// takesLater says whether a host refused a message only for now: while an approval waits, while it is held for a
// restart, or while the conversation goes back to before a message. The message is then held.
func takesLater(err error) bool {
	return errors.Is(err, host.ErrApprovalWaits) || errors.Is(err, host.ErrRestarting) || errors.Is(err, host.ErrRewinding)
}

// wake sends the prompt to the thread once its turn is over and it is not waiting on the user:
// sent while an approval waits, the text would deny it. A prompt already held for the thread
// is not held again. A settled thread is woken for it first.
func (s *Threads) wake(ctx context.Context, t target, prompt string) {
	s.mu.Lock()
	restarting := s.restarting[t.id]
	if restarting {
		s.holdCommand(t.id, prompt)
	}
	s.mu.Unlock()
	if restarting {
		return
	}
	if t.ended && !s.wakeFor(t) {
		return
	}
	name, err := thread.ParseName(t.id)
	if err != nil {
		return
	}
	s.mu.Lock()
	held := holdsPrompts(s.stateOf(t.id)) || s.restarting[t.id]
	if held {
		s.holdCommand(t.id, prompt)
	}
	s.mu.Unlock()
	if !held && s.send(ctx, name, prompt) {
		s.mu.Lock()
		s.holdCommand(t.id, prompt)
		s.mu.Unlock()
	}
}

// holdCommand holds the prompt for the thread, once. It needs mu.
func (s *Threads) holdCommand(id, prompt string) {
	if h := (heldPrompt{Told: Told{Text: prompt}, command: true}); !slices.Contains(s.wakes[id], h) {
		s.wakes[id] = append(s.wakes[id], h)
	}
}

// wakeFor wakes the settled thread of t for a pull request's command and says whether it runs. A thread with an issue
// stays settled when the issue has another live thread, which keeps the issue's branch.
func (s *Threads) wakeFor(t target) bool {
	if name, err := thread.ParseName(t.id); err == nil {
		s.startWake(name)() // as createForIssue does
	}
	s.issueMu.Lock()
	defer s.issueMu.Unlock()
	if t.issue != 0 {
		if live := s.liveIssueThread(t.proj.Key(), t.issue); live != "" {
			return live == t.id
		}
	}
	if _, err := s.wakeOrJoin(t.id, ""); err != nil {
		fmt.Fprintf(os.Stderr, "orchestrator: waking thread %s for the PR on its branch: %v\n", t.id, err)
		return false
	}
	return true
}

// whenTurnEnds runs then once the thread is neither working nor waiting on the owner, or is gone: at once when it is
// so now. A PR that merged or closed mid-turn settles the thread this way, so its turn is not cut off.
func (s *Threads) whenTurnEnds(id string, then func()) {
	s.mu.Lock()
	if s.turnRuns(id) {
		s.afterTurn[id] = append(s.afterTurn[id], then)
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	then()
}

// endTurns runs what waited for a turn that ended or a thread that went. The commands held for such a thread are
// dropped: they came for the PR that has merged or closed since, and sent now they would start a turn the settle cuts
// off, or wake a thread that went. It needs mu.
func (s *Threads) endTurns() {
	for id, then := range s.afterTurn {
		if s.turnRuns(id) {
			continue
		}
		delete(s.afterTurn, id)
		s.dropCommands(id)
		go func() {
			for _, f := range then {
				f()
			}
		}()
	}
}

// turnRuns says whether the live thread's turn runs: it works, or it waits on the owner's answer to an approval, its own
// or a subagent's. A reply that ends in a question waits too, but its turn is over. It needs mu.
func (s *Threads) turnRuns(id string) bool {
	if _, live := s.seen[id]; !live {
		return false
	}
	return s.stateOf(id) == thread.Working || s.asks(id)
}

// awaitsOwner says whether the thread waits on the owner in the middle of its turn, for a permission or a question tool.
func awaitsOwner(rec thread.Record) bool {
	// Only a prompt waits in the middle of a turn. A thread that waits after a reply that asks keeps its waiting state
	// through events that change no state, such as its Claude's exit, which are no prompt.
	return rec.State == thread.Waiting && rec.Event == "Notification"
}

// asks says whether an approval of the thread waits on the owner's answer, which a message from a thread would deny:
// in the middle of its turn, as its state says, or a subagent's after its turn ended, as its chat log says. It needs mu.
func (s *Threads) asks(id string) bool {
	return awaitsOwner(s.records[id]) || s.background[id].Asks
}

func holdsPrompts(state thread.State) bool {
	return state == thread.Working || state == thread.Waiting
}

// heldPrompt waits for its thread to take it. A command, for the thread's PR, waits until the thread neither works nor
// waits on the owner; a message a thread told it waits only while the thread waits on the owner's answer to an
// approval, which the message would deny. nextTurn holds a child's result a stop kept until the thread's next turn or
// run starts (NextTurn): it starts none itself, and wakes no thread.
type heldPrompt struct {
	Told
	command, nextTurn bool
}

// toldHeld says whether a message a thread told the thread id is held for it, or being sent, that goes before a new
// one: a result kept for the next turn does not. It needs mu.
func (s *Threads) toldHeld(id string) bool {
	return s.delivering[id] || slices.ContainsFunc(s.wakes[id], func(h heldPrompt) bool { return !h.command && !h.nextTurn })
}

// dropCommands drops the commands held for the thread and keeps the messages threads told it. It needs mu.
func (s *Threads) dropCommands(id string) {
	if kept := slices.DeleteFunc(s.wakes[id], func(h heldPrompt) bool { return h.command }); len(kept) > 0 {
		s.wakes[id] = kept
	} else {
		delete(s.wakes, id)
	}
}

// deliverWakes sends what was held for each thread once it may take it, in order. A thread that settled meanwhile, by
// itself or at the owner's ask, is woken for the messages threads told it, and one that stopped by itself is woken for
// its commands too; Settle drops the commands of a thread the owner or a clean-up settled. A thread whose held prompts
// are being sent is passed over until they are, so nothing held after them overtakes them. It needs mu.
func (s *Threads) deliverWakes() {
	for id, all := range s.wakes {
		// A thread a delete runs for is not woken for what is held for it: the delete drops it, or, when it is refused,
		// the thread gets it then. One that restarts wakes by itself, or is put to sleep meanwhile, which drops commands.
		if s.delivering[id] || s.deleting[id] || s.restarting[id] {
			continue
		}
		_, live := s.seen[id]
		var now, later []heldPrompt
		for _, h := range all {
			if h.nextTurn || live && s.holds(id, h) {
				later = append(later, h)
			} else {
				now = append(now, h)
			}
		}
		if len(now) == 0 {
			continue
		}
		if len(later) == 0 {
			delete(s.wakes, id)
		} else {
			s.wakes[id] = later
		}
		s.delivering[id] = true
		go s.deliverHeld(s.ctx, id, live, now)
	}
}

// deliverHeld sends the prompts deliverWakes took for the thread, in order, waking it first when it is not live. A
// message its host takes only later goes back to be held, with every prompt after it.
func (s *Threads) deliverHeld(ctx context.Context, id string, live bool, now []heldPrompt) {
	refused := false
	defer func() { s.doneDelivering(id, refused) }()
	name, err := thread.ParseName(id)
	if err != nil {
		return
	}
	if !live {
		t, err := s.target(id)
		var told []heldPrompt
		for _, h := range now {
			switch {
			case !h.command:
				told = append(told, h)
			case err == nil:
				s.wake(ctx, t, h.Text)
			}
		}
		if len(told) == 0 {
			return
		}
		if err := s.awaken(id); err != nil {
			log.Printf("orchestrator: thread %s did not get %d messages held for it: %v", id, len(told), err)
			for _, h := range told {
				h.gone(err)
			}
			return
		}
		now = told
	}
	for i, h := range now {
		var err error
		if h.command {
			refused = s.send(ctx, name, h.Text)
		} else {
			_, err = s.deliverRanked(name, h.Told)
			refused = takesLater(err)
		}
		var ranked *outranked
		switch {
		case refused:
			s.hold(id, now[i:]...)
			return
		case errors.As(err, &ranked):
			log.Printf("orchestrator: dropped a message held for thread %s from %s: %v", id, h.From, err)
		case err != nil:
			log.Printf("orchestrator: thread %s did not get a message from %s: %v", id, cmp.Or(h.From, "orchestrator"), err)
		}
		h.gone(err)
	}
}

// holds says whether the live thread id keeps the prompt h held: a command while the thread works or waits on the owner,
// a message a thread told it while an approval of the thread waits on the owner, whose answer the message would be
// taken for, and either while SettleIdle puts it to sleep or a change of access, agent or model restarts it. It needs mu.
func (s *Threads) holds(id string, h heldPrompt) bool {
	if s.idling[id] || s.restarting[id] {
		return true
	}
	if h.command {
		return holdsPrompts(s.stateOf(id))
	}
	return s.asks(id)
}

// doneDelivering ends the sending of the thread's held prompts. What was held meanwhile goes now, unless the host
// refused a message, which then waits for the next change of the thread's state. It takes mu.
func (s *Threads) doneDelivering(id string, refused bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.delivering, id)
	if !refused {
		s.deliverWakes()
	}
}

// Told is a message for a thread: its text and the thread it is from, "" for the app. Body is the sender's bare words,
// which Text frames for Claude, and Result marks a child's result; the log keeps both for the chat to show. Steer stops
// the turn that runs so the thread takes it in now. Ranked holds a message a thread sends of its own accord to the rank
// rule: it may reach no thread whose access is above its own, when it is told and again when it goes, also after being
// held. Done, when set, gets how a message Tell held ended: nil once its thread took it, else why it was dropped. It
// gets one value and must have room for it.
type Told struct {
	From, Text, Body      string
	Result, Steer, Ranked bool
	Done                  chan<- error
}

// gone tells m's sender how the held message ended, when it asked to know.
func (m Told) gone(err error) {
	if m.Done == nil {
		return
	}
	select {
	case m.Done <- err:
	default:
	}
}

// Tell gives m to the thread id and returns the id its host logged it under, "" while it is held. A settled thread is
// woken for it, but for a child's result while a clean-up of it is due or runs: that waits for its next wake. A thread that waits on the owner's answer to an approval holds it until the answer, so it never denies
// the approval, one whose host is held for a restart until it runs again, and one whose conversation goes back to before a message until it has; one with messages held, or being sent,
// holds it after them. A working thread's host queues it, for the
// turn's next step or, with Steer, at once. A thread that is deleted or being deleted takes none.
func (s *Threads) Tell(id string, m Told) (string, error) {
	name, err := thread.ParseName(id)
	if err != nil {
		return "", err
	}
	if m.Ranked {
		s.childMu.Lock()
		err := s.outranks(id, m.From)
		s.childMu.Unlock()
		if err != nil {
			return "", err
		}
	}
	if m.Result && s.asleepForCleanup(id) {
		s.mu.Lock()
		// Asked again under the lock: a thread deleted meanwhile has had its messages dropped, and one woken has had its
		// next turn start, so a result held for either would wait forever. A child deleted meanwhile has had its results
		// dropped, so its result is too.
		if s.deleted[m.From] || s.deleting[m.From] {
			s.mu.Unlock()
			return "", ErrToldDeleted
		}
		if _, settled := s.ended[id]; settled {
			s.wakes[id] = append(s.wakes[id], heldPrompt{Told: m, nextTurn: true})
			s.mu.Unlock()
			return "", nil
		}
		s.mu.Unlock()
	}
	s.mu.Lock()
	// Held before the wake, which would wait for the restart to end and let a later message go first.
	if s.restarting[id] && !s.deleted[id] && !s.deleting[id] {
		s.wakes[id] = append(s.wakes[id], heldPrompt{Told: m})
		s.mu.Unlock()
		return "", nil
	}
	s.mu.Unlock()
	if err := s.awaken(id); err != nil {
		return "", err
	}
	s.mu.Lock()
	if s.asks(id) || s.idling[id] || s.restarting[id] || s.toldHeld(id) {
		s.wakes[id] = append(s.wakes[id], heldPrompt{Told: m})
		s.mu.Unlock()
		return "", nil
	}
	s.delivering[id] = true
	s.mu.Unlock()
	msg, err := s.deliverRanked(name, m)
	refused := takesLater(err)
	if refused {
		s.hold(id, heldPrompt{Told: m})
		msg, err = "", nil
	}
	s.doneDelivering(id, refused)
	return msg, err
}

// asleepForCleanup says whether the thread sleeps with a clean-up due or running: a child's result does not wake it,
// and waits for its next wake. It waits for the first look at the PRs after a start. It takes mu.
func (s *Threads) asleepForCleanup(id string) bool {
	s.mu.Lock()
	_, settled := s.ended[id]
	s.mu.Unlock()
	return settled && s.life.cleanupDue(s.context(), id)
}

// outranked is the rank rule's refusal: a thread with access may not message a thread with more.
type outranked struct{ from, to thread.Access }

func (e *outranked) Error() string {
	return fmt.Sprintf("A thread with %s access cannot message a thread with %s access", e.from, e.to)
}

// outranks is an *outranked when the thread id's access ranks above the grant of the thread from, which may then not
// message it. A thread that is gone ranks as Read. It needs childMu, under which an access changes.
func (s *Threads) outranks(id, from string) error {
	a, b := cmp.Or(s.GrantOf(from), thread.Read), cmp.Or(s.AccessOf(id), thread.Read)
	if b.Rank() > a.Rank() {
		return &outranked{from: a, to: b}
	}
	return nil
}

// deliverRanked is deliver for a message that passes the rank rule now, checked under childMu, as an access changes.
// The lock is not held for the send itself: a host that is slow to answer would hold up every delegation and change of
// access.
func (s *Threads) deliverRanked(name thread.Name, m Told) (string, error) {
	if m.Ranked {
		s.childMu.Lock()
		err := s.outranks(name.String(), m.From)
		s.childMu.Unlock()
		if err != nil {
			return "", err
		}
	}
	return s.deliver(name, m)
}

// awaken makes sure the thread id runs, waking it when it has settled, once a clean-up of it that runs now has ended. A
// thread that is deleted or being deleted or is unknown is an error.
func (s *Threads) awaken(id string) error {
	name, err := thread.ParseName(id)
	if err != nil {
		return err
	}
	if name.IsShell() {
		return errNotThread
	}
	s.mu.Lock()
	_, settled := s.ended[id]
	_, live := s.liveInfo(id)
	deleted, deleting := s.deleted[id], s.deleting[id]
	n := s.nums[id]
	s.mu.Unlock()
	switch {
	case deleted:
		return fmt.Errorf("Thread %s was deleted", id)
	case deleting:
		return fmt.Errorf("Thread %d is being deleted", n)
	case settled:
		s.awaitCleanup(id)
		_, err := s.wakeOrJoin(id, "")
		return err
	case !live:
		return fmt.Errorf("No thread %s", id)
	}
	return nil
}

// awaitCleanup waits, at most gitTimeout, for a clean-up of the thread that runs now to end: a wake is refused while
// one runs, and a message for the thread wakes it once the clean-up is over instead of failing.
func (s *Threads) awaitCleanup(id string) {
	ctx, cancel := context.WithTimeout(s.context(), gitTimeout)
	defer cancel()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for s.life.CleaningUp(id) {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// HoldsTold says whether a message a thread told the thread id is held for it, or held prompts are being given to it
// now, a PR update among them: each starts a turn once it goes. It takes mu.
func (s *Threads) HoldsTold(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.toldHeld(id)
}

// Reported is the seq of the child's latest turn_end whose result went to its parent, 0 when none did, as its state
// file says: a thread no event has reported on yet has no record in the app.
func (s *Threads) Reported(id string) int64 {
	rec, err := bus.ReadState(s.stateDir, id)
	if err != nil {
		log.Printf("orchestrator: reading the state of thread %s: %v", id, err)
	}
	return rec.Reported
}

// SetReported records that the result of the child's turn that ended at the seq went to its parent, in the records the
// app holds and in the child's state file, so the app never sends it again, also after a restart. It takes mu.
func (s *Threads) SetReported(id string, seq int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if rec, ok := s.records[id]; ok && rec.Reported < seq {
		rec.Reported = seq
		s.records[id] = rec
	}
	if e, ok := s.ended[id]; ok && e.rec.Reported < seq {
		e.rec.Reported = seq
	}
	rec, err := bus.ReadState(s.stateDir, id)
	if err != nil {
		return fmt.Errorf("reading the state of thread %s: %w", id, err)
	}
	if rec.Thread == "" || rec.Reported >= seq {
		return nil
	}
	rec.Reported = seq
	if err := bus.WriteState(s.stateDir, rec); err != nil {
		return fmt.Errorf("saving the state of thread %s: %w", id, err)
	}
	return nil
}

// NextTurn hears that the thread id took a message or started a run: the results a stop kept for its next turn go now.
// It takes mu.
func (s *Threads) NextTurn(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, asleep := s.ended[id]; asleep {
		return // a follower that started as the thread went to sleep
	}
	kept := false
	for i, h := range s.wakes[id] {
		if h.nextTurn {
			s.wakes[id][i].nextTurn, kept = false, true
		}
	}
	if kept {
		s.deliverWakes()
	}
}

// DropTold drops the messages threads told the thread id that are held for it, and says how many: a thread stopped
// at another thread's ask must not start a new turn for them once its approval ends. A child's result is kept for the
// thread's next turn instead, since nothing would send it again. It takes mu.
func (s *Threads) DropTold(id string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropTold(id, errToldStopped)
}

var (
	errToldStopped = errors.New("it was stopped")
	// ErrToldDeleted is what Tell, or a held message's Done, gives when the thread or the child whose result it is was
	// deleted.
	ErrToldDeleted = errors.New("it was deleted")
)

// dropTold drops the messages threads told the thread that are held for it, logs it with why, which each one's Done
// gets, and says how many. A stop keeps each child's result, held for the thread's next turn. It needs mu.
func (s *Threads) dropTold(id string, why error) int {
	all := s.wakes[id]
	var kept []heldPrompt
	for _, h := range all {
		switch {
		case h.command:
		case h.Result && errors.Is(why, errToldStopped):
			h.nextTurn = true
		default:
			h.gone(why)
			continue
		}
		kept = append(kept, h)
	}
	dropped := len(all) - len(kept)
	if dropped == 0 {
		if len(kept) > 0 {
			s.wakes[id] = kept
		}
		return 0
	}
	if len(kept) > 0 {
		s.wakes[id] = kept
	} else {
		delete(s.wakes, id)
	}
	log.Printf("orchestrator: dropped %d messages held for thread %s: %v", dropped, id, why)
	return dropped
}

// dropResultsOf drops each result of the child, deleted, that is kept for its parent's next turn, and tells its
// sender so. It needs mu.
func (s *Threads) dropResultsOf(child string) {
	for id, all := range s.wakes {
		var kept []heldPrompt
		for _, h := range all {
			if h.nextTurn && h.From == child {
				h.gone(ErrToldDeleted)
				continue
			}
			kept = append(kept, h)
		}
		switch {
		case len(kept) == len(all):
		case len(kept) == 0:
			delete(s.wakes, id)
		default:
			s.wakes[id] = kept
		}
	}
}

// hold puts what a host takes only later back before what is held for the thread. It takes mu.
func (s *Threads) hold(id string, hs ...heldPrompt) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.wakes[id] = append(slices.Clone(hs), s.wakes[id]...)
}

// deliver gives m to the live thread's host and returns the id it logged it under. With Steer, the turn that runs
// takes it in now; a message that started a turn of its own was not queued, and needs no steer. It is
// host.ErrApprovalWaits when an approval waits that the recorded state did not show yet, host.ErrRestarting while the
// host is held for a restart, and host.ErrRewinding while the conversation goes back to before a message.
func (s *Threads) deliver(name thread.Name, m Told) (string, error) {
	socket, err := s.readyHost(name)
	var msg string
	if err == nil {
		msg, err = host.SendMessage(s.context(), socket, host.Message{Text: m.Text, From: m.From, Body: m.Body, Result: m.Result})
	}
	if takesLater(err) {
		return "", err
	}
	if err != nil {
		log.Printf("orchestrator: thread %s did not take a message from %s: %v", name, cmp.Or(m.From, "orchestrator"), err)
		if refused := (*host.Refused)(nil); errors.As(err, &refused) {
			return "", errors.New(refused.Reason)
		}
		return "", fmt.Errorf("Thread %s did not take the message", name)
	}
	if m.Steer {
		if err := host.SendNowFrom(s.context(), socket, msg, m.From); err != nil && !errors.As(err, new(*host.Refused)) {
			log.Printf("orchestrator: steering thread %s: %v", name, err)
		}
	}
	return msg, nil
}

// Settle stops the thread's tmux session, whose host stops Claude, and then the servers it started; its row stays,
// settled. Its side chats are deleted.
func (s *Threads) Settle(id string) error { return s.settleWithSideChats(id, "") }

// SettleAsOwner is Settle at the owner's word, which the exit in the thread's log records: a parent hears that the
// owner put its child to sleep. The thread is done for now, so it is unpinned.
func (s *Threads) SettleAsOwner(id string) error {
	if err := s.startingError(id); err != nil {
		return err
	}
	if err := s.settleWithSideChats(id, chat.ByOwner); err != nil {
		return err
	}
	s.unpin(id)
	return nil
}

// Pin pins the thread at order among its project's pinned threads, or unpins it when order is "". The front end makes
// order, a key that sorts the thread among the others' keys. A thread that sleeps wakes, since a pinned thread is
// one the owner works with; when it cannot wake, it keeps the pin it had.
func (s *Threads) Pin(id, order string) error {
	if order != "" && !validPinOrder(order) {
		return fmt.Errorf("%q is not a pin order", order)
	}
	row, err := s.row(id)
	if err != nil {
		return err
	}
	if row.Side {
		return errors.New("A side chat cannot be pinned")
	}
	if err := s.pins.Set(row.Project, id, order); err != nil {
		return err
	}
	if order != "" && row.State == thread.Settled {
		if _, err := s.Wake(id); err != nil {
			if err := s.pins.Set(row.Project, id, row.Pin); err != nil {
				log.Printf("orchestrator: taking back the pin of thread %s: %v", id, err)
			}
			s.changed()
			return err
		}
	}
	s.changed()
	return nil
}

// unpin unpins the thread, as a sleep that ends its work does.
func (s *Threads) unpin(id string) {
	name, err := thread.ParseName(id)
	if err != nil {
		return
	}
	if err := s.pins.Set(name.Project, id, ""); err != nil {
		log.Printf("orchestrator: unpinning thread %s: %v", id, err)
	}
	s.changed()
}

// settleWithSideChats is settleBy, then a delete of the thread's side chats, which serve the thread only while it runs.
func (s *Threads) settleWithSideChats(id, by string) error {
	if err := s.settleBy(id, by); err != nil {
		return err
	}
	s.deleteSideChats(id)
	return nil
}

// settleBy settles the thread, with by as its exit's text: chat.ByOwner or none.
func (s *Threads) settleBy(id, by string) error {
	if err := s.settle(id, chat.StopSettle, by); err != nil {
		return err
	}
	s.stopServers(false, id)
	return nil
}

// SettleIdle settles the live thread if its host is idle: no turn open or message queued, no approval waiting and no
// subagent at work. It says whether the thread sleeps now: a thread another settle, as the owner's Sleep, put to sleep
// first gives true and no error, since it is asleep either way. A message a thread tells it meanwhile is held, and
// wakes it once it sleeps; the host takes no other message from its check until it stops, so none is cut off. Its
// browser window stays open, so a page it shows the owner outlives its sleep. It takes mu.
func (s *Threads) SettleIdle(id string) (bool, error) {
	name, err := thread.ParseName(id)
	if err != nil {
		return false, fmt.Errorf("putting thread %s to sleep: %w", id, err)
	}
	s.mu.Lock()
	if s.idling[id] || s.restarting[id] || s.toldHeld(id) {
		s.mu.Unlock()
		return false, nil
	}
	s.idling[id] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.idling, id)
		s.sync()
		s.mu.Unlock()
	}()
	done, err := s.startSettle(id)
	if errors.As(err, new(errAsleep)) {
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("putting thread %s to sleep: %w", id, err)
	}
	defer done()
	idle, err := s.holdIdle(name)
	if err != nil {
		return false, fmt.Errorf("holding the host of thread %s: %w", id, err)
	}
	if !idle {
		return false, nil
	}
	s.mu.Lock()
	s.keepWindow[id] = true
	s.mu.Unlock()
	if err := s.stop(name, chat.StopSettle, ""); err != nil {
		s.mu.Lock()
		delete(s.keepWindow, id)
		s.mu.Unlock()
		s.release(name)
		return false, fmt.Errorf("putting thread %s to sleep: %w", id, err)
	}
	s.stopServers(false, id)
	s.deleteSideChats(id)
	return true, nil
}

// settle stops the thread for reason, with text as its exit's: chat.StopSettle with chat.ByOwner or none, or
// chat.StopRestart with the access it starts again with, or none for another model. Its host is told first, so it logs Claude's exit as that stop
// and not as a crash; a kill that fails takes that back.
func (s *Threads) settle(id, reason, text string) error {
	name, err := thread.ParseName(id)
	if err != nil {
		return err
	}
	if name.IsShell() {
		return errNotThread
	}
	done, err := s.startSettle(id)
	if err != nil {
		return err
	}
	defer done()
	return s.stop(name, reason, text)
}

// errAsleep refuses a settle of a thread that sleeps already.
type errAsleep struct{ id string }

func (e errAsleep) Error() string { return fmt.Sprintf("Thread %s is asleep", e.id) }

// startSettle marks a settle of the thread as running, once any other settle of it has ended, and gives the func that
// ends the mark. Two at once, as the owner's Sleep and the one after a child's result, would both kill the thread, and
// the one that lost would fail and take back the planned stop of the one that won. It refuses a thread that is deleted
// or asleep. It takes mu.
func (s *Threads) startSettle(id string) (func(), error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for running := s.settling[id]; running != nil; running = s.settling[id] {
		s.mu.Unlock()
		<-running
		s.mu.Lock()
	}
	_, ended := s.ended[id]
	switch {
	case s.deleted[id]:
		return nil, fmt.Errorf("Thread %s was deleted", id)
	case ended:
		return nil, errAsleep{id}
	}
	running := make(chan struct{})
	s.settling[id] = running
	return func() {
		s.mu.Lock()
		delete(s.settling, id)
		s.mu.Unlock()
		close(running)
	}, nil
}

// stop stops the thread a settle marked as running, as settle says. It takes mu.
func (s *Threads) stop(name thread.Name, reason, text string) error {
	id := name.String()
	// Dropped before the kill, so a Refresh that sees the thread gone first does not wake it for them. The messages
	// threads told it are kept, and wake it once it has settled. A restart drops none: the thread takes them after it.
	s.mu.Lock()
	if reason != chat.StopRestart {
		s.dropCommands(id)
	}
	s.mu.Unlock()
	planned := s.planStop(name, reason, text)
	ctx, cancel := context.WithTimeout(s.context(), tmuxTimeout)
	defer cancel()
	if err := s.tmux.Kill(ctx, name); err != nil {
		if planned {
			s.release(name)
		}
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// The thread is gone: sync turns it into a settled row.
	s.info = slices.DeleteFunc(s.info, func(i term.Info) bool { return i.Name == name })
	s.forgetToken(name)
	s.sync()
	return nil
}

// planStop tells the thread's host that the app stops it for reason, with text, and says whether the host heard. A
// host that did not logs the exit as it comes.
func (s *Threads) planStop(name thread.Name, reason, text string) bool {
	socket, err := s.readyHost(name)
	if err == nil {
		err = host.PlanStop(s.context(), socket, reason, text)
	}
	if err != nil {
		log.Printf("orchestrator: thread %s stops without telling its host: %v", name, err)
		return false
	}
	return true
}

// release takes back the hold and the planned stop of the thread's host, for a restart or a settle that did not happen.
func (s *Threads) release(name thread.Name) {
	if err := host.Release(s.context(), s.hostSocket(name)); err != nil {
		log.Printf("orchestrator: releasing the host of thread %s: %v", name, err)
	}
}

var (
	errAccessDuringTurn     = errors.New("Change access when the turn ends")
	errAccessWhileSubagents = errors.New("Change access when the subagents end")
)

// accessChange is what is left to do once the thread's new access is checked.
type accessChange int

const (
	accessDone    accessChange = iota // the access is recorded, or was the thread's already
	accessLive                        // Claude changes its permission mode as it runs
	accessRestart                     // the thread settled with the new access and wakes with it
)

// SetAccess gives the thread id the access between turns. A settled thread starts with it at its next wake. A live one
// changes as it runs between Read and Supervised; a change to or from Full starts it again under the same id, resuming
// its conversation, since Claude takes bypassPermissions only at its start.
func (s *Threads) SetAccess(id string, access thread.Access) error {
	name, err := thread.ParseName(id)
	if err != nil {
		return err
	}
	if err := s.startingError(id); err != nil {
		return err
	}
	if name.IsShell() {
		return errNotThread
	}
	s.mu.Lock()
	in, _ := s.infoOf(id)
	changing := s.changing[id] != nil
	s.mu.Unlock()
	if changing {
		return errModelChanging
	}
	if in.Grant != "" {
		return errOrchestratorAccess
	}
	if access != in.Access {
		if err := s.SessionOpens(id); err != nil {
			return err
		}
	}
	change, err := s.changeAccess(name, access)
	if err != nil || change != accessRestart {
		return err
	}
	defer s.restarted(id)
	_, err = s.wakeOrJoin(id, "")
	return err
}

// SessionOpens waits until a live thread's agent has its session when it opens that before it takes anything, since its
// host answers no change of access and no rewind until then.
func (s *Threads) SessionOpens(id string) error {
	s.mu.Lock()
	in, live := s.liveInfo(id)
	s.mu.Unlock()
	if !live {
		return nil
	}
	p, err := s.agents.Named(in.Provider)
	if err != nil || !p.Capabilities().SessionFirst {
		return err
	}
	if _, err := s.readyHost(in.Name); err != nil {
		return nil // what the caller asks of the host says why
	}
	last := s.lastRunEvent(in.Name, 0)
	if last.Kind != chat.KindStart {
		return nil
	}
	return s.awaitSession(s.context(), p.Label(), in.Name, last.Seq)
}

// changeAccess checks the thread's new access and records it, and has a live agent take it when that needs no restart. A
// delegation checks the parent's access under childMu and starts the child under it, so it holds childMu.
func (s *Threads) changeAccess(name thread.Name, access thread.Access) (accessChange, error) {
	s.childMu.Lock()
	defer s.childMu.Unlock()
	change, err := s.checkAccess(name, access)
	if err == nil && change == accessLive {
		err = s.changeMode(name, access)
	}
	return change, err
}

// checkAccess records the access of a settled thread, and of a live one that must start again for it, which it then
// settles. Its host says whether a turn is open: the recorded state lags a message just written to Claude, and a reply that
// ends in a question waits on the owner with no turn open. A live change is checked by the host as it makes it. It holds
// createMu, so neither a refresh nor a wake comes between the check and the settle. A record or a settle that fails
// after the hold releases the host, and a failed settle puts the access back.
func (s *Threads) checkAccess(name thread.Name, access thread.Access) (accessChange, error) {
	id := name.String()
	s.createMu.Lock()
	defer s.createMu.Unlock()
	s.mu.Lock()
	in, live := term.Info{}, false
	if i := slices.IndexFunc(s.info, func(i term.Info) bool { return i.Name == name }); i >= 0 {
		in, live = s.info[i], true
	}
	_, settled := s.ended[id]
	deleted, changing := s.deleted[id], s.changing[id] != nil
	// The events of a subagent's tool calls say the thread works, so they cannot tell its own turn from its subagents'.
	subagents := s.background[id].Subagents > 0
	s.mu.Unlock()
	switch {
	case deleted:
		return accessDone, fmt.Errorf("Thread %s was deleted", id)
	case changing:
		return accessDone, errModelChanging
	case settled:
		return accessDone, s.settledAccess(id, access)
	case !live:
		return accessDone, fmt.Errorf("No thread %s", id)
	case in.Access == access:
		return accessDone, nil
	case in.Access != thread.Full && access != thread.Full, !s.agentOf(in.Provider).Capabilities.FullNeedsRestart:
		return accessLive, nil
	}
	// A host that answers idle is held: it takes no message from here until Settle stops it.
	idle, err := s.holdIdle(name)
	switch {
	case err != nil:
		return accessDone, accessFailed(name, access, err)
	case !idle && subagents:
		return accessDone, errAccessWhileSubagents
	case !idle:
		return accessDone, errAccessDuringTurn
	}
	if err := s.liveAccess(name, access); err != nil {
		s.release(name)
		return accessDone, fmt.Errorf("saving the thread's access: %w", err)
	}
	s.mu.Lock()
	s.restarting[id] = true
	s.mu.Unlock()
	if err := s.settle(id, chat.StopRestart, string(access)); err != nil {
		s.restarted(id)
		s.release(name)
		if undo := s.liveAccess(name, in.Access); undo != nil {
			log.Printf("orchestrator: putting back the access of thread %s: %v", id, undo)
		}
		return accessDone, err
	}
	return accessRestart, nil
}

// restarted ends the mark a restart for a change of access set, which kept the thread's servers, and sends what the thread was told meanwhile.
func (s *Threads) restarted(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.restarting, id)
	s.deliverWakes()
}

// readyHost is the socket of the live thread's host once it listens, waiting for one that is still starting.
func (s *Threads) readyHost(name thread.Name) (string, error) {
	socket := s.hostSocket(name)
	ready, cancel := context.WithTimeout(s.context(), hostStarting)
	defer cancel()
	return socket, host.Ready(ready, socket)
}

// accessFailed is the host's own reason for not changing the thread's access, or a plain sentence when the host could
// not be reached, whose cause goes to the log.
func accessFailed(name thread.Name, access thread.Access, err error) error {
	log.Printf("orchestrator: thread %s did not change its access to %s: %v", name, access, err)
	if refused := (*host.Refused)(nil); errors.As(err, &refused) {
		return errors.New(refused.Reason)
	}
	return fmt.Errorf("Thread %s did not change its access", name)
}

// settledAccess records the settled thread's access in its state file, where its next wake reads it. It takes mu.
func (s *Threads) settledAccess(id string, access thread.Access) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.ended[id]
	if !ok {
		return fmt.Errorf("Thread %s did not go to sleep", id)
	}
	if e.info.Access == access {
		return nil
	}
	before := e.info.Access
	e.info.Access = access
	if err := bus.WriteState(s.stateDir, e.record()); err != nil {
		e.info.Access = before
		return fmt.Errorf("saving the thread's access: %w", err)
	}
	s.sync()
	return nil
}

// changeMode changes the live thread's access as Claude runs, through its host, which refuses it while busy. The access
// is recorded before the host is asked, so the mode Claude then reports meets the new access and not the old one, which
// it would give more than; a refusal puts the old access back.
func (s *Threads) changeMode(name thread.Name, access thread.Access) error {
	s.mu.Lock()
	var before thread.Access
	if i := slices.IndexFunc(s.info, func(i term.Info) bool { return i.Name == name }); i >= 0 {
		before = s.info[i].Access
	}
	s.mu.Unlock()
	if err := s.liveAccess(name, access); err != nil {
		return fmt.Errorf("saving the thread's access: %w", err)
	}
	socket, err := s.readyHost(name)
	if err == nil {
		err = host.SetMode(s.context(), socket, chat.ModeOf(access))
	}
	if err != nil {
		if undo := s.liveAccess(name, before); undo != nil {
			log.Printf("orchestrator: putting back the access of thread %s: %v", name, undo)
		}
		return accessFailed(name, access, err)
	}
	return nil
}

// refusedFlag is a flag of the agent named provider, which the agent did not know.
type refusedFlag struct{ provider, flag string }

// FlagRefused leaves flag out of every run of the agent provider this run of the app starts from now on: a thread's
// agent did not know it.
func (s *Threads) FlagRefused(provider, flag string) {
	p, err := s.agents.Named(provider)
	if err != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := refusedFlag{p.Name(), flag}
	if s.refused[r] {
		return
	}
	s.refused[r] = true
	log.Printf("orchestrator: %s does not know %s, so threads start without it", r.provider, flag)
}

// withoutRefused is argv of the agent provider without the flags it did not know.
func (s *Threads) withoutRefused(provider string, argv []string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for r := range s.refused {
		if r.provider == provider {
			argv = agent.WithoutFlag(argv, r.flag)
		}
	}
	return argv
}

// AccessChanged follows a permission mode the live thread's Claude reports. The access a thread has changes only when
// the owner sets it, which SetAccess records. The one mode Claude's report adds is a Read thread's Supervised right
// after the owner approved its plan (planApproved), as Claude leaves plan mode to carry the plan out; any other mode,
// plan mode in a Full thread among them, leaves the access as it is.
func (s *Threads) AccessChanged(id, mode string, planApproved bool) {
	access, ok := chat.AccessOfMode(mode)
	name, err := thread.ParseName(id)
	if !ok || err != nil {
		log.Printf("orchestrator: thread %s reports a permission mode orchestrator does not know: %q", id, mode)
		return
	}
	// A delegation checks the parent's access under childMu and starts the child under it.
	s.childMu.Lock()
	defer s.childMu.Unlock()
	s.mu.Lock()
	i := slices.IndexFunc(s.info, func(i term.Info) bool { return i.Name == name })
	var have thread.Access
	if i >= 0 {
		have = s.info[i].Access
	}
	s.mu.Unlock()
	if i < 0 {
		return
	}
	if !planApproved || have != thread.Read || access != thread.Supervised {
		return
	}
	if err := s.liveAccess(name, access); err != nil {
		log.Printf("orchestrator: recording the access of thread %s: %v", id, err)
	}
}

// liveAccess keeps the live thread's access where its start choice is kept, its tmux session and its state file.
func (s *Threads) liveAccess(name thread.Name, access thread.Access) error {
	s.mu.Lock()
	i := slices.IndexFunc(s.info, func(i term.Info) bool { return i.Name == name })
	same := i >= 0 && s.info[i].Access == access
	s.mu.Unlock()
	if i < 0 || same {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.context(), tmuxTimeout)
	defer cancel()
	if err := s.tmux.SetAccess(ctx, name, access); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.info {
		if s.info[i].Name == name {
			s.info[i].Access = access
			s.saveIdentity(s.info[i])
			s.sync()
		}
	}
	return nil
}

func (s *Threads) Rename(id, title string) error {
	name, err := thread.ParseName(id)
	if err != nil {
		return err
	}
	if name.IsShell() {
		return errNotThread
	}
	title = cmp.Or(strings.TrimSpace(title), defaultTitle)
	if s.renameStarting(name, title) {
		return nil
	}
	ctx, cancel := context.WithTimeout(s.context(), tmuxTimeout)
	defer cancel()
	if err := s.tmux.Rename(ctx, name, title); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.info {
		if s.info[i].Name == name {
			s.info[i].Title = title
			s.saveIdentity(s.info[i])
		}
	}
	s.sync()
	return nil
}

func (s *Threads) context() context.Context {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ctx
}

// changed re-checks what the front end shows after something outside the thread list moved.
func (s *Threads) changed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sync()
}

// workTargets are the threads that have a branch to follow, live or ended, in any project we know.
func (s *Threads) workTargets() []target {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []target
	projs := s.projects()
	for _, in := range s.info {
		if t, ok := s.targetOf(in, projs); ok {
			out = append(out, t)
		}
	}
	for _, e := range s.ended {
		if t, ok := s.targetOf(e.info, projs); ok {
			t.ended = true
			out = append(out, t)
		}
	}
	return out
}

func (s *Threads) target(id string) (target, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, in := range s.info {
		if in.Name.String() == id {
			return s.targetOrErr(in, false)
		}
	}
	if e, ok := s.ended[id]; ok {
		return s.targetOrErr(e.info, true)
	}
	return target{}, fmt.Errorf("no thread %s", id)
}

// targetOrErr needs mu. A fork that a Delete gave a worktree to has a target too, so a Delete of the fork can take it;
// workTargets leaves it out, so it hears no pull request.
func (s *Threads) targetOrErr(in term.Info, ended bool) (target, error) {
	t, ok := s.targetOf(in, s.projects())
	if !ok {
		t, ok = s.handedTarget(in)
	}
	if !ok {
		return target{}, fmt.Errorf("thread %s has no issue or branch to clean up after", in.Name)
	}
	t.ended = ended
	return t, nil
}

// handedTarget is the target of a fork that holds a worktree orchestrator made, which a Delete gave it: the worktree and
// the branch of its record. It needs mu.
func (s *Threads) handedTarget(in term.Info) (target, bool) {
	proj, ok := projectIn(s.projects(), in)
	if !ok || in.Fork == "" {
		return target{}, false
	}
	id := in.Name.String()
	w, ok := s.made.Of(proj.Key(), id)
	if !ok || w.Removed != 0 || w.Branch == "" {
		return target{}, false
	}
	_, woke := s.startsOf(id, in)
	return target{id: id, title: cmp.Or(in.Title, defaultTitle), branch: w.Branch, dir: w.Path, proj: proj, model: modelOf(in), woke: woke, made: true}, true
}

// targetOf finds the thread's project in projs. Only a thread with a branch has a target: a fork and a thread started
// before orchestrator recorded branches have none. It needs mu.
func (s *Threads) targetOf(in term.Info, projs []project.Project) (target, bool) {
	proj, ok := projectIn(projs, in)
	if !ok || in.Fork != "" || in.Branch == "" {
		return target{}, false
	}
	issue, _ := strconv.Atoi(in.Issue)
	id := in.Name.String()
	_, woke := s.startsOf(id, in)
	t := target{id: id, title: cmp.Or(in.Title, defaultTitle), issue: issue, branch: in.Branch, dir: cmp.Or(in.Path, proj.Dir), proj: proj, model: modelOf(in), woke: woke}
	if w, ok := s.made.Of(proj.Key(), id); ok && w.Removed == 0 && w.Branch == in.Branch {
		t.dir, t.made = w.Path, true
	}
	return t, true
}

// conversationOf is the agent's conversation id of a thread, running or ended, "" while the file the agent writes it to
// is not there: Claude names the conversation at start but writes it only at the first prompt, and --resume finds none
// before that. An agent that names no file has the conversation once it names it. A settled thread's record keeps the
// one found. It takes mu.
func (s *Threads) conversationOf(id string) string {
	s.mu.Lock()
	rec := s.recordOf(id)
	e, ended := s.ended[id]
	s.mu.Unlock()
	rec = s.withLoggedConversation(id, rec)
	if ended {
		s.mu.Lock()
		e.rec.Conversation, e.rec.Transcript = rec.Conversation, rec.Transcript
		s.mu.Unlock()
	}
	if rec.Transcript != "" {
		if _, err := os.Stat(rec.Transcript); err != nil {
			return ""
		}
	}
	return rec.Conversation
}

// withLoggedConversation is rec with the conversation that the chat log's events after the ones it holds name last. The
// host logs them also while the app is closed, and no one follows a thread that ended before the app started again. The
// agent is the one the run's start names, since the record names none until the app has read the thread's stream.
func (s *Threads) withLoggedConversation(id string, rec thread.Record) thread.Record {
	name, err := thread.ParseName(id)
	if err != nil {
		return rec
	}
	events, err := chat.ReadLog(s.chatLogPath(name), 0, chat.KindStart, chat.KindInit, chat.KindRewind)
	if err != nil {
		log.Printf("orchestrator: reading the chat log of %s: %v", id, err)
	}
	// What a fork's log holds before its first run is its source's.
	own := rec.Observed > 0
	provider := ""
	for _, e := range events {
		switch {
		case e.Kind == chat.KindStart:
			provider, own = e.Provider, own || !e.Copied
		case !own || e.Seq <= rec.Observed:
		case e.Kind == chat.KindRewind:
			rec.Conversation = cmp.Or(e.Conversation, rec.Conversation)
		case e.ID != rec.Conversation:
			rec.Conversation, rec.Transcript = e.ID, s.TranscriptPath(provider, e.Origin, e.ID)
		}
	}
	return rec
}

// projectOf needs mu.
func (s *Threads) projectOf(in term.Info) (project.Project, bool) {
	return projectIn(s.projects(), in)
}

func projectIn(projs []project.Project, in term.Info) (project.Project, bool) {
	for _, p := range projs {
		if p.Key() == in.Name.Project {
			return p, true
		}
	}
	return project.Project{}, false
}

// TypeInto leaves text as a draft in the thread's chat.
func (s *Threads) TypeInto(id, text string) error {
	name, err := thread.ParseName(id)
	if err != nil {
		return err
	}
	if err := s.refuseSettled(id); err != nil {
		return err
	}
	socket := s.hostSocket(name)
	ready, cancel := context.WithTimeout(s.context(), hostStarting)
	defer cancel()
	err = host.Ready(ready, socket)
	if err == nil {
		err = host.Draft(s.context(), socket, text)
	}
	if err != nil {
		log.Printf("orchestrator: thread %s did not take a message: %v", id, err)
		return fmt.Errorf("thread %s did not take the text", id)
	}
	return nil
}

// refuseSettled is an error for a thread that has settled or been deleted. It takes mu.
func (s *Threads) refuseSettled(id string) error {
	s.mu.Lock()
	_, ended := s.ended[id]
	deleted := s.deleted[id]
	s.mu.Unlock()
	switch {
	case deleted:
		return fmt.Errorf("Thread %s was deleted", id)
	case ended:
		return fmt.Errorf("Thread %s is asleep", id)
	}
	return nil
}

// Observe takes in the changes of the thread's state that its host's stream shows, in the names of Claude's hooks, and
// saves the record after each. The record holds the latest seq of the chat log it folds in, so an event taken in before
// a restart is not taken in twice. The row and what follows from it change once, for the last of them: the events a
// follower catches up on may end with the thread asleep, or answered. A thread that is asleep or deleted takes none. It
// takes mu.
func (s *Threads) Observe(id string, evs ...thread.Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed, turnEnded, toolDone := false, false, false
	for _, ev := range evs {
		if s.observe(id, ev) {
			changed = true
			turnEnded = turnEnded || endsTurn(ev.Name)
			toolDone = toolDone || ev.Name == "PostToolUse"
		}
	}
	if changed {
		// A catch-up on many events does what they call for once: the PR lookup if one ended a turn, the branch read if
		// one was a tool's result, and one read of the usage, which records the turns' if one ended a turn.
		s.follow(s.records[id], turnEnded, toolDone)
		s.sync()
	}
}

// observe takes in one change of the thread's state, apart from what follows from the record. It says whether the
// thread's record changed. It needs mu.
func (s *Threads) observe(id string, ev thread.Event) bool {
	if _, ended := s.ended[id]; ended || s.deleted[id] {
		return false
	}
	held := s.records[id]
	if ev.Seq > 0 && ev.Seq <= held.Observed {
		return false
	}
	prev, _ := bus.ReadState(s.stateDir, id)
	if prev.Thread == "" {
		prev = held
	}
	if ev.Seq > 0 && ev.Seq <= prev.Observed {
		return false
	}
	latest := prev.At
	if held.At.After(latest) {
		latest = held.At
	}
	at := ev.At
	if at.IsZero() {
		at = time.Now()
	}
	// An event older than the record is an earlier one's, which another change of the state has passed. The log's times
	// have only milliseconds.
	if at.UnixMilli() < latest.UnixMilli() {
		return false
	}
	if ev.Name == "SessionEnd" {
		// A thread is asleep once tmux has lost its session, which a wake and a delete go by, so its row stays as it
		// was until then. Only the seq is kept.
		prev.Observed = max(prev.Observed, ev.Seq)
		if prev.Thread != "" {
			if err := bus.WriteState(s.stateDir, prev); err != nil {
				log.Printf("orchestrator: saving the state of thread %s: %v", id, err)
			}
		}
		if held.Thread != "" {
			held.Observed = prev.Observed
			s.records[id] = held
		}
		return false
	}
	rec := thread.Apply(id, prev, ev, at)
	if err := bus.WriteState(s.stateDir, rec); err != nil {
		log.Printf("orchestrator: saving the state of thread %s: %v", id, err)
		return false
	}
	if ev.Name == "UserPromptSubmit" {
		s.record(id, activity.Event{At: rec.At.UnixMilli(), Kind: activity.Prompt})
	}
	s.records[id] = rec
	return true
}

// TranscriptPath is the file the agent provider writes the conversation to, for one started in the folder origin; "" for
// an agent this build does not know.
func (s *Threads) TranscriptPath(provider, origin, conversation string) string {
	p, err := s.agents.Named(provider)
	if err != nil {
		return ""
	}
	return p.Transcript(origin, conversation)
}

// Background is what a thread's Claude does beside its turns: subagents in the background, which go on after the turn
// that started them, and the turn Claude then starts itself to tell of one's end. Asks is an approval that waits on the
// owner as the chat log shows it: a subagent's waits past the end of the turn that started it, when the recorded state
// says the thread is idle.
type Background struct {
	Subagents int  // the tasks other than shells it runs in the background
	Reporting bool // a task of its own ended, and Claude tells of it in a turn of its own that has not ended yet
	Asks      bool
	At        time.Time
}

func (b Background) working() bool { return b.Subagents > 0 || b.Reporting }

// BackgroundChanged records what the thread's Claude does beside its turns, as the chat service reads it from the
// host. The stream says only that a turn ended, so the thread shows idle at the turn that started a subagent. It takes
// mu.
func (s *Threads) BackgroundChanged(id string, b Background) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.ContainsFunc(s.info, func(in term.Info) bool { return in.Name.String() == id }) {
		return
	}
	if b.At.IsZero() {
		b.At = time.Now()
	}
	s.background[id] = b
	s.sync()
}

// stateOf is the live thread's state: its events', but waiting while an approval waits, and working while it is idle and
// its Claude works beside its turns. No event tells of a subagent's approval, and the ones of its tool calls say the
// thread works. It needs mu.
func (s *Threads) stateOf(id string) thread.State {
	if s.background[id].Asks {
		return thread.Waiting
	}
	state := thread.Idle
	if rec, ok := s.records[id]; ok {
		state = rec.State
	}
	if state == thread.Idle && s.background[id].working() {
		return thread.Working
	}
	return state
}

// shownState is the state the list shows for the thread: one that starts is working, and one whose start failed waits
// for the owner. It needs mu.
func (s *Threads) shownState(id string) thread.State {
	switch st := s.starting[id]; {
	case st == nil:
		return s.stateOf(id)
	case st.status != Starting:
		return thread.Waiting
	}
	return thread.Working
}

// workingSince is when the stretch of work the thread shows as working began. A start in progress began at its
// creation. Otherwise it is the latest state change to working; while only its Claude's background work keeps it
// working, it is the start of the turn that ended just before, since that work began in it. It needs mu.
func (s *Threads) workingSince(id string) int64 {
	if st := s.starting[id]; st != nil {
		return st.created.UnixMilli()
	}
	rec, ok := s.records[id]
	if !ok {
		return 0
	}
	since := rec.At.UnixMilli()
	if n := len(rec.Changes); n > 0 {
		since = rec.Changes[n-1].At
		if rec.State != thread.Working && n > 1 && rec.Changes[n-2].State == thread.Working {
			since = rec.Changes[n-2].At
		}
	}
	return since
}

// Chat is a thread whose agent runs, or ran, under a host: the chat log the host keeps, the socket it listens on, the
// folder that holds the images sent in it and the folder it works in.
type Chat struct {
	ID, Project, Log, Socket, Media, Dir string
	Tmp                                  string // the thread's own temp folder
	N                                    int    // the number the thread shows
	Agent                                Agent  // the agent it runs, or ran last
	Live                                 bool   // the thread runs; an ended one has only its log
	Deleting                             bool   // a delete of the thread runs
	Starting                             bool   // the thread's host has not started: it has no chat yet
}

// ChatOf is the chat of the thread id, live or ended. A deleted thread gives none. It takes mu.
func (s *Threads) ChatOf(id string) (Chat, error) {
	name, err := thread.ParseName(id)
	if err != nil {
		return Chat{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	in, live := term.Info{}, false
	if s.deleted[id] {
		return Chat{}, fmt.Errorf("Thread %s was deleted", id)
	}
	if e, ok := s.ended[id]; ok {
		in = e.info
	} else if i := slices.IndexFunc(s.info, func(i term.Info) bool { return i.Name == name }); i >= 0 {
		in, live = s.info[i], true
	} else {
		return Chat{}, fmt.Errorf("No thread %s", id)
	}
	return s.chatOf(in, live), nil
}

// Chats are the chats of the live threads. It takes mu.
func (s *Threads) Chats() []Chat {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Chat
	for _, in := range s.info {
		if ch := s.chatOf(in, true); !ch.Starting {
			out = append(out, ch)
		}
	}
	return out
}

// chatOf is the thread's chat; it works in its worktree once the lifecycle knows it, else where it started. It needs mu.
func (s *Threads) chatOf(in term.Info, live bool) Chat {
	name := in.Name
	dir := cmp.Or(s.life.fields(name.String()).worktree, in.Path)
	starting := s.starting[name.String()]
	unhosted := starting != nil && !starting.launched
	return Chat{ID: name.String(), Project: name.Project, Log: s.chatLogPath(name), Socket: s.hostSocket(name), Media: s.chatMediaDir(name), Tmp: s.tmpDir(name), Dir: dir, N: s.nums[name.String()], Agent: s.agentOf(in.Provider), Live: live && !unhosted, Deleting: s.deleting[name.String()], Starting: unhosted}
}

// AfterList sets what Refresh runs once it has listed tmux and before it applies the list; a test settles a thread there.
func (s *Threads) AfterList(f func()) { s.afterList = f }

// SetCleanupSweep sets how often a clean-up the checks kept is tried again, an hour by default; 0 or less turns the
// sweep off. It comes before Run.
func (s *Threads) SetCleanupSweep(every time.Duration) { s.life.sweepEvery = every }

// SetCleanupCommand sets the shell command a clean-up removes a worktree with, so a test can watch or break it;
// {worktree} and {force} are filled in. It comes before Run.
func (s *Threads) SetCleanupCommand(command string) { s.life.removeCommand = command }

// SetPollEvery sets how often tmux is listed, 2 seconds by default. It comes before Run.
func (s *Threads) SetPollEvery(every time.Duration) { s.pollEvery = every }

// SetStopSettle sets how long after a turn's end its usage is counted, a second by default: Claude Code may write the
// turn's last reply just after the turn's end. It comes before Run.
func (s *Threads) SetStopSettle(wait time.Duration) { s.stopSettle = wait }

// Run follows tmux and the pull requests until ctx ends.
func (s *Threads) Run(ctx context.Context) error {
	if err := s.Start(ctx); err != nil {
		return err
	}
	go s.life.Run(ctx)
	return nil
}

// Track makes branch the one the thread works on, and looks up its pull request.
func (s *Threads) Track(id, branch string) error {
	proj, err := s.setBranch(id, branch)
	if err != nil {
		return err
	}
	s.life.track(s.context(), id, proj, branch)
	return nil
}

// setBranch records branch as the live thread's, where its start choice is kept, unless another thread has it. When the
// thread's own worktree has the branch checked out, the record of the worktree follows it.
func (s *Threads) setBranch(id, branch string) (project.Project, error) {
	// createMu keeps a start from taking the branch between the check and the record.
	s.createMu.Lock()
	defer s.createMu.Unlock()
	s.mu.Lock()
	var in term.Info
	var proj project.Project
	found := false
	if i := slices.IndexFunc(s.info, func(in term.Info) bool { return in.Name.String() == id }); i >= 0 {
		in = s.info[i]
		proj, found = s.projectOf(in)
	}
	s.mu.Unlock()
	if !found {
		return proj, fmt.Errorf("thread %q is not running", id)
	}
	if err := worksOnABranch(in); err != nil {
		return proj, err
	}
	ctx := s.context()
	if err := s.mayName(ctx, proj, branch); err != nil {
		return proj, err
	}
	if n, ok := s.threadOn(proj.Key(), branch, id); ok {
		return proj, fmt.Errorf("Thread %d works on %s", n, branch)
	}
	trees, err := s.life.worktrees(ctx, proj.Dir)
	if err != nil {
		if _, gitErr := s.life.git(ctx, proj.Dir, "rev-parse", "--git-dir"); gitErr == nil { // a project that is no git repo has no worktree to share
			return proj, fmt.Errorf("listing the worktrees: %w", err)
		}
	}
	if dir, ok := trees.byBranch[branch]; ok {
		if n, ok := s.threadIn(proj.Key(), dir, id); ok {
			return proj, fmt.Errorf("Thread %d works on %s", n, branch)
		}
	}
	return proj, s.recordBranch(in, proj, branch, false)
}

// worksOnABranch refuses a thread that has no branch of its own.
func worksOnABranch(in term.Info) error {
	switch {
	case in.Fork != "":
		return fmt.Errorf("thread %s is a fork, which works on no branch of its own", in.Name)
	case inOthersFolder(in):
		return fmt.Errorf("thread %s is a child with no worktree, which works on no branch of its own", in.Name)
	case in.Access == thread.Read:
		return errors.New("A Read thread works on no branch")
	}
	return nil
}

// mayName refuses a branch name git does not take and the project's default branch.
func (s *Threads) mayName(ctx context.Context, proj project.Project, branch string) error {
	if out, err := s.life.git(ctx, proj.Dir, "check-ref-format", "--branch", branch); err != nil || strings.TrimSpace(string(out)) != branch {
		return fmt.Errorf("%q is not a branch name git takes", branch)
	}
	if branch == s.life.mainBranch(ctx, proj.Dir) {
		return fmt.Errorf("%s is the project's default branch; track the branch your work is on", branch)
	}
	return nil
}

// recordBranch records branch as the thread's, in its tmux tag, its state file and, when the thread's own worktree has
// the branch checked out, the record of the worktree; renamed says branch is the worktree's own branch under a new
// name. The caller holds createMu.
func (s *Threads) recordBranch(in term.Info, proj project.Project, branch string, renamed bool) error {
	ctx := s.context()
	tctx, cancel := context.WithTimeout(ctx, tmuxTimeout)
	defer cancel()
	if err := s.tmux.SetBranch(tctx, in.Name, branch); err != nil {
		return err
	}
	if w, ok := s.made.Of(proj.Key(), in.Name.String()); ok && w.Removed == 0 {
		if out, err := s.life.git(ctx, w.Path, "branch", "--show-current"); err == nil && strings.TrimSpace(string(out)) == branch {
			if err := s.made.SetBranch(proj.Key(), w.Path, branch, renamed); err != nil {
				return err
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.info {
		if s.info[i].Name == in.Name {
			s.info[i].Branch = branch
			s.saveIdentity(s.info[i])
		}
	}
	s.sync()
	return nil
}

// usersOf is the title of a live thread not in except that works in dir or a folder inside it, "" when none: one that
// runs there, as a fork of a thread in its worktree does, or whose last reported folder is there. With asleep, a settled
// thread that would wake there counts too. It takes mu.
func (s *Threads) usersOf(dir string, asleep bool, except ...string) string {
	if users := s.usersIn(dir, asleep, except...); len(users) > 0 {
		return cmp.Or(users[0].Title, defaultTitle)
	}
	return ""
}

// usersIn are the threads that usersOf looks for, the live ones first. It takes mu.
func (s *Threads) usersIn(dir string, asleep bool, except ...string) []term.Info {
	s.mu.Lock()
	defer s.mu.Unlock()
	var users []term.Info
	for _, in := range s.info {
		id := in.Name.String()
		if slices.Contains(except, id) {
			continue
		}
		if cwd := s.cwds[id]; in.Path != "" && folder.Inside(in.Path, dir) || cwd != "" && folder.Inside(cwd, dir) {
			users = append(users, in)
		}
	}
	if !asleep {
		return users
	}
	for id, e := range s.ended {
		if !slices.Contains(except, id) && e.info.Path != "" && folder.Inside(e.info.Path, dir) {
			users = append(users, e.info)
		}
	}
	return users
}

// worksIn says whether the live thread id works in dir, as usersOf finds it.
func (s *Threads) worksIn(id, dir string) bool {
	return dir != "" && slices.ContainsFunc(s.usersIn(dir, false), func(in term.Info) bool { return in.Name.String() == id })
}

// heirOf is the fork outside family that works in the worktree dir, live or asleep, and has no worktree orchestrator made
// for it, so a Delete of family may give it the worktree; "" when there is none. A thread with a worktree of its own
// never gets a second one, and a thread that is not a fork works on a branch of its own. Of several, it is the one that
// started last, then the one made last, whose number is the higher, then the first by id, so a refusal and the Delete
// after it pick the same.
func (s *Threads) heirOf(key, dir string, family []string) string {
	type fork struct {
		id      string
		created time.Time
		n       int
	}
	var forks []fork
	for _, in := range s.usersIn(dir, true, family...) {
		id := in.Name.String()
		if _, made := s.made.Of(key, id); in.Fork != "" && !made {
			s.mu.Lock()
			created, _ := s.startsOf(id, in)
			n := s.nums[id]
			s.mu.Unlock()
			forks = append(forks, fork{id, created, n})
		}
	}
	if len(forks) == 0 {
		return ""
	}
	return slices.MinFunc(forks, func(a, b fork) int {
		return cmp.Or(b.created.Compare(a.created), cmp.Compare(b.n, a.n), strings.Compare(a.id, b.id))
	}).id
}

// FilesRewind says whether a rewind may put back the files of the thread id, and where: only in the worktree orchestrator
// made for the thread, while no other live thread works there and no shell in it runs a command. inProject is set for
// a thread that runs in the project folder, whose files a rewind never touches. reason says why the files cannot be rewound, "" when dir is where they may be.
func (s *Threads) FilesRewind(id string) (dir string, inProject bool, reason string) {
	s.mu.Lock()
	in, found := s.infoOf(id)
	proj, known := s.projectOf(in)
	s.mu.Unlock()
	if !found || !known {
		return "", false, fmt.Sprintf("No thread %s", id)
	}
	if samePath(in.Path, proj.Dir) {
		return "", true, ""
	}
	if a := s.agentOf(in.Provider); !a.Capabilities.RewindFiles {
		return "", false, a.Label + " cannot rewind files"
	}
	ctx := s.context()
	w, made := s.made.Of(proj.Key(), id)
	if !made || w.Removed != 0 || !folder.Inside(in.Path, w.Path) || !s.life.ours(ctx, proj.Key(), w.Path, id) {
		return "", false, "Files are rewound only in a worktree orchestrator made for this thread"
	}
	if user := s.usersOf(w.Path, true, id); user != "" {
		return "", false, fmt.Sprintf("Thread %s also works in this worktree", user)
	}
	if shell := s.busyShellIn(ctx, proj.Key(), w.Path); shell != "" {
		return "", false, shell
	}
	return w.Path, false, ""
}

// worktreeShells are the shells in a folder as tmux lists them now.
type worktreeShells struct {
	idle, busy []thread.Name // those whose folder is in it, by whether a command runs in them
	unknown    bool          // a shell of the project is in a folder tmux cannot read
}

// shellsInTree lists the shells in the folder worktree, and whether a shell of the project key is in an unknown folder.
// It needs shellMu.
func (s *Threads) shellsInTree(ctx context.Context, key, worktree string, exemptSetup bool) (worktreeShells, error) {
	var in worktreeShells
	ctx, cancel := context.WithTimeout(ctx, tmuxTimeout)
	defer cancel()
	_, running, err := s.tmux.ListAll(ctx)
	if err != nil {
		return in, err
	}
	paths, err := s.tmux.ShellPaths(ctx)
	if err != nil {
		return in, err
	}
	for _, sh := range paths {
		switch {
		case sh.Path == "":
			in.unknown = in.unknown || sh.Name.Project == key
		case folder.Inside(sh.Path, worktree):
			busy := slices.ContainsFunc(running, func(r term.Shell) bool { return r.Name == sh.Name && shellBusy(r) })
			// The terminal of a set-up command that runs is busy, but a clean-up or a delete stops it, so it keeps neither.
			if s.runsSetup(sh.Name) {
				busy = !exemptSetup
			}
			if busy {
				in.busy = append(in.busy, sh.Name)
			} else {
				in.idle = append(in.idle, sh.Name)
			}
		}
	}
	return in, nil
}

// closeShellsIn closes the shells in the worktree that a clean-up or a delete removes: those idle, and with force those
// that run a command too. Without force a command that runs keeps the worktree, and nothing is closed. It says why
// nothing was closed, or "". A shell it cannot stop is logged and left running.
func (s *Threads) closeShellsIn(ctx context.Context, key, worktree string, force bool) string {
	s.shellMu.Lock()
	defer s.shellMu.Unlock()
	in, err := s.shellsInTree(ctx, key, worktree, true)
	switch {
	case err != nil:
		return shellsUnlisted(err)
	case len(in.busy) > 0 && !force:
		return runningInWorktree
	}
	for _, name := range slices.Concat(in.idle, in.busy) {
		if err := s.stopShell(name); err != nil {
			log.Printf("orchestrator: closing shell %s in %s: %v", name, worktree, err)
		}
	}
	return ""
}

// busyShellIn says why a shell keeps a rewind from the files in worktree: one in it runs a command, which may write
// them, or tmux could not say. It is "" when none does. An idle shell does not keep the rewind.
func (s *Threads) busyShellIn(ctx context.Context, key, worktree string) string {
	s.shellMu.Lock()
	defer s.shellMu.Unlock()
	in, err := s.shellsInTree(ctx, key, worktree, false)
	switch {
	case err != nil:
		return shellsUnlisted(err)
	case len(in.busy) > 0:
		return runningInWorktree
	}
	return ""
}

// pending says why the thread is busy, or "" when it is not. Prompts are held while a turn runs, so they are named
// first, or their reason would rarely show. It takes mu.
func (s *Threads) pending(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	// A child's result kept for the next wake does not: it waits out the clean-up.
	case slices.ContainsFunc(s.wakes[id], func(h heldPrompt) bool { return !h.nextTurn }):
		return "messages wait for this thread"
	case s.turnRuns(id):
		return "a turn is running"
	}
	return ""
}

// Has says whether a thread of that id is running, in any project.
func (s *Threads) Has(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.info, func(in term.Info) bool { return in.Name.String() == id })
}

func (s *Threads) closeBrowser(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), tmuxTimeout)
	defer cancel()
	s.browsers.Close(ctx, id)
}

// Shell is one shell of the current project.
type Shell struct {
	ID      string `json:"id"`
	Folder  string `json:"folder"`  // the folder the shell started in
	Command string `json:"command"` // the name of the process in front in the shell, such as zsh, vim or node, or ""
	Busy    bool   `json:"busy"`    // Command is not the login shell, so closing the shell stops what runs in it
}

// Shells are the current project's shells, by shell number.
func (s *Threads) Shells() []Shell {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.shellsIn(s.project.Key())
}

// shellsIn are the shells of the project key, by shell number. It needs mu.
func (s *Threads) shellsIn(key string) []Shell {
	var mine []term.Shell
	for _, sh := range s.shells {
		if sh.Name.Project == key {
			mine = append(mine, sh)
		}
	}
	slices.SortFunc(mine, func(a, b term.Shell) int { return a.Name.Shell - b.Name.Shell })
	list := make([]Shell, len(mine))
	for i, sh := range mine {
		list[i] = Shell{ID: sh.Name.String(), Folder: sh.Folder, Command: sh.Command, Busy: shellBusy(sh)}
	}
	return list
}

// shellBusy says whether a command runs in front in the shell, as its terminal shows: a shell that waits for input is
// in front itself.
func shellBusy(sh term.Shell) bool {
	busy, err := procs.Busy(sh.PID)
	return err == nil && busy
}

// announceShells sends each project's shells when they changed since they were last sent. It needs mu.
func (s *Threads) announceShells() {
	keys := map[string]bool{}
	for _, sh := range s.shells {
		keys[sh.Name.Project] = true
	}
	for k := range s.sentShells {
		keys[k] = true
	}
	for _, k := range slices.Sorted(maps.Keys(keys)) {
		list := s.shellsIn(k)
		if slices.Equal(list, s.sentShells[k]) {
			continue
		}
		s.emit("shells", scoped.Of(k, list))
		if len(list) == 0 {
			delete(s.sentShells, k)
		} else {
			s.sentShells[k] = list
		}
	}
}

// loginShell is the program a new shell runs, as a login shell: the one in the environment tmux starts it with.
func (s *Threads) loginShell() string { return cmp.Or(environ.Get(s.tmux.Env(), "SHELL"), "/bin/zsh") }

// NewShell starts a shell in the current project, numbered after the shells it has, and returns its id. A shell is a
// login shell; it reports nothing: it is not an agent, so it gets no events and no thread number. It belongs to the
// project. The thread only picks where it starts: in the thread's worktree, or in the project folder with thread ""
// or once the worktree is gone. It is refused while a clean-up or a delete of the thread runs, which needs the
// worktree free of shells.
func (s *Threads) NewShell(thread string) (string, error) {
	s.shellMu.Lock()
	defer s.shellMu.Unlock()
	s.mu.Lock()
	proj := s.project
	deleting := s.deleting[thread]
	s.mu.Unlock()
	dir := proj.Dir
	if thread != "" {
		switch {
		case s.life.CleaningUp(thread):
			return "", fmt.Errorf("Thread %d is being cleaned up; open a shell when that ends", s.Number(thread))
		case deleting:
			return "", fmt.Errorf("Thread %d is being deleted; open a shell when that ends", s.Number(thread))
		}
		folder, err := s.threadFolder(thread)
		switch {
		case err == nil:
			dir = folder
		case !errors.Is(err, errFolderGone):
			return "", err
		}
	}
	return s.startShell(proj, dir)
}

// startShell starts a shell of the project proj in dir. It needs shellMu.
func (s *Threads) startShell(proj project.Project, dir string) (string, error) {
	return s.startShellRunning(proj, dir, "shell", []string{s.loginShell(), "-l"}, "")
}

// startShellRunning starts a shell of the project proj in dir, which runs argv in place of a login shell. It needs
// shellMu.
func (s *Threads) startShellRunning(proj project.Project, dir, title string, argv []string, setupOf string) (string, error) {
	s.mu.Lock()
	ctx := s.ctx
	var used []int
	for _, sh := range s.shells {
		if sh.Name.Project == proj.Key() {
			used = append(used, sh.Name.Shell)
		}
	}
	s.mu.Unlock()
	name := thread.Name{Project: proj.Key(), Shell: thread.NextN(used)}
	tctx, cancel := context.WithTimeout(ctx, tmuxTimeout)
	defer cancel()
	env := []string{"ORCHESTRATOR_PROJECT=" + proj.Key()}
	if setupOf != "" {
		env = s.reachGitHub(setupOf, env)
	}
	if err := s.tmux.NewSetupSession(tctx, name, title, dir, env, argv, startCols, startRows, setupOf); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// A refresh may have listed the shell before it was added here.
	s.shells = slices.DeleteFunc(s.shells, func(sh term.Shell) bool { return sh.Name == name })
	s.shells = append(s.shells, term.Shell{Name: name, Folder: dir, Setup: setupOf})
	s.shellStart[name] = time.Now()
	s.announceShells()
	return name.String(), nil
}

// CloseShell stops one shell of the current project.
func (s *Threads) CloseShell(id string) error {
	name, err := thread.ParseName(id)
	if err != nil {
		return err
	}
	if !name.IsShell() {
		return fmt.Errorf("%s is not a shell", id)
	}
	return s.stopShell(name)
}

// stopShell stops the shell name and its terminal.
func (s *Threads) stopShell(name thread.Name) error {
	s.forgetSetupShell(name)
	s.closeTerm(name.String())
	ctx, cancel := context.WithTimeout(s.context(), tmuxTimeout)
	defer cancel()
	if err := s.tmux.Kill(ctx, name); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.shells = slices.DeleteFunc(s.shells, func(sh term.Shell) bool { return sh.Name == name })
	s.announceShells()
	return nil
}

// hasBrowser says whether the thread's agent gets a tab of the project's browser: when the project allows it, the
// browser and agent-browser are there, and the thread has no brief.
func (s *Threads) hasBrowser(proj project.Project, brief string) bool {
	return brief == "" && proj.BrowserOn() && s.browsers.AgentReady()
}

// launchFor is what the thread's agent starts with. The agent learns when to use the app's tools, what plan mode asks of a Read thread,
// or its job for an orchestrator, whose grant is set, and about the browser when it has one; a thread with a brief learns only the brief. A child learns the title
// of its parent, the thread it works for. A thread for an issue learns the issue's number. A thread on a temporary branch learns to name it. A thread started by another
// thread gets that thread's handover last. askTool is the tool the agent asks the owner with.
func launchFor(askTool string, model project.Model, conversation, brief, handover string, access, grant thread.Access, browser bool, fork forkStart, parent string, issue int, tempBranch bool) agent.Launch {
	l := agent.Launch{Model: model.Model, Effort: model.Effort, Fast: model.Fast, Resume: conversation, Access: access}
	if brief != "" {
		l.Prompt = brief
		return l
	}
	l.Prompt = prompts.Base(askTool) + "\n\n" + prompts.GitHub()
	if tempBranch {
		l.Prompt += "\n\n" + prompts.TempBranch()
	}
	switch {
	case grant != "":
		l.Prompt += "\n\n" + prompts.Orchestrator(string(grant), askTool)
	case access == thread.Read:
		l.Prompt += "\n\n" + prompts.Read()
	}
	if issue > 0 {
		l.Prompt += "\n\n" + prompts.Issue(issue)
	}
	if fork.of != "" {
		l.ForkNote = prompts.Fork(fork.title)
		l.Prompt += "\n\n" + l.ForkNote
	}
	if parent != "" {
		l.Prompt += "\n\n" + prompts.Child(parent)
	}
	if browser {
		l.Browser = true
		l.Prompt += "\n\n" + prompts.Browser()
	}
	if handover != "" {
		l.Prompt += "\n\n" + prompts.Handover(handover)
	}
	return l
}
