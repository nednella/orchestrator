// Package rpc speaks JSON-RPC 2.0 with an agent, one message per line of its stdin and stdout.
package rpc

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"time"
)

// Conn is orchestrator's end of one run of an agent. The goroutine that runs Run does all its work: what the agent writes,
// what Do hands on and what a timer brings reach it through one queue. It never waits on the agent, whose input a
// goroutine of its own writes. Only Do, After and Err may be called on another goroutine.
type Conn struct {
	agent   string
	receive func(Request)
	logf    func(format string, args ...any)

	stdinMu  sync.Mutex
	stdinErr error
	out      *queue[[]byte]

	work *queue[func()]
	// lastID is the id of the latest request to the agent, and replies the ones that wait on its reply.
	lastID  int64
	replies map[int64]func(json.RawMessage, error)
	ended   bool
}

// Request is a request of the agent's, or with a nil ID a notification.
type Request struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
}

// message is one line, either way: a request has a Method and an ID, a notification only a Method, and a reply only an ID.
type message struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

type received struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *Error          `json:"error"`
}

// NoMethod is the code of a refusal of a method that the other end does not know.
const NoMethod = -32601

// Error is a refusal of the agent's, or of orchestrator's to a request of the agent's.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string { return e.Message }

// New is the connection to the agent, called by its name in what the connection logs. receive gets each request and
// notification of the agent's while Run runs.
func New(agent string, stdin io.Writer, receive func(Request), logf func(format string, args ...any)) *Conn {
	c := &Conn{agent: agent, receive: receive, logf: logf, out: newQueue[[]byte](), work: newQueue[func()](), replies: map[int64]func(json.RawMessage, error){}}
	go c.write(stdin)
	return c
}

// Run does the connection's work until the agent writes no more on stdout.
func (c *Conn) Run(stdout io.Reader) {
	go c.read(stdout)
	for {
		work, ok := c.work.pop()
		if !ok {
			return
		}
		work()
	}
}

// End answers every request that waits with the agent's exit, once Run has returned.
func (c *Conn) End() {
	c.ended = true
	waiting := c.replies
	c.replies = nil
	for _, done := range waiting {
		done(nil, c.errExited())
	}
	c.out.close()
}

// Ended reports whether End was called, so that no reply comes.
func (c *Conn) Ended() bool { return c.ended }

func (c *Conn) errExited() error { return fmt.Errorf("%s has exited", c.agent) }

// Err is why the agent takes no more input, nil while it does.
func (c *Conn) Err() error {
	c.stdinMu.Lock()
	defer c.stdinMu.Unlock()
	return c.stdinErr
}

// Do hands f to the goroutine that runs Run. After an error f never runs.
func (c *Conn) Do(f func()) error {
	if err := c.Err(); err != nil {
		return err
	}
	if !c.work.push(f) {
		return c.errExited()
	}
	return nil
}

// After has the goroutine that runs Run call f in time, unless the timer it returns is stopped or the agent has ended by
// then.
func (c *Conn) After(d time.Duration, f func()) *time.Timer {
	return time.AfterFunc(d, func() { c.work.push(f) })
}

// Call sends a request. done gets the agent's reply, or an error when the agent ends without one.
func (c *Conn) Call(method string, params any, done func(json.RawMessage, error)) {
	if c.ended {
		done(nil, c.errExited())
		return
	}
	c.lastID++
	c.replies[c.lastID] = done
	c.send(message{ID: json.RawMessage(fmt.Sprint(c.lastID)), Method: method, Params: params})
}

func (c *Conn) Notify(method string, params any) {
	c.send(message{Method: method, Params: params})
}

// Reply answers the agent's request id.
func (c *Conn) Reply(id json.RawMessage, result any) { c.send(message{ID: id, Result: result}) }

// RefuseUnknown answers a request whose method orchestrator does not know.
func (c *Conn) RefuseUnknown(r Request) {
	c.send(message{ID: r.ID, Error: &Error{NoMethod, "Method not found: " + r.Method}})
}

func (c *Conn) send(m message) {
	m.Version = "2.0"
	line, err := json.Marshal(m)
	if err != nil {
		c.logf("%s: %v", m.Method, err)
		return
	}
	c.out.push(append(line, '\n'))
}

// write gives the agent each line of the out queue until one fails, after which the agent gets no more. It is a goroutine
// of its own, so that the reader of the agent's output never waits on the agent's input.
func (c *Conn) write(stdin io.Writer) {
	for {
		line, ok := c.out.pop()
		if !ok {
			return
		}
		if _, err := stdin.Write(line); err != nil {
			c.stdinMu.Lock()
			c.stdinErr = fmt.Errorf("%s's stdin is closed: %w", c.agent, err)
			c.stdinMu.Unlock()
			c.out.close()
			return
		}
	}
}

// read hands each line the agent writes to the goroutine that runs Run, and ends its work when the agent writes no more.
func (c *Conn) read(stdout io.Reader) {
	defer c.work.close()
	r := bufio.NewReader(stdout)
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			c.work.push(func() { c.receiveLine(line) })
		}
		if err != nil {
			if err != io.EOF {
				c.work.push(func() { c.logf("read %s: %v", c.agent, err) })
			}
			return
		}
	}
}

func (c *Conn) receiveLine(line []byte) {
	var m received
	if err := json.Unmarshal(line, &m); err != nil {
		c.logf("%s wrote a line that is not JSON-RPC: %s", c.agent, bytes.TrimSpace(line))
		return
	}
	if m.Method == "" {
		c.replied(m)
		return
	}
	c.receive(Request{ID: m.ID, Method: m.Method, Params: m.Params})
}

func (c *Conn) replied(m received) {
	var id int64
	if json.Unmarshal(m.ID, &id) != nil {
		return
	}
	done := c.replies[id]
	if done == nil {
		return
	}
	delete(c.replies, id)
	if m.Error != nil {
		done(nil, m.Error)
		return
	}
	done(m.Result, nil)
}
