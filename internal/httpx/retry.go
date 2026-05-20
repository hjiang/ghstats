// Package httpx provides HTTP transport middleware. The retrying
// transport handles GitHub's rate-limit responses uniformly for both
// the GraphQL and REST clients.
package httpx

import (
	"net/http"
	"strconv"
	"time"
)

// RetryTransport wraps a base http.RoundTripper with retry logic for
// GitHub's rate-limit and transient-error responses.
//
// Retry triggers (in priority order):
//   - 429 Too Many Requests
//   - 403 Forbidden with X-RateLimit-Remaining=0 (primary rate limit)
//   - 5xx Server Error
//
// Wait derivation:
//   - Retry-After header (seconds) — used when present
//   - X-RateLimit-Reset header (Unix seconds) — used on 403 RL
//   - Otherwise BaseDelay * 2^attempt, capped at MaxDelay
type RetryTransport struct {
	Base       http.RoundTripper
	MaxRetries int           // default 5
	BaseDelay  time.Duration // default 1s
	MaxDelay   time.Duration // default 60s
	Sleep      func(time.Duration)
}

func (r *RetryTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	max := r.MaxRetries
	if max == 0 {
		max = 5
	}
	base := r.BaseDelay
	if base == 0 {
		base = time.Second
	}
	maxDelay := r.MaxDelay
	if maxDelay == 0 {
		maxDelay = 60 * time.Second
	}
	sleep := r.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}

	var resp *http.Response
	var err error
	for attempt := 0; ; attempt++ {
		resp, err = r.Base.RoundTrip(req)
		if err != nil {
			// Transport-level failures aren't retried here — the
			// stdlib client already retries idempotent failures, and
			// retrying a connection failure usually doesn't help.
			return resp, err
		}
		if !shouldRetry(resp) || attempt >= max {
			return resp, nil
		}

		wait := retryAfter(resp)
		if wait <= 0 {
			wait = expBackoff(attempt, base, maxDelay)
		}
		// Drain and close so the connection can be reused.
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
		sleep(wait)
	}
}

func shouldRetry(resp *http.Response) bool {
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return true
	case resp.StatusCode == http.StatusForbidden && resp.Header.Get("X-RateLimit-Remaining") == "0":
		return true
	case resp.StatusCode >= 500 && resp.StatusCode <= 599:
		return true
	}
	return false
}

// retryAfter returns the wait duration derived from response headers,
// or 0 if neither header provides one. An extra second of slack is
// added to X-RateLimit-Reset waits so we never race the server.
func retryAfter(resp *http.Response) time.Duration {
	if v := resp.Header.Get("Retry-After"); v != "" {
		if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
			return time.Duration(secs) * time.Second
		}
	}
	if v := resp.Header.Get("X-RateLimit-Reset"); v != "" {
		if ts, err := strconv.ParseInt(v, 10, 64); err == nil {
			if until := time.Until(time.Unix(ts, 0)); until > 0 {
				return until + time.Second
			}
		}
	}
	return 0
}

func expBackoff(attempt int, base, max time.Duration) time.Duration {
	d := base << attempt
	if d <= 0 || d > max {
		return max
	}
	return d
}
