package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nednella/orchestrator/internal/agent"
)

// fakeClaude is a Starter that acts as Claude in stream-json: it answers a get_usage line with reply, after delay, once
// it has written a hook line and a line that is not JSON; with no reply it never answers. It exits when its stdin
// closes or its context ends.
type fakeClaude struct {
	reply string
	delay time.Duration

	mu        sync.Mutex
	empty     []bool // whether dir was empty at each start
	starts    int
	waited    int
	argv      []string
	dirs      []string
	lines     []string
	deadlines []time.Time
}

func (f *fakeClaude) start(ctx context.Context, dir string, argv []string) (io.WriteCloser, io.Reader, func() error, error) {
	in, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, nil, err
	}
	deadline, _ := ctx.Deadline()
	f.mu.Lock()
	f.starts++
	f.empty = append(f.empty, len(in) == 0)
	f.argv, f.dirs, f.deadlines = argv, append(f.dirs, dir), append(f.deadlines, deadline)
	f.mu.Unlock()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		sc := bufio.NewScanner(inR)
		for sc.Scan() {
			f.mu.Lock()
			f.lines = append(f.lines, sc.Text())
			f.mu.Unlock()
			if f.reply == "" || !strings.Contains(sc.Text(), `"subtype":"get_usage"`) {
				continue
			}
			go func() {
				time.Sleep(f.delay)
				io.WriteString(outW, `{"type":"system","subtype":"hook_started","hook_name":"SessionStart:startup"}`+"\nnot json\n"+f.reply+"\n")
			}()
		}
	}()
	wait := func() error {
		select {
		case <-closed:
		case <-ctx.Done():
		}
		inR.Close()
		outW.Close()
		f.mu.Lock()
		f.waited++
		f.mu.Unlock()
		return ctx.Err()
	}
	return inW, outR, wait, nil
}

func (f *fakeClaude) seen() (starts, waited int, lines []string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts, f.waited, slices.Clone(f.lines)
}

const weekly96 = `{"rate_limits":{"five_hour":null,"seven_day":{"utilization":96,"resets_at":"2026-11-30T22:59:59.804611+00:00"}}}`

const usageReply = `{"type":"control_response","response":{"subtype":"success","request_id":"orc-usage","response":` + weekly96 + `}}`

func TestAProbeAsksOnlyForTheUsage(t *testing.T) {
	t.Parallel()
	f := &fakeClaude{reply: usageReply}
	dir := filepath.Join(t.TempDir(), "usage-probe")
	// What a probe left, as one the app was quit during, is gone before the next starts.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "left.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if raw, err := probe(t.Context(), f.start, dir); err != nil || string(raw) != weekly96 {
		t.Fatalf("probe = %s, %v; want Claude's answer", raw, err)
	}
	starts, waited, lines := f.seen()
	if starts != 1 || waited != 1 {
		t.Fatalf("%d starts, %d waits; want one probe, waited for", starts, waited)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], `"subtype":"get_usage"`) || strings.Contains(lines[0], `"type":"user"`) {
		t.Errorf("stdin = %q, want only the get_usage request", lines)
	}
	want := []string{"claude", "-p", "--input-format", "stream-json", "--output-format", "stream-json", "--verbose", "--strict-mcp-config", "--tools", "", "--setting-sources", "project,local"}
	if !slices.Equal(f.argv, want) {
		t.Errorf("argv = %q, want %q", f.argv, want)
	}
	if f.dirs[0] != dir || !f.empty[0] {
		t.Errorf("the probe ran in %s, empty: %v; want %s, emptied", f.dirs[0], f.empty[0], dir)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the probe's folder is still there: %v", err)
	}
}

