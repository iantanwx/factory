package github

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// blackhole is a TCP proxy to target. Stall makes every connection open at
// that moment go dead without a FIN or an RST: it stays open, and no byte
// passes either way. A connection dialed after Stall passes bytes.
type blackhole struct {
	ln     net.Listener
	mu     sync.Mutex
	open   []*atomic.Bool
	dialed atomic.Int32
}

func newBlackhole(t *testing.T, target string) *blackhole {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &blackhole{ln: ln}
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			in, err := ln.Accept()
			if err != nil {
				return
			}
			out, err := net.Dial("tcp", target)
			if err != nil {
				_ = in.Close()
				continue
			}
			b.dialed.Add(1)
			dead := &atomic.Bool{}
			b.mu.Lock()
			b.open = append(b.open, dead)
			b.mu.Unlock()
			t.Cleanup(func() { _ = in.Close(); _ = out.Close() })
			go pipe(out, in, dead)
			go pipe(in, out, dead)
		}
	}()
	return b
}

// pipe copies src to dst until dead is set, then drops every byte.
func pipe(dst io.Writer, src io.Reader, dead *atomic.Bool) {
	buf := make([]byte, 32<<10)
	for {
		n, err := src.Read(buf)
		if n > 0 && !dead.Load() {
			if _, werr := dst.Write(buf[:n]); werr != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}

func (b *blackhole) Stall() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, d := range b.open {
		d.Store(true)
	}
}

// F-79: the router drops the server's one HTTP/2 connection to GitHub with
// no FIN or RST. Reads on it time out. Within one RequestTimeout a read must
// dial a new connection and succeed, and never wait for the kernel to kill
// the dead one some 10 to 15 minutes later.
func TestADeadHTTP2ConnectionStopsServingWithinOneRequestTimeout(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"ok":true}`)
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	t.Cleanup(srv.Close)
	proxy := newBlackhole(t, srv.Listener.Addr().String())

	// The production client, with one change: its transport trusts the test
	// certificate. Every other setting of defaultHTTP stays.
	hc := *defaultHTTP
	tr, _ := hc.Transport.(*http.Transport)
	if tr == nil {
		tr = http.DefaultTransport.(*http.Transport)
	}
	tr = tr.Clone()
	tr.TLSClientConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	hc.Transport = tr
	t.Cleanup(tr.CloseIdleConnections)

	cl := &Client{Base: "https://" + proxy.ln.Addr().String(), HTTP: &hc, Cooldown: NewCooldown(time.Now),
		Timeout: 500 * time.Millisecond, Sleep: func(context.Context, time.Duration) error { return nil }}
	get := func() (int, error) {
		var out map[string]bool
		res, err := cl.Do(context.Background(), Call{Method: http.MethodGet, Path: "/repos/o/r/pulls"}, &out)
		if res == nil {
			return 0, err
		}
		return res.Status, err
	}

	if _, err := get(); err != nil {
		t.Fatalf("first read = %v, want success", err)
	}
	direct, err := hc.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_ = direct.Body.Close()
	if direct.ProtoMajor != 2 {
		t.Fatalf("fake GitHub answered with HTTP/%d, want HTTP/2", direct.ProtoMajor)
	}

	proxy.Stall()
	begin := time.Now()
	var last error
	for time.Since(begin) < RequestTimeout {
		if _, last = get(); last == nil {
			break
		}
	}
	if last != nil {
		t.Fatalf("reads still fail %s after the connection died, on %d connections: %v; want a new connection",
			RequestTimeout, proxy.dialed.Load(), last)
	}
	if proxy.dialed.Load() < 2 {
		t.Fatalf("client dialed %d connections, want a new one after the dead one", proxy.dialed.Load())
	}
}
