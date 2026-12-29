package rpc

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"testing"
	"time"
)

// far is the agent's end of a connection whose Run has begun, and lines what the connection logs, tells and answers.
type far struct {
	in    *bufio.Scanner
	out   *io.PipeWriter
	stdin *io.PipeReader
	lines chan string
}

func connect(t *testing.T) (*Conn, *far) {
	t.Helper()
	inR, inW := io.Pipe()
	outR, outW := io.Pipe()
	f := &far{in: bufio.NewScanner(inR), out: outW, stdin: inR, lines: make(chan string, 16)}
	var c *Conn
	c = New("codex", inW, func(r Request) {
		if r.ID != nil {
			c.RefuseUnknown(r)
		}
		f.lines <- r.Method + string(r.Params)
	}, func(format string, args ...any) { f.lines <- fmt.Sprintf(format, args...) })
	ran := make(chan struct{})
	go func() {
		defer close(ran)
		c.Run(outR)
		c.End()
		f.lines <- "ended"
	}()
	t.Cleanup(func() {
		outW.Close()
		inR.Close()
		<-ran
	})
	return c, f
}

func (f *far) write(t *testing.T, line string) {
	t.Helper()
	if _, err := io.WriteString(f.out, line+"\n"); err != nil {
		t.Fatal(err)
	}
}

func (f *far) wants(t *testing.T, want ...string) {
	t.Helper()
	var got []string
	for range want {
		select {
		case l := <-f.lines:
			got = append(got, l)
		case <-time.After(10 * time.Second):
			t.Fatalf("after %q nothing came, want %q", got, want)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func (f *far) reads(t *testing.T, want string) {
	t.Helper()
	if !f.in.Scan() || f.in.Text() != want {
		t.Errorf("the agent reads %s, want %s", f.in.Text(), want)
	}
}

// ask calls method and logs the reply.
func (f *far) ask(t *testing.T, c *Conn, method string) {
	t.Helper()
	if err := c.Do(func() {
		c.Call(method, nil, func(r json.RawMessage, err error) { f.lines <- fmt.Sprintf("%s: %s %v", method, string(r), err) })
	}); err != nil {
		t.Fatal(err)
	}
}

func TestEachReplyReachesItsRequest(t *testing.T) {
	t.Parallel()
	c, f := connect(t)
	f.ask(t, c, "first")
	f.reads(t, `{"jsonrpc":"2.0","id":1,"method":"first"}`)
	f.ask(t, c, "second")
	f.reads(t, `{"jsonrpc":"2.0","id":2,"method":"second"}`)
	f.write(t, `{"id":2,"result":{"ok":true}}`)
	f.write(t, `{"id":1,"error":{"code":-32600,"message":"no active turn"}}`)
	f.write(t, `{"id":1,"result":{}}`)
	f.write(t, `{"method":"news"}`)
	f.wants(t, `second: {"ok":true} <nil>`, "first:  no active turn", "news")
}

func TestWhatTheAgentAsksIsAnswered(t *testing.T) {
	t.Parallel()
	_, f := connect(t)
	f.write(t, `{"id":"a","method":"open","params":{"n":1}}`)
	f.reads(t, `{"jsonrpc":"2.0","id":"a","error":{"code":-32601,"message":"Method not found: open"}}`)
	f.write(t, "warning")
	f.wants(t, `open{"n":1}`, "codex wrote a line that is not JSON-RPC: warning")
}

func TestTheEndOfTheAgentAnswersWhatWaits(t *testing.T) {
	t.Parallel()
	c, f := connect(t)
	f.ask(t, c, "first")
	f.reads(t, `{"jsonrpc":"2.0","id":1,"method":"first"}`)
	f.out.Close()
	f.wants(t, "first:  codex has exited", "ended")
	if err := c.Do(func() { t.Error("work runs after the end") }); err == nil || err.Error() != "codex has exited" {
		t.Errorf("Do = %v", err)
	}
	c.Call("late", nil, func(_ json.RawMessage, err error) { f.lines <- err.Error() })
	f.wants(t, "codex has exited")
}

func TestAnAgentThatTakesNoMoreInputIsNamed(t *testing.T) {
	t.Parallel()
	c, f := connect(t)
	f.stdin.Close()
	f.ask(t, c, "first")
	for deadline := time.Now().Add(10 * time.Second); c.Err() == nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the closed stdin is no error")
		}
	}
	if err := c.Do(func() {}); !errors.Is(err, io.ErrClosedPipe) || err.Error() != "codex's stdin is closed: io: read/write on closed pipe" {
		t.Errorf("Do = %v", err)
	}
}