func TestAProbeThatFailsSaysWhy(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, reply, want string }{
		{"Claude's error", `{"type":"control_response","response":{"subtype":"error","request_id":"orc-usage","error":"Not logged in"}}`, "the usage probe: Not logged in"},
		{"an empty answer", `{"type":"control_response","response":{"subtype":"success","request_id":"orc-usage"}}`, "the usage probe's answer was empty"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeClaude{reply: tt.reply}
			if _, err := probe(t.Context(), f.start, filepath.Join(t.TempDir(), "usage-probe")); err == nil || err.Error() != tt.want {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
			if starts, waited, _ := f.seen(); starts != 1 || waited != 1 {
				t.Errorf("%d probes, %d waits; want one, waited for", starts, waited)
			}
		})
	}
}

func TestProbeTimesOut(t *testing.T) {
	t.Parallel()
	f := &fakeClaude{}
	dir := filepath.Join(t.TempDir(), "usage-probe")
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	began := time.Now()
	_, err := probe(ctx, f.start, dir)
	if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("err = %v, want the probe not to have answered in time", err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("the probe took %v", took)
	}
	if _, waited, _ := f.seen(); waited != 1 {
		t.Errorf("%d waits, want the probe waited for", waited)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the probe's folder is still there: %v", err)
	}
	// Without a nearer deadline of the caller's, a probe runs for at most 15 s, so with its 5 s for the pipes it ends
	// within 20 s.
	f = &fakeClaude{reply: usageReply}
	if _, err := probe(context.Background(), f.start, dir); err != nil {
		t.Fatal(err)
	}
	if deadline := f.deadlines[0]; deadline.IsZero() || deadline.After(time.Now().Add(15*time.Second)) {
		t.Errorf("the probe's deadline is %v, want one at most 15 s on", deadline)
	}
	if probeTimeout+waitDelay > 20*time.Second {
		t.Errorf("a probe may take %v, over 20 s", probeTimeout+waitDelay)
	}
}

func TestAProbeThatEndsWithoutAnAnswerFails(t *testing.T) {
	t.Parallel()
	start := func(ctx context.Context, dir string, argv []string) (io.WriteCloser, io.Reader, func() error, error) {
		return Exec(os.Environ())(ctx, dir, []string{"sh", "-c", "read line; echo 'not logged in' >&2; exit 1"})
	}
	_, err := probe(context.Background(), start, t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "ended without an answer") {
		t.Errorf("err = %v, want the probe to have ended without an answer", err)
	}
}

func TestExec(t *testing.T) {
	t.Parallel()
	env := append(os.Environ(), "ORCHESTRATOR_THREAD=main/abcdefgh")
	for _, tt := range []struct {
		name    string
		argv    []string
		stdin   string
		stdout  string
		cancel  bool
		waitErr string
	}{
		{"reads stdin and writes stdout", []string{"sh", "-c", "read line; echo \"got $line\""}, "hi\n", "got hi\n", false, ""},
		{"keeps only what Claude needs", []string{"sh", "-c", "echo \"[$ORCHESTRATOR_THREAD] $(basename \"$TMPDIR\")\""}, "", "[] dir\n", false, ""},
		{"names stderr when it fails", []string{"sh", "-c", "echo broken >&2; exit 3"}, "", "", false, "broken"},
		{"is stopped when its context ends", []string{"sh", "-c", "sleep 30"}, "", "", true, "killed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "dir")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			stdin, stdout, wait, err := Exec(env)(ctx, dir, tt.argv)
			if err != nil {
				t.Fatal(err)
			}
			io.WriteString(stdin, tt.stdin)
			stdin.Close()
			if tt.cancel {
				cancel()
			}
			out, _ := io.ReadAll(stdout)
			done := make(chan error, 1)
			go func() { done <- wait() }()
			var werr error
			select {
			case werr = <-done:
			case <-time.After(10 * time.Second):
				t.Fatal("wait did not return")
			}
			if string(out) != tt.stdout {
				t.Errorf("stdout = %q, want %q", out, tt.stdout)
			}
			if tt.waitErr == "" && werr != nil || tt.waitErr != "" && (werr == nil || !strings.Contains(werr.Error(), tt.waitErr)) {
				t.Errorf("wait = %v, want %q", werr, tt.waitErr)
			}
		})
	}
	if _, _, _, err := Exec(env)(context.Background(), t.TempDir(), nil); err == nil {
		t.Error("Exec with no command started one")
	}
}

