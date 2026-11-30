package healthcheck

import (
	"sync"
	"time"

	"github.com/sagernet/sing-box/adapter"
)

// minWindowSpan is the shortest stretch of time the statistics read. A score that reads a
// hundred checks at a minute apart describes the last two hours, not the node now, so the
// window is a span rather than a count, and the interval alone decides how far back a ranking
// looks.
//
// It is a floor, not the width: when the interval is too long to fit minWindowChecks into the
// span, the count wins and the window looks back further — eight checks at five minutes are
// forty minutes, not twenty. The span is only ever widened, never narrowed.
const minWindowSpan = 20 * time.Minute

// The window also needs enough checks to be a window: a median of two and a jitter of two
// deviations say almost nothing, however much time they cover. Below the fewest the span gives
// way to the count, and the ranking looks back further than minWindowSpan.
//
// There is no corresponding cap. The interval has a floor of its own, ten seconds, so the span
// cannot ask for more than a hundred and twenty checks, which costs a few kilobytes per node
// and one sort a round. A cap would only cut the window shorter than minWindowSpan at a short
// interval, which is the opposite of what it is for.
const minWindowChecks = 8

// windowChecksOf returns how many checks the statistics read at the given interval: enough to
// cover minWindowSpan, and never fewer than a median and a jitter can be taken from. It is not configured: both are properties of the statistics rather
// than of the user's taste, and a value outside them does not fail, it only ranks the nodes
// worse.
func windowChecksOf(interval time.Duration) uint {
	if interval <= 0 {
		return minWindowChecks
	}
	// rounded up, so the window never falls short of the span it stands for
	checks := uint((minWindowSpan + interval - 1) / interval)
	if checks < minWindowChecks {
		return minWindowChecks
	}
	return checks
}

// windowStorageOptions returns the sizes a group keeps at the given interval: the window that
// follows from it, and no extra checks behind them.
func windowStorageOptions(interval time.Duration, extra uint) StorageOptions {
	window := windowChecksOf(interval)
	retained := window + extra
	return StorageOptions{
		Window:    window,
		Validity:  time.Duration(window+1) * interval,
		Retained:  retained,
		Retention: time.Duration(retained+1) * interval * retentionMultiple,
		Interval:  interval,
	}.withDefaults()
}

// StorageOptions is how much of the history one node keeps.
//
// The window and the history are two sizes, not one: the statistics read Window checks, the
// history keeps Retained of them. Only the second is configured: the window follows from the
// interval, see windowChecksOf. The extra checks are never read by the ranking, only by the
// report, which uses them to measure the ranking against the checks that follow it.
type StorageOptions struct {
	// Window is how many checks the statistics read, the window the node is ranked over. It
	// is derived from Interval rather than configured, see windowChecksOf.
	Window uint
	// Validity is how old those checks may be.
	Validity time.Duration
	// Retained is how many checks the history keeps, at least Window.
	Retained uint
	// Retention is how old the kept checks may be, at least Validity. It is a staleness
	// bound, not the width of the history: the checks are the width, and this only says
	// when the whole of them stops describing the node.
	Retention time.Duration
	// Interval is the time between two checks, which the ages above are sized from and
	// the history is as wide as.
	Interval time.Duration
}

func (o StorageOptions) withDefaults() StorageOptions {
	if o.Window == 0 {
		o.Window = 1
	}
	if o.Retained < o.Window {
		o.Retained = o.Window
	}
	if o.Retention < o.Validity {
		o.Retention = o.Validity
	}
	return o
}

// Storages is the storages for different tags (nodes)
type Storages struct {
	// access guards the map and the changed flag, and the state of every storage in it: the
	// per-node state is read for every connection the group carries, so it is one lock rather
	// than one per node.
	access sync.RWMutex

	options  StorageOptions
	storages map[string]*Storage
	// changed reports whether anything was measured since the last save, so a checker whose
	// groups are all idle does not rewrite what is already stored.
	changed bool
}

// NewStorages returns a new Storages
func NewStorages(options StorageOptions) *Storages {
	return &Storages{
		options:  options.withDefaults(),
		storages: make(map[string]*Storage),
	}
}

// Window returns how many checks the statistics of each node read, the window the group is
// ranked over. The history may keep more of them, see StorageOptions.
func (s *Storages) Window() int {
	return int(s.options.Window)
}

