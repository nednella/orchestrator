package agy

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

type result = json.RawMessage

// message is one line of JSON-RPC 2.0, either way: a request has a Method and an ID, a notification only a Method, and a
// reply only an ID. The ids of agy's own requests are strings.
type message struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type received struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

const (
	codeNoMethod  = -32601
	codeBadParams = -32602
	codeBusy      = -32603
	codeSignIn    = -32000
)

// rpcError is a refusal of agy's, or of the connection's to a request of agy's.
type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string {
	if e.Code == codeSignIn {
		return "Antigravity is not signed in: run `agy login` in a terminal"
	}
	return e.Message
}

var errExited = errors.New("agy has exited")

// write gives agy each line of the out queue until one fails, after which agy gets no more. It is a goroutine of its
// own, so that the reader of agy's output never waits on agy's input.
func (c *connection) write(stdin io.Writer) {
	for {
		line, ok := c.out.pop()
		if !ok {
			return
		}
		if _, err := stdin.Write(line); err != nil {
			c.stdinMu.Lock()
			c.stdinErr = fmt.Errorf("agy's stdin is closed: %w", err)
			c.stdinMu.Unlock()
			c.out.close()
			return
		}
	}
}

// read hands each line agy writes to the goroutine that runs Wait, and ends its work when agy writes no more.
func (c *connection) read(stdout io.Reader) {
	defer c.work.close()
	r := bufio.NewReader(stdout)
	for {
		line, err := r.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			c.work.push(func() { c.receive(line) })
		}
		if err != nil {
			if err != io.EOF {
				c.work.push(func() { c.logf("read agy: %v", err) })
			}
			return
		}
	}
}

func (c *connection) send(m message) {
	m.Version = "2.0"
	line, err := json.Marshal(m)
	if err != nil {
		c.logf("%s: %v", m.Method, err)
		return
	}
	c.out.push(append(line, '\n'))
}

func (c *connection) notify(method string, params any) {
	c.send(message{Method: method, Params: params})
}

// call sends a request. done gets agy's reply, or an error when agy ends without one.
func (c *connection) call(method string, params any, done func(result, error)) {
	if c.ended {
		done(nil, errExited)
		return
	}
	c.lastID++
	c.replies[c.lastID] = done
	c.send(message{ID: json.RawMessage(fmt.Sprint(c.lastID)), Method: method, Params: params})
}

func (c *connection) reply(id json.RawMessage, result any) { c.send(message{ID: id, Result: result}) }

func (c *connection) receive(line []byte) {
	var m received
	if err := json.Unmarshal(line, &m); err != nil {
		c.logf("agy wrote a line that is not JSON-RPC: %s", bytes.TrimSpace(line))
		return
	}
	switch {
	case m.Method == "":
		c.replied(m)
	case m.ID == nil:
		if m.Method == "session/update" {
			c.update(m.Params)
		}
	case m.Method == "session/request_permission":
		c.permission(m.ID, m.Params)
	case m.Method == "elicitation/create":
		c.question(m.ID, m.Params)
	default:
		c.send(message{ID: m.ID, Error: &rpcError{codeNoMethod, "Method not found: " + m.Method}})
	}
}

func (c *connection) replied(m received) {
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
