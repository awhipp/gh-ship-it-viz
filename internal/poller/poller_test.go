package poller

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/awhipp/gh-ship-it-viz/internal/ghrunner"
	"github.com/awhipp/gh-ship-it-viz/internal/snapshot"
)

// searchJSON is the recorded search output shared with the discovery tests.
var searchJSON = func() string {
	body, err := os.ReadFile(filepath.Join("..", "discovery", "testdata", "search_poll.json"))
	if err != nil {
		panic(err)
	}
	return string(body)
}()

// fakeClock is a fake Now and Wait. Each Wait advances it and stops Run after stopAfter waits.
type fakeClock struct {
	now       time.Time
	waits     []time.Duration
	stopAfter int
	cancel    context.CancelFunc
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Wait(ctx context.Context, d time.Duration) bool {
	c.waits = append(c.waits, d)
	c.now = c.now.Add(d)
	if len(c.waits) == c.stopAfter {
		c.cancel()
	}
	return ctx.Err() == nil
}

// fakeRunner answers the owners call with a fixed org list and the search calls with searchOut.
// The owners call advances the clock by cost, which models a slow poll.
type fakeRunner struct {
	clock     *fakeClock
	cost      time.Duration
	searchErr error
	inFlight  atomic.Int32
	maxFlight atomic.Int32
}

func (f *fakeRunner) Run(_ context.Context, args ...string) (ghrunner.Result, error) {
	n := f.inFlight.Add(1)
	defer f.inFlight.Add(-1)
	for {
		m := f.maxFlight.Load()
		if n <= m || f.maxFlight.CompareAndSwap(m, n) {
			break
		}
	}

	if args[0] == "api" {
		if f.clock != nil {
			f.clock.now = f.clock.now.Add(f.cost)
		}
		return ghrunner.Result{Stdout: []byte("acme\n")}, nil
	}
	if f.searchErr != nil {
		return ghrunner.Result{}, f.searchErr
	}
	return ghrunner.Result{Stdout: []byte(searchJSON)}, nil
}

var t0 = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func TestPollPublishesSnapshot(t *testing.T) {
	clk := &fakeClock{now: t0}
	p := New(Config{Runner: &fakeRunner{}, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})

	p.poll(context.Background())

	got := p.Snapshot()
	if got.State != snapshot.StateReady {
		t.Errorf("state = %q, want %q", got.State, snapshot.StateReady)
	}
	if want := []string{"octocat", "acme"}; !reflect.DeepEqual(got.Owners, want) {
		t.Errorf("owners = %q, want %q", got.Owners, want)
	}
	if want := []string{"acme/api", "octocat/tools"}; !reflect.DeepEqual(got.Repositories, want) {
		t.Errorf("repositories = %q, want %q", got.Repositories, want)
	}
	wantFlows := []snapshot.Flow{{Repository: "acme/api", Slug: "flow-a"}, {Repository: "octocat/tools", Slug: "flow-b"}}
	if !reflect.DeepEqual(got.Flows, wantFlows) {
		t.Errorf("flows = %v, want %v", got.Flows, wantFlows)
	}
	if got.IntervalSeconds != 60 {
		t.Errorf("intervalSeconds = %d, want 60", got.IntervalSeconds)
	}
	if got.PollCompletedAt == nil || !got.PollCompletedAt.Equal(t0) {
		t.Errorf("pollCompletedAt = %v, want %v", got.PollCompletedAt, t0)
	}
	if got.Banner != "" {
		t.Errorf("banner = %q, want empty", got.Banner)
	}
}

func TestDiscoveryFailureKeepsPreviousSnapshot(t *testing.T) {
	r := &fakeRunner{}
	p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second})
	p.poll(context.Background())
	before := p.Snapshot()

	r.searchErr = errors.New("rate exceeded")
	p.poll(context.Background())

	got := p.Snapshot()
	if got.State != snapshot.StateReady || !reflect.DeepEqual(got.Flows, before.Flows) {
		t.Errorf("snapshot changed on failure: state %q, flows %v", got.State, got.Flows)
	}
	if !strings.Contains(got.Banner, "rate exceeded") {
		t.Errorf("banner = %q, want the error text", got.Banner)
	}

	r.searchErr = nil
	p.poll(context.Background())
	if got := p.Snapshot(); got.Banner != "" {
		t.Errorf("banner = %q after recovery, want empty", got.Banner)
	}
}

func TestFirstPollFailureStaysPending(t *testing.T) {
	p := New(Config{Runner: &fakeRunner{searchErr: errors.New("offline")}, Login: "octocat", Interval: 60 * time.Second})

	p.poll(context.Background())

	got := p.Snapshot()
	if got.State != snapshot.StatePending {
		t.Errorf("state = %q, want %q", got.State, snapshot.StatePending)
	}
	if !strings.Contains(got.Banner, "offline") {
		t.Errorf("banner = %q, want the error text", got.Banner)
	}
}

func TestRunStartsNextPollOneIntervalAfterStartOrImmediately(t *testing.T) {
	tests := []struct {
		name      string
		cost      time.Duration
		wantWaits []time.Duration
	}{
		{"fast poll waits the rest of the interval", 10 * time.Second, []time.Duration{50 * time.Second, 50 * time.Second}},
		{"overrunning poll starts the next at once", 90 * time.Second, []time.Duration{0, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			clk := &fakeClock{now: t0, stopAfter: 2, cancel: cancel}
			r := &fakeRunner{clock: clk, cost: tt.cost}
			p := New(Config{Runner: r, Login: "octocat", Interval: 60 * time.Second, Now: clk.Now, Wait: clk.Wait})

			p.Run(ctx)

			if !reflect.DeepEqual(clk.waits, tt.wantWaits) {
				t.Errorf("waits = %v, want %v", clk.waits, tt.wantWaits)
			}
			if p.Snapshot().NextPollAt == nil {
				t.Errorf("nextPollAt not set after a poll")
			}
			if n := r.maxFlight.Load(); n != 1 {
				t.Errorf("max concurrent gh calls = %d, want 1 (polls must not overlap)", n)
			}
		})
	}
}
