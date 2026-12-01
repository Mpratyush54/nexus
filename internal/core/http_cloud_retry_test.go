package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func withFastCloudRetries(t *testing.T) {
	t.Helper()
	old := cloudRetryWaits
	cloudRetryWaits = []time.Duration{time.Millisecond, time.Millisecond}
	t.Cleanup(func() { cloudRetryWaits = old })
}

// A GET that hits the API mid-restart (502, then 503) succeeds on retry.
func TestHTTPCloudRetriesIdempotentReads(t *testing.T) {
	withFastCloudRetries(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			w.WriteHeader(http.StatusBadGateway)
		case 2:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer srv.Close()
	c := &HTTPCloud{BaseURL: srv.URL, Token: "t", Client: srv.Client()}
	out, err := c.Do(context.Background(), http.MethodGet, "/v1/agent", nil)
	if err != nil || string(out) != `{"ok":true}` || calls.Load() != 3 {
		t.Fatalf("out=%s err=%v calls=%d", out, err, calls.Load())
	}
}

// Writes are never repeated: the server may already have applied them.
func TestHTTPCloudDoesNotRetryWrites(t *testing.T) {
	withFastCloudRetries(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	c := &HTTPCloud{BaseURL: srv.URL, Token: "t", Client: srv.Client()}
	if _, err := c.Do(context.Background(), http.MethodPost, "/memory", []byte(`{}`)); err == nil {
		t.Fatal("want error")
	}
	if calls.Load() != 1 {
		t.Fatalf("POST sent %d times", calls.Load())
	}
}

// Client errors are final.
func TestHTTPCloudDoesNotRetry4xx(t *testing.T) {
	withFastCloudRetries(t)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	c := &HTTPCloud{BaseURL: srv.URL, Token: "t", Client: srv.Client()}
	if _, err := c.Do(context.Background(), http.MethodGet, "/x", nil); err == nil || calls.Load() != 1 {
		t.Fatalf("err=%v calls=%d", err, calls.Load())
	}
}
