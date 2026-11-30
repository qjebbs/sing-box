package healthcheck

import (
	"math"
	"time"
)

// ShareEstimate is a share estimated over a time horizon, with the sums it is computed from:
// the weighted number of hits, the weighted number of all checks, and the sum of the squared
// weights. Rate is the share, and StandardError is its binomial error; keeping the three sums
// is what lets both be taken over the same horizon without reducing it to an effective
// sample size.
//
// It is the value type of BAD, and of any other share whose error is read. A share that is
// only ever read as a point estimate can keep the first two sums and no error; see
// longRunShare.
type ShareEstimate struct {
	Sum    float64
	Weight float64
	Square float64
}

// Rate returns the share: the weighted hits over the weighted checks. It is zero when
// nothing has been observed.
func (e ShareEstimate) Rate() float64 {
	if e.Weight <= 0 {
		return 0
	}
	return math.Min(1, math.Max(0, e.Sum/e.Weight))
}

// StandardError returns the error of Rate: √( share × (1 − share) × Q / W² ). The ratio Q/W²
// is the design effect of the weighting: with equal weights it is 1/W, and with weights
// concentrated on a few checks it is larger, which is exactly the precision lost by
// remembering those checks and not the rest.
func (e ShareEstimate) StandardError() float64 {
	if e.Weight <= 0 {
		return 0
	}
	rate := e.Rate()
	return math.Sqrt(math.Max(0, rate*(1-rate)*e.Square/(e.Weight*e.Weight)))
}

// sharePriorTime is T_PRIOR of the docs: the clean history an estimate starts with, as a
// duration rather than a number of checks.
//
// The prior is a lump of weight that decays with everything else, so what it decides is the
// warm-up: how long an estimate stays pulled towards clean before the checks outweigh it,
// τ·ln(1 + prior·Δ/τ). Counted in checks, that warm-up depends on the interval — the horizon
// holds about τ/Δ checks, so ten of them hold an estimate down for about 18 minutes at a
// two-minute interval and for two hours at thirty. As a span, prior = T_PRIOR/Δ, the warm-up
// is τ·ln(1 + T_PRIOR/τ) at every spacing. It is also what "ten clean checks" meant at the
// two minutes it was written for.
const sharePriorTime = 20 * time.Minute

// priorOf returns T_PRIOR / Δ of the docs: the weight the prior holds when the checks are
// interval apart. An interval that is not known falls back to one check, which is the
// smallest evidence a prior can stand for.
func priorOf(interval time.Duration) float64 {
	if interval <= 0 {
		return 1
	}
	return float64(sharePriorTime) / float64(interval)
}

// longRunShare is a share estimated over a wall-clock horizon: the state every long-run
// estimate shares, whatever event it counts. It outlives the window, because a window can be
// clean by chance while the node has been falling short for an hour.
//
// It is weighted by wall-clock time rather than by check: the weight of a check is
// exp(-age/tau), which is the only weighting under which two stretches of time can be added.
// A check folds in as
//
//	decay = exp(-Δt / tau)
//	S'    = decay*S + hit
//	W'    = decay*W + 1
//	RATE  = S / W
//
// so a run of checks a few seconds apart moves the estimate by the time it covers, not by the
// number of checks in it. The rate of a node that has been failing for a minute is one minute
// of a tau-long memory, however many probes that minute held.
//
// It is not thread safe, like the storage that holds it.
type longRunShare struct {
	// sum is the weighted number of hits, and weight the weighted number of all checks,
	// including the prior; their ratio is the estimate. Keeping the two apart is what lets a
	// cold start carry the prior rather than start from one check.
	sum    float64
	weight float64
	// at is when the estimate was last brought forward. A zero at means nothing has been
	// observed yet and weight is still the prior alone.
	at time.Time
}

// observe folds one check in and returns the decay it applied. The decay is what an estimate
// that also keeps the square of the weights needs for its own sum, see longRunBad.
func (s *longRunShare) observe(at time.Time, hit bool, tau time.Duration, prior float64) float64 {
	if s.at.IsZero() {
		s.weight = prior
		s.at = at
	}
	decay := decayedWeight(at.Sub(s.at), tau)
	outcome := 0.0
	if hit {
		outcome = 1
	}
	s.sum = decay*s.sum + outcome
	s.weight = decay*s.weight + 1
	s.at = at
	return decay
}

// rate returns the share.
func (s *longRunShare) rate() float64 {
	if s.weight <= 0 {
		return 0
	}
	return s.sum / s.weight
}

// estimate returns the sums and the time they were brought forward to, which is the whole
// of the state: the next observe folds a check into them by decaying and adding. Nothing has
// been observed while at is zero, which is the state of a fresh estimate.
func (s *longRunShare) estimate() (sum float64, weight float64, at time.Time) {
	return s.sum, s.weight, s.at
}

// restore sets the estimate back to a stored one. It reports false when the state is not one
// observe could have produced: a weight without a time, a sum larger than the weight, or a
// time in the future.
//
// An estimate this run has already brought forward is newer than any record: the record would
// undo the checks it has folded in since, so it is left alone. Reading the same record twice
// is then nothing.
func (s *longRunShare) restore(sum float64, weight float64, at time.Time) bool {
	if at.IsZero() || weight <= 0 || sum < 0 || sum > weight+1e-9 || time.Since(at) < -time.Minute {
		return false
	}
	if !s.at.IsZero() && !at.After(s.at) {
		return false
	}
	s.sum, s.weight, s.at = sum, weight, at
	return true
}
