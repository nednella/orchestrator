package agy

import (
	"encoding/json"
	"errors"

	"github.com/nednella/orchestrator/internal/agent/rpc"
)

type result = json.RawMessage

const (
	codeBadParams = -32602
	codeBusy      = -32603
	codeSignIn    = -32000
)

var errSignedOut = errors.New("Antigravity is not signed in: run `agy login` in a terminal")

// call sends a request. done gets agy's reply, or an error when agy ends without one.
func (c *connection) call(method string, params any, done func(result, error)) {
	c.rpc.Call(method, params, func(r result, err error) {
		var refused *rpc.Error
		if errors.As(err, &refused) && refused.Code == codeSignIn {
			err = errSignedOut
		}
		done(r, err)
	})
}

func (c *connection) receive(r rpc.Request) {
	switch {
	case r.ID == nil:
		if r.Method == "session/update" {
			c.update(r.Params)
		}
	case r.Method == "session/request_permission":
		c.permission(r.ID, r.Params)
	case r.Method == "elicitation/create":
		c.question(r.ID, r.Params)
	default:
		c.rpc.RefuseUnknown(r)
	}
}