// retentionMultiple is how many times the width of the history a check may be kept. The
// ring is what decides how many checks are kept, so the age is here to catch a pause rather
// than to police the spacing: a round that runs longer than the interval must not quietly
// shorten the history that was asked for.
const retentionMultiple = 2

// Resize sets how many checks the history keeps behind the window, keeping the checks already
// stored, and returns what was applied.
//
// The window is not a parameter: it follows from the interval, and an extra of zero keeps the
// window alone. Reading and applying the sizes is one step, so two resizes cannot interleave
// into a history neither of them asked for.
func (s *Storages) Resize(extra uint, interval time.Duration) StorageOptions {
	s.access.Lock()
	defer s.access.Unlock()
	s.options = windowStorageOptions(interval, extra)
	for _, store := range s.storages {
		store.retain(s.options)
	}
	return s.options
}

// Latest gets the latest history for the tag
func (s *Storages) Latest(tag string) *History {
	s.access.RLock()
	defer s.access.RUnlock()
	return s.storages[tag].Latest()
}

// All gets all histories for the tag
func (s *Storages) All(tag string) []*History {
	s.access.RLock()
	defer s.access.RUnlock()
	return s.storages[tag].All()
}

// Stats gets the statistics of all histories for the tag
func (s *Storages) Stats(tag string) Stats {
	s.access.Lock()
	defer s.access.Unlock()
	return s.storages[tag].Stats()
}

// Floors returns the current baseline values by slot of the local day for the tag, the first
// one at the local midnight, see Storage.Floors.
func (s *Storages) Floors(tag string) []uint16 {
	s.access.RLock()
	defer s.access.RUnlock()
	store := s.storages[tag]
	if store == nil {
		return nil
	}
	return store.Floors()
}

// Put appends a scheduled check for the tag
func (s *Storages) Put(tag string, delay RTT) {
	s.access.Lock()
	defer s.access.Unlock()
	store := s.storageOf(tag)
	store.Put(delay)
	s.changed = true
}

// Update commits an out of band check for the tag, replacing its latest result and
// suspending the node when the check failed
func (s *Storages) Update(tag string, delay RTT) {
	s.access.Lock()
	defer s.access.Unlock()
	store := s.storageOf(tag)
	store.Update(delay)
	s.changed = true
}

// storageOf returns the storage of the tag, creating it when the node is checked for the
// first time.
func (s *Storages) storageOf(tag string) *Storage {
	store, loaded := s.storages[tag]
	if loaded {
		return store
	}
	store = NewStorage(s.options)
	s.storages[tag] = store
	return store
}

// Restore puts a stored state back into the storage of its tag, creating that storage when the
// node has not been checked yet. It reports whether the state held anything this run does not,
// so the same record can be read again without undoing what the checks have measured, see
// Storage.restoreState.
func (s *Storages) Restore(tag string, state adapter.HealthState, now time.Time) bool {
	s.access.Lock()
	defer s.access.Unlock()
	return s.storageOf(tag).restoreState(state, now)
}

// States returns the states to store, one per node that has something to keep. A state that
// has expired is left out, see Storage.State.
func (s *Storages) States(now time.Time) map[string]adapter.HealthState {
	s.access.Lock()
	defer s.access.Unlock()
	states := make(map[string]adapter.HealthState, len(s.storages))
	for tag, store := range s.storages {
		if state, ok := store.State(now); ok {
			states[tag] = state
		}
	}
	return states
}

// TakeChanged reports whether anything was measured since the last call, and forgets it, so
// a period that wrote the states does not write them again while nothing moves.
func (s *Storages) TakeChanged() bool {
	s.access.Lock()
	defer s.access.Unlock()
	changed := s.changed
	s.changed = false
	return changed
}

// MarkChanged records that the states still have to be written, which a failed write does.
func (s *Storages) MarkChanged() {
	s.access.Lock()
	defer s.access.Unlock()
	s.changed = true
}

// Delete remove the histories storage for the tag
func (s *Storages) Delete(tag string) {
	s.access.Lock()
	defer s.access.Unlock()
	delete(s.storages, tag)
}

// List returns the storage list
func (s *Storages) List() []string {
	s.access.RLock()
	defer s.access.RUnlock()
	list := make([]string, 0, len(s.storages))
	for tag := range s.storages {
		list = append(list, tag)
	}
	return list
}
