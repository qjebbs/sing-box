package healthcheck

import (
	"math"
	"time"
)

// longFailureTimeConstant is τ_L of the docs: how far back the long-run failure rate looks.
// It is a duration rather than a number of checks on purpose: the same number of checks
// covers a different stretch of time at 1m and at 5m, and this estimate is meant to describe
// the node over time rather than over a count.
//
// It sets the stretch in which an outage reads partly: exp(-T/τ) below about 2.3τ and one
// above it, so a four-hour outage reads the same as a half-day one and neither asks for a
// longer constant. Twenty-five minutes is the largest value that still meets what the
// estimate is for: twenty minutes of failure read at least half, an hour reads at least 0.9,
// and a node that recovered reads clean again within the hour. It stays well above τ_N, or
// the two horizons would collapse into one.
const longFailureTimeConstant = 25 * time.Minute

// nearFailureTimeConstant is τ_N of the docs: how far back the near failure weight looks. It
// is the short half of the failure memory: a failure stops counting as a whole one after
// about this long, and a burst adds up, so a long outage keeps the node out longer than a
// single failure. It is a wall-clock duration like longFailureTimeConstant, not a number of
// checks: the same five minutes cover a different count at 1m and at 5m, and the gate is
// meant to describe how recently the node failed rather than how often it was checked.
const nearFailureTimeConstant = 5 * time.Minute

// decayedWeight is wᵢ(τ) of the docs: the weight of a check after age has passed,
// exp(-age/τ). It is the kernel both failure horizons share — FAIL_NEAR/FAILR_NEAR and
// FAILR_LONG differ in τ and in which checks they are taken over, not in how a check's age
// counts. A clock that stepped backwards has not aged the check, so its weight stays one.
func decayedWeight(age time.Duration, tau time.Duration) float64 {
	if age < 0 {
		age = 0
	}
	return math.Exp(-age.Seconds() / tau.Seconds())
}

// nearFailureWeightAt returns wᵢ(τ_N) of the docs: the weight of a check at now,
// exp(-(now-at)/τ_N).
func nearFailureWeightAt(at time.Time, now time.Time) float64 {
	return decayedWeight(now.Sub(at), nearFailureTimeConstant)
}

// longRunFailure is the state of FAILR_LONG = F(τ_L) of the docs: how often the node has
// failed over the last few longFailureTimeConstant, estimated in wall-clock time. It is the
// failure share of longRunShare: it counts one event, the failed check, and it is read as a
// point estimate; the error of the share is not used, so its state is the two sums alone.
type longRunFailure struct {
	longRunShare
}

// observe folds one check in. The prior is what a cold start is read against, T_PRIOR/Δ:
// a node nobody has seen fail, and the first check must not outweigh the ten that follow it
// at the two-minute interval that number was written for, see sharePriorTime.
func (f *longRunFailure) observe(at time.Time, failed bool, prior float64) {
	f.longRunShare.observe(at, failed, longFailureTimeConstant, prior)
}

// ReplayFailureRateLong returns FAILR_LONG the storage would hold after the checks, which are
// newest first like the history they come from. It is how a window cut out of that history
// is given the same prior the group had when the window was current, so the prior is sized
// by the same interval the checks were taken at.
func ReplayFailureRateLong(checks []*History, interval time.Duration) float64 {
	prior := priorOf(interval)
	var rate longRunFailure
	for i := len(checks) - 1; i >= 0; i-- {
		rate.observe(checks[i].Time, checks[i].Delay == Failed, prior)
	}
	return rate.rate()
}