func TestProbeSaysAClaudeWithoutGetUsage(t *testing.T) {
	t.Parallel()
	f := &fakeClaude{reply: `{"type":"control_response","response":{"subtype":"error","request_id":"orc-usage","error":"Unsupported control request subtype: get_usage"}}`}
	if _, err := probe(context.Background(), f.start, t.TempDir()); !errors.Is(err, errNoUsage) {
		t.Errorf("err = %v, want errNoUsage", err)
	}
}

func TestAProbesGrandchildIsGone(t *testing.T) {
	t.Parallel()
	pidFile := filepath.Join(t.TempDir(), "pid")
	// The grandchild leaves the pipes, so nothing waits on it, and runs on after the probe's claude answered and exited.
	script := `sleep 300 </dev/null >/dev/null 2>&1 & echo $! > ` + pidFile + `
read line
echo '` + usageReply + `'
cat >/dev/null`
	start := func(ctx context.Context, dir string, argv []string) (io.WriteCloser, io.Reader, func() error, error) {
		return Exec(os.Environ())(ctx, dir, []string{"sh", "-c", script})
	}
	raw, err := probe(context.Background(), start, filepath.Join(t.TempDir(), "usage-probe"))
	if err != nil || len(raw) == 0 {
		t.Fatalf("probe = %s, %v; want the answer", raw, err)
	}
	data, err := os.ReadFile(pidFile)
	if err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(pid, syscall.SIGKILL) })
	deadline := time.Now().Add(2 * time.Second)
	for syscall.Kill(pid, 0) == nil && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if syscall.Kill(pid, 0) == nil {
		t.Errorf("the probe's grandchild %d still runs", pid)
	}
}

func TestReadUsage(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		answer string
		want   []agent.Window
		err    bool
	}{
		{"the recorded answer", weekly96, []agent.Window{{Name: "seven_day", Label: "Weekly", Left: 4, ResetsAt: 1796079599804}}, false},
		{"every window", `{"rate_limits":{
			"five_hour":{"utilization":25.5,"resets_at":"2026-11-26T15:00:00Z"},
			"seven_day":{"utilization":40,"resets_at":"2026-11-30T23:00:00Z"},
			"model_scoped":[{"display_name":"Fable","utilization":10,"resets_at":"2026-11-30T23:00:00Z"},{"display_name":"","utilization":5}],
			"extra_usage":{"is_enabled":true,"utilization":30}}}`, []agent.Window{
			{Name: "five_hour", Label: "Session", Left: 74.5, ResetsAt: 1795705200000},
			{Name: "seven_day", Label: "Weekly", Left: 60, ResetsAt: 1796079600000},
			{Name: "model:Fable", Label: "Weekly · Fable", Left: 90, ResetsAt: 1796079600000},
			{Name: "spend", Label: "Monthly spend", Left: 70},
		}, false},
		{"spend that is off", `{"rate_limits":{"extra_usage":{"is_enabled":false,"utilization":null}}}`, nil, false},
		{"over the limit", `{"rate_limits":{"seven_day":{"utilization":104,"resets_at":"bad"}}}`, []agent.Window{{Name: "seven_day", Label: "Weekly", Left: 0}}, false},
		{"no plan limits", `{"rate_limits_available":false}`, nil, false},
		{"not JSON", `{`, nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Provider{}.ReadUsage(json.RawMessage(tt.answer))
			if (err != nil) != tt.err {
				t.Fatalf("err = %v, want an error: %v", err, tt.err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("windows = %+v, want %+v", got, tt.want)
			}
		})
	}
}
