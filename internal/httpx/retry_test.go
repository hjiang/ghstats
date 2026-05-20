package httpx_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hjiang/ghstats/internal/httpx"
)

// recordingSleep replaces time.Sleep in tests. It captures every
// requested duration without actually blocking.
type recordingSleep struct {
	calls []time.Duration
}

func (r *recordingSleep) Sleep(d time.Duration) { r.calls = append(r.calls, d) }

func TestRetry_429WithRetryAfter(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("Retry-After", "2")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	}))
	t.Cleanup(srv.Close)

	rec := &recordingSleep{}
	c := &http.Client{Transport: &httpx.RetryTransport{
		Base:       http.DefaultTransport,
		MaxRetries: 3,
		Sleep:      rec.Sleep,
	}}

	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if n.Load() != 2 {
		t.Fatalf("server hit %d times, want 2", n.Load())
	}
	if len(rec.calls) != 1 || rec.calls[0] != 2*time.Second {
		t.Fatalf("sleep calls = %v, want [2s]", rec.calls)
	}
}

func TestRetry_403WithRateLimitReset(t *testing.T) {
	t.Parallel()
	resetAt := time.Now().Add(3 * time.Second).Unix()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 1 {
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(resetAt, 10))
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	rec := &recordingSleep{}
	c := &http.Client{Transport: &httpx.RetryTransport{
		Base: http.DefaultTransport, MaxRetries: 3, Sleep: rec.Sleep,
	}}

	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if len(rec.calls) != 1 {
		t.Fatalf("sleep calls = %d, want 1", len(rec.calls))
	}
	// Allowing some slack — should be within a second or two of the reset.
	if rec.calls[0] < 2*time.Second || rec.calls[0] > 5*time.Second {
		t.Fatalf("sleep = %v, want roughly 3s", rec.calls[0])
	}
}

func TestRetry_500UsesExponentialBackoff(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) < 3 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	rec := &recordingSleep{}
	c := &http.Client{Transport: &httpx.RetryTransport{
		Base: http.DefaultTransport, MaxRetries: 3, Sleep: rec.Sleep, BaseDelay: 100 * time.Millisecond,
	}}

	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if len(rec.calls) != 2 {
		t.Fatalf("sleep calls = %v, want 2", rec.calls)
	}
	// Expect 100ms then 200ms.
	if rec.calls[0] != 100*time.Millisecond || rec.calls[1] != 200*time.Millisecond {
		t.Fatalf("sleeps = %v, want [100ms 200ms]", rec.calls)
	}
}

func TestRetry_GivesUpAfterMaxRetries(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)

	rec := &recordingSleep{}
	c := &http.Client{Transport: &httpx.RetryTransport{
		Base: http.DefaultTransport, MaxRetries: 2, Sleep: rec.Sleep, BaseDelay: time.Millisecond,
	}}

	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 to be surfaced after exhausting retries, got %d", resp.StatusCode)
	}
	if n.Load() != 3 { // 1 initial + 2 retries
		t.Fatalf("server hit %d times, want 3", n.Load())
	}
}

func TestRetry_2xxNeverRetries(t *testing.T) {
	t.Parallel()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	rec := &recordingSleep{}
	c := &http.Client{Transport: &httpx.RetryTransport{
		Base: http.DefaultTransport, MaxRetries: 5, Sleep: rec.Sleep,
	}}
	resp, err := c.Get(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if n.Load() != 1 {
		t.Fatalf("hit %d times, want 1", n.Load())
	}
	if len(rec.calls) != 0 {
		t.Fatalf("unexpected sleeps: %v", rec.calls)
	}
}
