package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestHTTPServerTimeouts(t *testing.T) {
	s := newHTTPServer(":0", http.NewServeMux())
	if s.ReadHeaderTimeout != 10*time.Second || s.ReadTimeout != 2*time.Minute {
		t.Fatalf("timeouts: header=%s read=%s", s.ReadHeaderTimeout, s.ReadTimeout)
	}
	// A WriteTimeout would cut long MCP tool calls and /ws mid-response.
	if s.WriteTimeout != 0 {
		t.Fatalf("WriteTimeout must be 0, got %s", s.WriteTimeout)
	}
	// Idle keep-alives must outlive the proxies' (Cloudflare reuses origin
	// connections for up to 900s), or reused connections race a close.
	if s.IdleTimeout <= 15*time.Minute {
		t.Fatalf("IdleTimeout %s must exceed Cloudflare's 900s origin keep-alive", s.IdleTimeout)
	}
	if s.MaxHeaderBytes == 0 {
		t.Fatal("MaxHeaderBytes must be set")
	}
}

// A request in flight when SIGTERM arrives finishes, and serveGracefully
// returns only after it did.
func TestServeGracefullyDrainsInFlight(t *testing.T) {
	draining.Store(false)
	t.Cleanup(func() { draining.Store(false) })
	started := make(chan struct{})
	release := make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("/slow", func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		_, _ = io.WriteString(w, "done")
	})
	srv := newHTTPServer("127.0.0.1:0", mux)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() {
		served <- serveGracefully(ctx, srv, ln, shutdownConfig{drainDelay: 50 * time.Millisecond, timeout: 5 * time.Second}, nil)
	}()

	type result struct {
		body string
		err  error
	}
	got := make(chan result, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/slow")
		if err != nil {
			got <- result{err: err}
			return
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		got <- result{string(b), err}
	}()
	<-started
	cancel() // SIGTERM
	time.Sleep(200 * time.Millisecond)
	if !draining.Load() {
		t.Fatal("draining flag not set after cancel")
	}
	select {
	case err := <-served:
		t.Fatalf("serveGracefully returned (%v) while a request was still in flight", err)
	default:
	}
	close(release)
	r := <-got
	if r.err != nil || r.body != "done" {
		t.Fatalf("in-flight request: body=%q err=%v", r.body, r.err)
	}
	select {
	case err := <-served:
		if err != nil {
			t.Fatalf("serveGracefully: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("serveGracefully did not return after the request finished")
	}
	// The listener is closed: new connections are refused.
	if c, err := net.DialTimeout("tcp", ln.Addr().String(), time.Second); err == nil {
		c.Close()
		t.Fatal("listener still accepting after shutdown")
	}
}

type fakePinger struct{ err error }

func (f fakePinger) Ping(context.Context) error { return f.err }

func TestReadinessCheck(t *testing.T) {
	draining.Store(false)
	t.Cleanup(func() { draining.Store(false) })
	if state, err := readinessCheck(context.Background(), fakePinger{}); err != nil || state != "ok" {
		t.Fatalf("healthy db: state=%q err=%v", state, err)
	}
	if state, err := readinessCheck(context.Background(), fakePinger{err: errors.New("down")}); err == nil || state != "database unreachable" {
		t.Fatalf("down db: state=%q err=%v", state, err)
	}
	if _, err := readinessCheck(context.Background(), nil); err != nil {
		t.Fatalf("no db configured must not fail readiness: %v", err)
	}
	draining.Store(true)
	if state, err := readinessCheck(context.Background(), fakePinger{}); err == nil || state != "draining" {
		t.Fatalf("draining: state=%q err=%v", state, err)
	}
}

func TestDurationEnv(t *testing.T) {
	t.Setenv("X_DUR", "3")
	if d := durationEnv("X_DUR", time.Second); d != 3*time.Second {
		t.Fatalf("plain seconds: %s", d)
	}
	t.Setenv("X_DUR", "250ms")
	if d := durationEnv("X_DUR", time.Second); d != 250*time.Millisecond {
		t.Fatalf("duration: %s", d)
	}
	t.Setenv("X_DUR", "junk")
	if d := durationEnv("X_DUR", time.Second); d != time.Second {
		t.Fatalf("fallback: %s", d)
	}
}
