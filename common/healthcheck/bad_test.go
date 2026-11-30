package healthcheck

import (
	"math"
	"testing"
	"time"
)

// testPrior is T_PRIOR / Δ at the two minutes the prior was written for: ten clean checks.
// The tests that read how a check is weighed use it so the arithmetic stays in whole checks;
// how the prior follows the interval is TestPriorIsADuration.
const testPrior = 10

func TestBadStartsFromAPrior(t *testing.T) {
	t.Parallel()
	// The first check is folded into ten clean ones: a cold node is one nobody has seen
	// fall short, not one that fell short on every check it ever had.
	at := time.Now()
	var bad longRunBad
	bad.observe(at, false, testPrior)
	estimate, _ := bad.estimate()
	if estimate.Sum != 0 || estimate.Weight != testPrior+1 || estimate.Square != testPrior+1 {
		t.Fatalf("want ten clean checks and one observed, got %+v", estimate)
	}
	if rate := estimate.Rate(); rate != 0 {
		t.Fatalf("want a clean start, got %v", rate)
	}

	// The first check being bad is one bad against the ten clean ones: 1/11, not 1.
	var first longRunBad
	first.observe(at, true, testPrior)
	firstEstimate, _ := first.estimate()
	if rate := firstEstimate.Rate(); math.Abs(rate-1.0/(testPrior+1)) > 1e-12 {
		t.Fatalf("want the first bad check to read %v, got %v", 1.0/(testPrior+1), rate)
	}
}

func TestBadWeighsChecksByAge(t *testing.T) {
	t.Parallel()
	// One bad check τ_B after a clean one: the bad check keeps exp(-1) of its weight, and
	// the clean check and the prior keep the same fraction. Q decays with the square of that
	// weight, which is what the error of the share needs.
	at := time.Now()
	var bad longRunBad
	bad.observe(at, false, testPrior)
	bad.observe(at.Add(badTimeConstant), true, testPrior)
	estimate, _ := bad.estimate()
	decay := math.Exp(-1)
	wantWeight := decay*(testPrior+1) + 1
	wantSum := 1.0
	wantSquare := decay*decay*(testPrior+1) + 1
	if math.Abs(estimate.Weight-wantWeight) > 1e-9 ||
		math.Abs(estimate.Sum-wantSum) > 1e-9 ||
		math.Abs(estimate.Square-wantSquare) > 1e-9 {
		t.Fatalf("want sum %v weight %v square %v, got %+v", wantSum, wantWeight, wantSquare, estimate)
	}
	wantRate := wantSum / wantWeight
	if rate := estimate.Rate(); math.Abs(rate-wantRate) > 1e-9 {
		t.Fatalf("want rate %v, got %v", wantRate, rate)
	}
	wantError := math.Sqrt(wantRate * (1 - wantRate) * wantSquare / (wantWeight * wantWeight))
	if err := estimate.StandardError(); math.Abs(err-wantError) > 1e-9 {
		t.Fatalf("want error %v, got %v", wantError, err)
	}
}

func TestBadRestore(t *testing.T) {
	t.Parallel()
	at := time.Now().Add(-time.Minute)
	estimate := ShareEstimate{Sum: 3, Weight: 12, Square: 12}
	var bad longRunBad
	if !bad.restore(estimate, at) {
		t.Fatal("want a state observe could have produced to restore")
	}
	if got, gotAt := bad.estimate(); got != estimate || !gotAt.Equal(at) {
		t.Fatalf("want %+v at %v, got %+v at %v", estimate, at, got, gotAt)
	}
	if bad.restore(estimate, at) {
		t.Fatal("want the same record read twice to be nothing")
	}
	for _, invalid := range []ShareEstimate{
		{Sum: 2, Weight: 1, Square: 1},
		{Sum: 0, Weight: 1, Square: 2},
		{Sum: 0, Weight: 0, Square: 1},
	} {
		var other longRunBad
		if other.restore(invalid, at) {
			t.Fatalf("want an invalid estimate %+v rejected", invalid)
		}
	}
	var future longRunBad
	if future.restore(estimate, time.Now().Add(time.Hour)) {
		t.Fatal("want a state from the future rejected")
	}
}

