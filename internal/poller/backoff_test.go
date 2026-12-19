package poller

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
)

func TestIsRateLimit(t *testing.T) {
	wrappedLimit := fmt.Errorf("gh api graphql: %w", &ghrunner.GraphQLErrors{
		Errors: []ghrunner.GraphQLError{{Type: "RATE_LIMITED", Message: "quota exceeded"}},
	})
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"nil error", nil, false},
		{"wrapped GraphQL RATE_LIMITED", wrappedLimit, true},
		{"rate limit text", errors.New("gh api graphql: API rate limit exceeded"), true},
		{"rate limit text in any case", errors.New("gh api graphql: API RATE LIMIT exceeded"), true},
		{"rate_limited text", errors.New("gh api graphql: rate_limited"), true},
		{"abuse text", errors.New("gh api graphql: abuse detection triggered"), true},
		{"HTTP 403", errors.New("gh api graphql: HTTP 403: Resource protected by SSO"), true},
		{"HTTP 429", errors.New("gh api graphql: HTTP 429"), true},
		{"HTTP 404 is not a rate limit", errors.New("gh api graphql: HTTP 404"), false},
		{"403 without HTTP prefix is not a rate limit", errors.New("gh api graphql: 403 not found"), false},
		{"unrelated failure", errors.New("timeout reading issues"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isRateLimit(tt.err); got != tt.want {
				t.Errorf("isRateLimit(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

func TestLatestExhaustedReset(t *testing.T) {
	t.Run("no exhausted resource", func(t *testing.T) {
		_, ok, err := latestExhaustedReset([]byte(`{"resources":{"core":{"remaining":5,"reset":100}}}`))
		if err != nil || ok {
			t.Errorf("got ok=%v err=%v, want ok=false err=nil", ok, err)
		}
	})
	t.Run("latest exhausted reset wins", func(t *testing.T) {
		body := `{"resources":{"core":{"remaining":0,"reset":100},"search":{"remaining":0,"reset":300},"graphql":{"remaining":0,"reset":200}}}`
		got, ok, err := latestExhaustedReset([]byte(body))
		if err != nil || !ok || !got.Equal(time.Unix(300, 0)) {
			t.Errorf("got %v ok=%v err=%v, want %v", got, ok, err, time.Unix(300, 0))
		}
	})
	t.Run("invalid JSON is an error", func(t *testing.T) {
		if _, _, err := latestExhaustedReset([]byte("acme")); err == nil {
			t.Error("err = nil, want decode error")
		}
	})
}

func TestRunBacksOffAfterRateLimit(t *testing.T) {
	rateLimited := errors.New("gh api graphql: API rate limit exceeded")
	exhausted := fmt.Sprintf(`{"resources":{"core":{"remaining":0,"reset":%d},"search":{"remaining":30,"reset":%d}}}`,
		t0.Add(10*time.Minute).Unix(), t0.Add(time.Minute).Unix())
	secondary := `{"resources":{"core":{"remaining":4000,"reset":0},"search":{"remaining":30,"reset":0}}}`

	tests := []struct {
		name         string
		limited      []bool
		rateLimit    string
		rateLimitErr bool
		wantWaits    []time.Duration
	}{
		{
			name:      "exhausted resource waits until its latest reset plus one second",
			limited:   []bool{true, false},
			rateLimit: exhausted,
			wantWaits: []time.Duration{10*time.Minute + time.Second, time.Minute},
		},
		{
			name:      "secondary limit doubles on each consecutive error",
			limited:   []bool{true, true, true, false},
			rateLimit: secondary,
			wantWaits: []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute, time.Minute},
		},
		{
			name:      "doubled wait caps at 15 minutes",
			limited:   []bool{true, true, true, true, true, false},
			rateLimit: secondary,
			wantWaits: []time.Duration{2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 15 * time.Minute, 15 * time.Minute, time.Minute},
		},
		{
			name:         "failed rate_limit call falls back to doubling",
			limited:      []bool{true, true, false},
			rateLimitErr: true,
			wantWaits:    []time.Duration{2 * time.Minute, 4 * time.Minute, time.Minute},
		},
		{
			name:      "clean poll restores the normal interval and resets the streak",
			limited:   []bool{true, false, true},
			rateLimit: secondary,
			wantWaits: []time.Duration{2 * time.Minute, time.Minute, 2 * time.Minute},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			clk := &fakeClock{now: t0, stopAfter: len(tt.limited), cancel: cancel}
			r := &fakeRunner{rateLimitJSON: tt.rateLimit, rateLimitFails: tt.rateLimitErr}
			setPoll := func(limited bool) {
				r.searchErr = nil
				if limited {
					r.searchErr = rateLimited
				}
			}
			setPoll(tt.limited[0])
			wait := func(ctx context.Context, d time.Duration) bool {
				ok := clk.Wait(ctx, d)
				if n := len(clk.waits); n < len(tt.limited) {
					setPoll(tt.limited[n])
				}
				return ok
			}
			p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: wait})
			_, unsub := p.Subscribe()
			defer unsub()

			p.Run(ctx)

			if !reflect.DeepEqual(clk.waits, tt.wantWaits) {
				t.Errorf("waits = %v, want %v", clk.waits, tt.wantWaits)
			}
		})
	}
}
