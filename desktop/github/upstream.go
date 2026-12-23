package github

import (
	"net/http"
	"net/http/httptrace"
	"sync/atomic"
	"time"
)

// newUpstream is the way to GitHub. A connection on which nothing came for quiet gets a ping, and is closed when no
// answer to it comes within wait: one that went silent, as while the Mac slept, would hold every request until its caller
// gives up.
func newUpstream(quiet, wait time.Duration) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.DisableCompression = true // an answer goes back as it came
	t.HTTP2 = &http.HTTP2Config{SendPingTimeout: quiet, PingTimeout: wait}
	return t
}

// send sends the request to GitHub. One that only reads is sent once more, on a new connection, when its connection was
// lost before an answer came. A write never is: GitHub may have taken it already.
func (g *Gateway) send(req *http.Request, reads bool) (*http.Response, error) {
	var connected atomic.Bool
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
	resp, err := g.upstream.RoundTrip(req.WithContext(httptrace.WithClientTrace(req.Context(), trace)))
	if err == nil || !reads || !connected.Load() || req.Context().Err() != nil {
		return resp, err
	}
	again := req.Clone(req.Context())
	if req.GetBody != nil {
		if again.Body, err = req.GetBody(); err != nil {
			return nil, err
		}
	}
	// The other connections left from the same time are as dead.
	if pool, ok := g.upstream.(interface{ CloseIdleConnections() }); ok {
		pool.CloseIdleConnections()
	}
	return g.upstream.RoundTrip(again)
}
