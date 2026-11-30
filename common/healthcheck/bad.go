package healthcheck

import "time"

// badTimeConstant is τ_B of the docs: how far back BAD looks. It is a duration rather than
// a number of checks for the same reason the failure horizons are: the same count covers a
// different stretch of time at one interval and at another, and this estimate describes how
// often the node falls short over time.
//
// What it measures is a share of the node's own time, so the constant follows how fast that
// share changes, not how often the node is checked: a node's share differs by 0.16 between
// afternoon and evening and can move by 0.7 inside twenty minutes, while a regime lasts
// hours. A step is read halfway in 0.69τ and fully in 2.3τ, so 60 minutes follows a regime
// within the hour it changes in, while 90 is still catching up when an evening peak ends.
// Shorter, and the horizon no longer holds the twenty-some checks the default five-minute
// interval needs for its error to stay under the tolerance.
const badTimeConstant = 60 * time.Minute

// badCheckMultiple is 2 of the docs in BAD, how much slower than the floor a check has to
// be to count as bad: at twice the fastest the node has been, the wait has not grown by a
// jitter, it has been doubled.
const badCheckMultiple = 2

// badStateTimeout is how long a stored BAD estimate is worth restoring. An estimate is read
// as it stands, without being brought forward, so one that has been decaying unwatched for
// longer than this no longer describes the node: the window is the better evidence by then.
const badStateTimeout = 3 * badTimeConstant

// longRunBad is the state of BAD = B(τ_B) / W(τ_B) of the docs: how often the node fell
// short of what it can do over the last few badTimeConstant, estimated in wall-clock time.
// It outlives the window in the same way FAILR_LONG does, and for the same reason: a window
// clean by chance must not erase a node that has been falling short for an hour.
//
// It is a longRunShare whose hits are the bad checks, plus the sum of the squared weights
// that gives the share its error. A check folds in as
//
//	decay = exp(-Δt / τ_B)
//	B'    = decay*B + b
//	W'    = decay*W + 1
//	Q'    = decay²*Q + 1
//
// so the weight of a check is exp(-age/τ_B), and Q carries the square of that weight. The
// square is decayed by decay², which is the weight the check would have had if it had been
// observed at the later moment.
//
// A failure is a bad check: it is the extreme of the same defect, and it has no delay that
// could be compared with the floor. A successful check is bad when it is slower than
// badCheckMultiple times the floor the node had when the check arrived.
//
// It is not thread safe, like the storage that holds it.
type longRunBad struct {
	longRunShare
	// square is Q(τ_B), the sum of the squared weights. It is kept apart from the two sums
	// of longRunShare because it is only needed for the error of a share, and BAD is the
	// share whose error is read.
	square float64
}

// observe folds one check in. The prior is T_PRIOR/Δ, the clean history a cold start is
// read against, see sharePriorTime: it outweighs the first bad check the way ten clean
// checks do at a two-minute interval, whatever interval the node is checked at.
func (b *longRunBad) observe(at time.Time, bad bool, prior float64) {
	if b.at.IsZero() {
		b.square = prior
	}
	decay := b.longRunShare.observe(at, bad, badTimeConstant, prior)
	b.square = decay*decay*b.square + 1
}

// estimate returns the three sums and the time they were brought forward to, which is the
// whole of the state: the next observe folds a check into them by decaying and adding.
func (b *longRunBad) estimate() (ShareEstimate, time.Time) {
	sum, weight, at := b.longRunShare.estimate()
	return ShareEstimate{Sum: sum, Weight: weight, Square: b.square}, at
}

// restore sets the estimate back to a stored one. It reports false when the state is not one
// observe could have produced: a weight without a time, a sum larger than the weight, a
// square larger than the weight, or a time in the future.
//
// An estimate this run has already brought forward is newer than any record: the record would
// undo the checks it has folded in since, so it is left alone. Reading the same record twice
// is then nothing.
func (b *longRunBad) restore(estimate ShareEstimate, at time.Time) bool {
	if estimate.Square <= 0 || estimate.Square > estimate.Weight+1e-9 {
		return false
	}
	if !b.longRunShare.restore(estimate.Sum, estimate.Weight, at) {
		return false
	}
	b.square = estimate.Square
	return true
}
