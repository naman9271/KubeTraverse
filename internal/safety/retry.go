package safety

import (
	"context"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"time"
)

type Backoff struct {
	Attempts int
	Base     time.Duration
	Max      time.Duration
}

func DefaultBackoff() Backoff {
	return Backoff{Attempts: 3, Base: 250 * time.Millisecond, Max: 5 * time.Second}
}

func temporary(code int) bool {
	return code == http.StatusTooManyRequests || code == http.StatusBadGateway || code == http.StatusServiceUnavailable || code == http.StatusGatewayTimeout
}

func (b Backoff) delay(attempt int, resp *http.Response) time.Duration {
	wait := min(b.Base<<attempt, b.Max)
	if wait > 0 {
		wait = wait/2 + rand.N(wait/2+1)
	}
	if seconds, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && seconds >= 0 {
		wait = max(wait, time.Duration(seconds)*time.Second)
	}
	return wait
}

func (b Backoff) do(ctx context.Context, send func() (*http.Response, error), onRetry func()) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		resp, err := send()
		if err != nil || !temporary(resp.StatusCode) || attempt+1 >= b.Attempts {
			return resp, err
		}
		wait := b.delay(attempt, resp)
		if deadline, ok := ctx.Deadline(); ok && time.Now().Add(wait).After(deadline) {
			return resp, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
		onRetry()
	}
}