func TestShareEstimateMatchesTheEqualWeightBinomial(t *testing.T) {
	t.Parallel()
	// With ten equal weights, Q/W² is 1/10 and the weighted error is the binomial one.
	estimate := ShareEstimate{Sum: 2, Weight: 10, Square: 10}
	want := math.Sqrt(0.2 * 0.8 / 10)
	if got := estimate.StandardError(); math.Abs(got-want) > 1e-12 {
		t.Fatalf("want %v, got %v", want, got)
	}
}

func TestStateCarriesBad(t *testing.T) {
	t.Parallel()
	// The floor is 100 and the second check is 300, so it is bad: over twice the floor the
	// node had when it arrived. The state has to carry B, W and Q, not only their ratio.
	s := NewStorage(StorageOptions{Sampling: 10, Validity: time.Hour})
	s.Put(100)
	s.Put(300)
	state, loaded := s.State(time.Now())
	if !loaded || state.BadLongAt.IsZero() {
		t.Fatal("want the BAD estimate kept")
	}
	if state.BadLongWeight == 0 || state.BadLongSum == 0 || state.BadLongSquare == 0 {
		t.Fatalf("want B, W and Q kept, got %+v", state)
	}

	restarted := NewStorage(StorageOptions{Sampling: 10, Validity: time.Hour})
	if !restarted.restoreState(state, time.Now()) {
		t.Fatal("want the state restored")
	}
	before := s.Stats().BadLong
	after := restarted.Stats().BadLong
	if math.Abs(after.Rate()-before.Rate()) > 1e-9 ||
		math.Abs(after.Weight-before.Weight) > 1e-9 ||
		math.Abs(after.Square-before.Square) > 1e-9 {
		t.Fatalf("want %+v restored, got %+v", before, after)
	}
}

func TestStatsBadRateReadsTheLongRun(t *testing.T) {
	t.Parallel()
	// The window no longer carries a bad count of its own: a statistics with no long-run
	// record reads no bad checks, however many checks the window holds.
	if rate := (Stats{All: 10}).BadRate(); rate != 0 {
		t.Fatalf("want no bad share without a record, got %v", rate)
	}
	stats := Stats{BadLong: ShareEstimate{Sum: 1, Weight: 10, Square: 10}}
	if rate := stats.BadRate(); math.Abs(rate-0.1) > 1e-12 {
		t.Fatalf("want the long-run share 0.1, got %v", rate)
	}
	wantError := math.Sqrt(0.1 * 0.9 / 10)
	if err := stats.BadStandardError(); math.Abs(err-wantError) > 1e-12 {
		t.Fatalf("want the long-run error %v, got %v", wantError, err)
	}
}

func TestPriorIsADuration(t *testing.T) {
	t.Parallel()
	// The prior is a span of clean checks rather than ten of them. It is a lump of weight
	// that decays with everything else, so what it sets is the warm-up: how long an estimate
	// stays pulled towards clean before the checks outweigh it. Counted in checks, that
	// warm-up grows with the interval; as a span it is the same at any spacing.
	if got := priorOf(2 * time.Minute); got != 10 {
		t.Fatalf("want ten clean checks at two minutes, got %v", got)
	}
	if got := priorOf(0); got != 1 {
		t.Fatalf("want an unknown interval to stand for one check, got %v", got)
	}

	base := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	const elapsed = 30 * time.Minute
	warmUp := func(prior func(time.Duration) float64) []float64 {
		var rates []float64
		for _, interval := range []time.Duration{time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute} {
			var bad longRunBad
			for at := base; at.Sub(base) < elapsed; at = at.Add(interval) {
				bad.observe(at, true, prior(interval))
			}
			estimate, _ := bad.estimate()
			rates = append(rates, estimate.Rate())
		}
		return rates
	}

	// A node that falls short on every check reads the same way at every interval: the same
	// span of clean history is left behind, whatever the spacing was.
	spanned := warmUp(priorOf)
	for _, rate := range spanned {
		if math.Abs(rate-spanned[0]) > 5e-2 {
			t.Fatalf("want one warm-up at every interval, got %v", spanned)
		}
	}

	// Ten checks are a span only at two minutes: at a long interval they keep the estimate
	// pulled towards clean for much longer, so the same node would read far lower.
	counted := warmUp(func(time.Duration) float64 { return 10 })
	if counted[len(counted)-1] > counted[0]/2 {
		t.Fatalf("want ten checks to hold the estimate down much longer at a long interval, got %v", counted)
	}
}
