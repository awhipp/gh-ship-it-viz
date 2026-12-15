package poller

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
)

// maxBackoff caps the doubled wait after consecutive rate-limit errors.
const maxBackoff = 15 * time.Minute

// httpRateLimit matches the status gh prints for a 403 (including SSO blocks) or a 429.
var httpRateLimit = regexp.MustCompile(`HTTP (403|429)`)

// isRateLimit reports whether a gh failure is a GitHub rate limit.
func isRateLimit(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(strings.ToLower(msg), "rate limit") || httpRateLimit.MatchString(msg)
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

// nextAfterRateLimit counts one more consecutive rate-limit error and returns the retry time.
// A failed rate_limit call falls back to doubling.
func (p *Poller) nextAfterRateLimit(ctx context.Context) time.Time {
	p.mu.Lock()
	p.rateLimitStreak++
	streak := p.rateLimitStreak
	p.mu.Unlock()
	out, err := p.cfg.Runner.Run(ctx, "api", "rate_limit")
	if err == nil && out.ExitCode == 0 {
		if reset, ok, perr := latestExhaustedReset(out.Stdout); perr == nil && ok {
			return reset.Add(time.Second)
		}
	}
	return p.cfg.Now().Add(doubledWait(p.cfg.Interval, streak))
}
