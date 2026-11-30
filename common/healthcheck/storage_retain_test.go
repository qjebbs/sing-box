package healthcheck

import (
	"testing"
	"time"

	"github.com/sagernet/sing-box/option"
	"github.com/sagernet/sing/common/json/badoption"
)

func newConfigurable(options *option.HealthCheckOptions) *HealthCheck {
	return &HealthCheck{
		options: options,
		Storage: NewStorages(windowStorageOptions(time.Duration(options.Interval), 0)),
	}
}

func TestWindowFollowsTheInterval(t *testing.T) {
	t.Parallel()
	// The window is a span of time, and the count of checks follows from the interval: twenty
	// minutes at every spacing the span can hold, and never so few that a median and a jitter
	// cannot be taken from them.
	cases := []struct {
		interval time.Duration
		window   uint
	}{
		{10 * time.Second, 120},
		{13 * time.Second, 93}, // rounded up, so the window still covers the span
		{time.Minute, 20},
		{2 * time.Minute, 10},
		{3 * time.Minute, 8}, // 6.7 checks would be too few
		{5 * time.Minute, 8},
		{30 * time.Minute, 8},
	}
	for _, each := range cases {
		if got := windowChecksOf(each.interval); got != each.window {
			t.Fatalf("interval %v: want %d checks, got %d", each.interval, each.window, got)
		}
	}
	if got := windowChecksOf(0); got != minWindowChecks {
		t.Fatalf("want the fewest checks without an interval, got %d", got)
	}
}

func TestConfigureHistoryKeepsTheWindow(t *testing.T) {
	t.Parallel()
	// Only the checks behind the window are configurable. Asking for extras must keep the
	// window the interval gives, and asking for none must leave the history at the window.
	check := newConfigurable(&option.HealthCheckOptions{Interval: badoption.Duration(2 * time.Minute)})
	applied := check.ConfigureHistory(30)
	if applied.Window != 10 || applied.Retained != 40 {
		t.Fatalf("want ten checks read and forty kept, got %v", applied)
	}
	applied = check.ConfigureHistory(0)
	if applied.Window != 10 || applied.Retained != 10 {
		t.Fatalf("want the window alone, got %v", applied)
	}
}

func TestConfigureHistoryKeepsTheCollectedChecks(t *testing.T) {
	t.Parallel()
	// Widening the history for a report must not need a restart and must not lose what was
	// already collected.
	check := newConfigurable(&option.HealthCheckOptions{Interval: badoption.Duration(2 * time.Minute)})
	for i := 0; i < 10; i++ {
		check.Storage.Put("node", RTT(100+i))
	}
	if got := check.Storage.Stats("node").All; got != 10 {
		t.Fatalf("want the window of ten checks, got %d", got)
	}
	applied := check.ConfigureHistory(20)
	if applied.Window != 10 || applied.Retained != 30 {
		t.Fatalf("want ten checks read out of thirty kept, got %v", applied)
	}
	// the window keeps its own bound: it describes the node now, and nothing about the kept
	// history changes that
	if applied.Validity != 11*2*time.Minute {
		t.Fatalf("the window moved with the history: %v", applied.Validity)
	}
	if got := check.Storage.Stats("node").All; got != 10 {
		t.Fatalf("the statistics still read %d checks", got)
	}
}

func TestConfigureHistoryLeavesRoomForTheSpacing(t *testing.T) {
	t.Parallel()
	// The age bound of the history is a staleness guard, not a second size: the ring
	// decides how many checks are kept. It has to leave room for rounds that run longer
	// than the interval, or asking for N checks would quietly deliver fewer.
	check := newConfigurable(&option.HealthCheckOptions{Interval: badoption.Duration(2 * time.Minute)})
	applied := check.ConfigureHistory(20)
	if applied.Window != 10 || applied.Retained != 30 {
		t.Fatalf("want ten checks read and thirty kept, got %v", applied)
	}
	span := time.Duration(applied.Retained) * 2 * time.Minute
	if applied.Retention < 2*span {
		t.Fatalf("the history would drop checks before its capacity: bound %v for a span of %v",
			applied.Retention, span)
	}
}
