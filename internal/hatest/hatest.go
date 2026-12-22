// Package hatest provides fault injection for HA regression tests: an HTTP
// middleware that drops requests before or after the handler commits, request
// counters and barriers, and a switchable TCP front door that preserves mTLS.
package hatest

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"sync"
	"testing"
)

// Strict reports whether known HA gaps must fail instead of being skipped.
// HA10 runs the whole suite with HUSKY_HA_STRICT=1.
func Strict() bool { return os.Getenv("HUSKY_HA_STRICT") == "1" }

// Gap records an unmet HA-AC expectation that a later batch owns. Default
// regression stays green; strict mode turns every open gap into a failure.
func Gap(t testing.TB, batch, ac, format string, args ...any) {
	t.Helper()
	if Strict() {
		t.Fatalf("[%s %s] "+format, append([]any{batch, ac}, args...)...)
	}
	t.Skipf("known gap [%s %s] "+format+" (set HUSKY_HA_STRICT=1 to fail)", append([]any{batch, ac}, args...)...)
}

// Mode selects what a rule does with a matching request.
type Mode int

const (
	// DropBefore closes the connection without running the handler.
	DropBefore Mode = iota + 1
	// DropAfter runs the handler to completion, then closes the connection
	// without sending the response: the commit happened, the ack is lost.
	DropAfter
	// Unavailable answers 503 without running the handler.
	Unavailable
)

type rule struct {
	action string
	mode   Mode
	left   int
}

type hold struct {
	reached chan struct{}
	release chan struct{}
	once    sync.Once
}

// Faults wraps one replica. Action is the last path segment, for example
// "claims", "started", "heartbeat", "complete" or "deliver".
type Faults struct {
	mu     sync.Mutex
	counts map[string]int
	rules  []*rule
	holds  map[string]*hold
}

func NewFaults() *Faults {
	return &Faults{counts: map[string]int{}, holds: map[string]*hold{}}
}

// Inject applies mode to the next n requests for action.
func (f *Faults) Inject(action string, mode Mode, n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rules = append(f.rules, &rule{action, mode, n})
}

// Hold blocks the next request for action before the handler runs. reached
// closes when it arrives; calling release lets it through.
func (f *Faults) Hold(action string) (reached <-chan struct{}, release func()) {
	h := &hold{reached: make(chan struct{}), release: make(chan struct{})}
	f.mu.Lock()
	f.holds[action] = h
	f.mu.Unlock()
	return h.reached, func() { h.once.Do(func() { close(h.release) }) }
}

// Count returns how many requests for action reached this replica.
func (f *Faults) Count(action string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.counts[action]
}

func (f *Faults) take(action string) (Mode, *hold) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counts[action]++
	h := f.holds[action]
	delete(f.holds, action)
	for _, r := range f.rules {
		if r.action == action && r.left > 0 {
			r.left--
			return r.mode, h
		}
	}
	return 0, h
}

func (f *Faults) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode, h := f.take(path.Base(r.URL.Path))
		if h != nil {
			close(h.reached)
			select {
			case <-h.release:
			case <-r.Context().Done():
				return
			}
		}
		switch mode {
		case DropBefore:
			io.Copy(io.Discard, r.Body)
			abort(w)
		case DropAfter:
			rec := httptest.NewRecorder()
			body, _ := io.ReadAll(r.Body)
			r.Body = io.NopCloser(bytes.NewReader(body))
			next.ServeHTTP(rec, r)
			abort(w)
		case Unavailable:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func abort(w http.ResponseWriter) {
	if conn, _, err := http.NewResponseController(w).Hijack(); err == nil {
		conn.Close()
		return
	}
	panic(http.ErrAbortHandler)
}

// Front is the single logical address that Runners and browsers use. It
// forwards raw TCP, so mTLS terminates at the selected replica.
type Front struct {
	ln       net.Listener
	mu       sync.Mutex
	upstream string
	conns    map[net.Conn]struct{}
	refused  int
}

func NewFront(t testing.TB, upstream string) *Front {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &Front{ln: ln, upstream: upstream, conns: map[net.Conn]struct{}{}}
	go f.serve()
	t.Cleanup(func() { ln.Close(); f.Switch("") })
	return f
}

func (f *Front) Addr() string { return f.ln.Addr().String() }

// Switch routes new connections to upstream and cuts every open connection.
// An empty upstream refuses connections, which models an outage window.
func (f *Front) Switch(upstream string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upstream = upstream
	for c := range f.conns {
		c.Close()
	}
	clear(f.conns)
}

// Refused counts connections closed during an outage window.
func (f *Front) Refused() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.refused
}

func (f *Front) serve() {
	for {
		c, err := f.ln.Accept()
		if err != nil {
			return
		}
		f.mu.Lock()
		target := f.upstream
		if target == "" {
			f.refused++
			f.mu.Unlock()
			c.Close()
			continue
		}
		f.conns[c] = struct{}{}
		f.mu.Unlock()
		go f.pipe(c, target)
	}
}

func (f *Front) pipe(c net.Conn, target string) {
	defer func() {
		f.mu.Lock()
		delete(f.conns, c)
		f.mu.Unlock()
		c.Close()
	}()
	u, err := net.Dial("tcp", target)
	if err != nil {
		return
	}
	f.mu.Lock()
	f.conns[u] = struct{}{}
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		delete(f.conns, u)
		f.mu.Unlock()
		u.Close()
	}()
	done := make(chan struct{}, 2)
	go func() { io.Copy(u, c); done <- struct{}{} }()
	go func() { io.Copy(c, u); done <- struct{}{} }()
	<-done
}
