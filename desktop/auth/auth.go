// Package auth signs the owner in to Claude by running Claude's own CLI, since a thread's headless Claude refuses
// /login and /logout.
package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/nednella/orchestrator/internal/agent/claude"
)

const (
	// loginTimeout is how long a sign-in may wait for the owner.
	loginTimeout   = 10 * time.Minute
	commandTimeout = 15 * time.Second
	// outputCap bounds the output of a sign-in that is kept for its URL and its last line.
	outputCap = 64 << 10
)

// Sign-in progress, sent as the auth:login event.
const (
	StateStarting  = "starting"
	StateWaiting   = "waiting"
	StateDone      = "done"
	StateFailed    = "failed"
	StateCancelled = "cancelled"
)

// Status is who Claude is signed in as.
type Status struct {
	LoggedIn bool   `json:"loggedIn"`
	Method   string `json:"method"`
	Email    string `json:"email"`
}

// Progress is the payload of the auth:login event: URL is the page to sign in at once State is waiting, Error says why
// a sign-in failed.
type Progress struct {
	State string `json:"state"`
	URL   string `json:"url"`
	Error string `json:"error"`
}

// session is the sign-in that runs. A replaced one ends with no word to the front end, which follows its successor.
type session struct {
	stdin     io.WriteCloser
	cancel    context.CancelFunc
	cancelled bool
	replaced  bool
}

// Service signs the owner in and out, and tells the front end of a sign-in's progress as the auth:login event.
type Service struct {
	start   claude.Starter
	emit    func(event string, payload any)
	ctx     func() context.Context
	timeout time.Duration

	mu    sync.Mutex
	login *session
}

func NewService(start claude.Starter, emit func(string, any), ctx func() context.Context) *Service {
	return &Service{start: start, emit: emit, ctx: ctx, timeout: loginTimeout}
}

// Status says whether Claude is signed in.
func (s *Service) Status() (Status, error) {
	out, err := s.output(s.ctx(), "auth", "status", "--json")
	// A Claude that is not signed in exits with 1 and still prints its answer.
	var raw struct {
		LoggedIn bool   `json:"loggedIn"`
		Method   string `json:"authMethod"`
		Email    string `json:"email"`
	}
	if jerr := json.Unmarshal(out, &raw); jerr != nil {
		log.Printf("orchestrator: reading Claude's sign-in status: %v: %v", err, jerr)
		return Status{}, errors.New("Could not read whether Claude is signed in")
	}
	return Status{LoggedIn: raw.LoggedIn, Method: raw.Method, Email: raw.Email}, nil
}

// Logout signs Claude out.
func (s *Service) Logout() error {
	if _, err := s.output(s.ctx(), "auth", "logout"); err != nil {
		log.Printf("orchestrator: signing Claude out: %v", err)
		return errors.New("Could not sign out of Claude")
	}
	return nil
}

// output runs claude with args to its end and returns what it printed, also when it failed.
func (s *Service) output(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	stdin, stdout, wait, err := s.start(ctx, "", append([]string{"claude"}, args...))
	if err != nil {
		return nil, err
	}
	stdin.Close()
	out, rerr := io.ReadAll(io.LimitReader(stdout, outputCap))
	werr := wait()
	if werr == nil {
		werr = rerr
	}
	return out, werr
}

// Login starts Claude's sign-in, which opens the owner's browser, and returns once it started. It stops one that still
// runs, which a window that reloaded no longer follows.
func (s *Service) Login() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.login != nil {
		s.login.replaced = true
		s.login.cancel()
		s.login = nil
	}
	ctx, cancel := context.WithTimeout(s.ctx(), s.timeout)
	stdin, stdout, wait, err := s.start(ctx, "", []string{"claude", "auth", "login", "--claudeai"})
	if err != nil {
		cancel()
		log.Printf("orchestrator: starting Claude's sign-in: %v", err)
		return errors.New("Could not start Claude's sign-in")
	}
	sess := &session{stdin: stdin, cancel: cancel}
	s.login = sess
	s.emit("auth:login", Progress{State: StateStarting})
	go s.follow(ctx, sess, stdout, wait)
	return nil
}

