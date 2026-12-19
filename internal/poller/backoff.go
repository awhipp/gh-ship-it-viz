package poller

import (
	"context"
	"encoding/json"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
)

// maxBackoff caps the doubled wait after consecutive rate-limit errors.
const maxBackoff = 15 * time.Minute

// isRateLimit reports whether a gh failure is a GitHub rate limit.
func isRateLimit(err error) bool {
	return ghrunner.IsRateLimitError(err)
}

func bannerKind(err error) string {
	if isRateLimit(err) {
		return snapshot.BannerRateLimit
	}
	return ""
}

type rateLimitResponse struct {
	Resources map[string]struct {
		Remaining int   `json:"remaining"`
		Reset     int64 `json:"reset"`
	} `json:"resources"`
}

// latestExhaustedReset returns the latest reset time among resources with no requests remaining.
func latestExhaustedReset(body []byte) (time.Time, bool, error) {
	var rl rateLimitResponse
	if err := json.Unmarshal(body, &rl); err != nil {
		return time.Time{}, false, err
	}
	var latest int64
	found := false
	for _, r := range rl.Resources {
		if r.Remaining == 0 && (!found || r.Reset > latest) {
			latest, found = r.Reset, true
		}
	}
	return time.Unix(latest, 0), found, nil
}

// doubledWait doubles the interval once per consecutive rate-limit error, capped at maxBackoff.
func doubledWait(interval time.Duration, streak int) time.Duration {
	d := interval
	for i := 0; i < streak; i++ {
		d *= 2
		if d >= maxBackoff {
			return maxBackoff
		}
	}
	return d
}

// closeGateLocked counts one more consecutive rate-limit error and closes the shared gate for the
// doubled wait. It runs in the same critical section that observes the error, so no read can start
// between the error and the gate closing. Caller holds mu.
func (p *Poller) closeGateLocked() {
	p.rateLimitStreak++
	p.setRetryLocked(p.cfg.Now().Add(doubledWait(p.cfg.Interval, p.rateLimitStreak)))
}

// setRetryLocked sets the time the shared gate reopens and publishes it as the next poll time.
// Caller holds mu.
func (p *Poller) setRetryLocked(at time.Time) {
	p.retryAt = at
	p.snap.NextPollAt = &at
	p.bumpAndNotifyLocked()
}

// nextAfterRateLimit replaces the doubled wait with the rate-limit reset when GitHub reports an
// exhausted resource. The gate stays closed on the doubled wait while the status call runs. A
// failed rate_limit call keeps the doubled wait.
func (p *Poller) nextAfterRateLimit(ctx context.Context) {
	out, err := p.cfg.Runner.Run(ctx, "api", "rate_limit")
	if err != nil || out.ExitCode != 0 {
		return
	}
	reset, ok, perr := latestExhaustedReset(out.Stdout)
	if perr != nil || !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.setRetryLocked(reset.Add(time.Second))
}