// LoginCode gives the running sign-in the code its page shows, for a browser that cannot reach the app by itself.
func (s *Service) LoginCode(code string) error {
	code = strings.TrimSpace(code)
	if code == "" || strings.ContainsAny(code, "\r\n") {
		return errors.New("Paste the code the sign-in page shows")
	}
	s.mu.Lock()
	sess := s.login
	s.mu.Unlock()
	if sess == nil {
		return errors.New("No sign-in is running")
	}
	if _, err := io.WriteString(sess.stdin, code+"\n"); err != nil {
		log.Printf("orchestrator: giving Claude's sign-in its code: %v", err)
		return errors.New("No sign-in is running")
	}
	return nil
}

// LoginCancel stops the running sign-in, if any.
func (s *Service) LoginCancel() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.login != nil {
		s.login.cancelled = true
		s.login.cancel()
	}
	return nil
}

// follow reads the sign-in's output for its URL until it ends, then tells how it ended. It ends with the app's
// context too, which kills the process, and then tells nothing.
func (s *Service) follow(ctx context.Context, sess *session, stdout io.Reader, wait func() error) {
	defer sess.cancel()
	var seen []byte
	var link string
	buf := make([]byte, 4096)
	for {
		n, err := stdout.Read(buf)
		if seen = append(seen, buf[:n]...); len(seen) > outputCap {
			seen = seen[len(seen)-outputCap:]
		}
		if link == "" {
			if link = loginURL(string(seen)); link != "" {
				s.emit("auth:login", Progress{State: StateWaiting, URL: link})
			}
		}
		if err != nil {
			break
		}
	}
	werr := wait()
	sess.stdin.Close()
	s.mu.Lock()
	cancelled, replaced := sess.cancelled, sess.replaced
	if s.login == sess {
		s.login = nil
	}
	s.mu.Unlock()
	switch {
	case replaced:
	case cancelled:
		s.emit("auth:login", Progress{State: StateCancelled})
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		s.emit("auth:login", Progress{State: StateFailed, Error: "The sign-in timed out"})
	case ctx.Err() != nil:
	case werr != nil:
		log.Printf("orchestrator: Claude's sign-in: %v", werr)
		s.emit("auth:login", Progress{State: StateFailed, Error: failure(werr)})
	default:
		if st, err := s.Status(); err != nil || !st.LoggedIn {
			s.emit("auth:login", Progress{State: StateFailed, Error: "Claude did not sign you in"})
			return
		}
		s.emit("auth:login", Progress{State: StateDone})
	}
}

var (
	// hyperlink is an OSC 8 link, whose address is kept; control is every other escape sequence.
	hyperlink = regexp.MustCompile(`\x1b\]8;[^;\x07\x1b]*;([^\x07\x1b]*)(?:\x07|\x1b\\)`)
	control   = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b\[[0-?]*[ -/]*[@-~]`)
	address   = regexp.MustCompile(`https://[^\s\x00-\x1f"'<>]+`)
)

// clean is output with its escape sequences taken out, the address of each link put on a line of its own.
func clean(output string) string {
	return control.ReplaceAllString(hyperlink.ReplaceAllString(output, "\n$1\n"), "")
}

// loginURL is the first address in output on Anthropic's own hosts: the sign-in page. Others are left alone.
func loginURL(output string) string {
	for _, m := range address.FindAllString(clean(output), -1) {
		m = strings.TrimRight(m, ".,;)")
		u, err := url.Parse(m)
		if err != nil {
			continue
		}
		host := strings.ToLower(u.Hostname())
		for _, d := range []string{"claude.ai", "claude.com", "anthropic.com"} {
			if host == d || strings.HasSuffix(host, "."+d) {
				return m
			}
		}
	}
	return ""
}

// failure is what Claude said on stderr when the sign-in failed, as that its code was not accepted.
func failure(err error) string {
	var exit *claude.ExitError
	if !errors.As(err, &exit) || exit.Stderr == "" {
		return "The sign-in failed"
	}
	return string([]rune(exit.Stderr)[:min(len([]rune(exit.Stderr)), 200)])
}
