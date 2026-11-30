package adapter

// HealthWindowsReporter is implemented by the groups whose ranking reads a score, so the
// window that ranking reads can be measured against the checks that follow it.
//
// It exists to answer one question: how long a window does this ranking need before it
// orders the nodes the way their coming checks will. It is not a configuration and not a
// second ranking: the windows are priced by the same objective that prices the live one,
// so what it reports follows the algorithm rather than describing it again.
type HealthWindowsReporter interface {
	HealthWindows(options HealthWindowsOptions) HealthWindowsReport
}

// HealthHistoryResizer is implemented by the groups whose health history can be resized at
// runtime, so more checks can be kept for a report without a restart and without losing what
// was already collected.
type HealthHistoryResizer interface {
	// ResizeHealthHistory sets how many checks are kept behind the window the ranking reads,
	// and reports what was applied. An extra of zero keeps the window alone. The window
	// itself is not resizable: it follows from the interval.
	ResizeHealthHistory(extra uint) HealthHistory
}

// HealthHistory is how many checks a group keeps.
type HealthHistory struct {
	// Window is how many checks the ranking reads, which follows from the interval and is
	// reported rather than set. Extra is how many are kept behind them, and Retained the sum.
	// The extra checks are read by the health report only.
	Window   uint `json:"window"`
	Extra    uint `json:"extra"`
	Retained uint `json:"retained"`
	// Span is how far back the kept history reaches, at the interval of the checks.
	Span string `json:"span"`
}

// HealthWindowsOptions is what to measure of the window.
type HealthWindowsOptions struct {
	// Ahead is how many checks a window is asked to predict, 0 for the default.
	Ahead int
	// Configs are the windows to measure, empty for the default grid.
	Configs []HealthWindowConfig
}

// HealthWindowConfig is one window: how many checks it holds, and how many are skipped
// between them.
type HealthWindowConfig struct {
	Stride  int `json:"stride"`
	Samples int `json:"samples"`
}

// HealthWindowsReport is how well each window predicts the checks that follow it.
type HealthWindowsReport struct {
	Tag       string `json:"tag"`
	Objective string `json:"objective"`
	// Interval is the time between two checks, read from the timestamps of the history
	// rather than from the configuration: a window is as wide as the checks in it, not as
	// wide as the configuration says.
	Interval string `json:"interval"`
	// Nodes is how many nodes were measured, Checks the longest history among them, and
	// Ahead how many checks each window was asked to predict. They are reported even when
	// no window fits, so an empty report says what it was missing.
	Nodes  int `json:"nodes"`
	Checks int `json:"checks"`
	Ahead  int `json:"ahead"`
	// Configs are the windows measured, absent when the history is too short to measure
	// any of them, in which case Note says what it was short of.
	Configs []HealthWindowResult `json:"configs"`
	Note    string               `json:"note,omitempty"`
}

// HealthWindowResult is one window, averaged over every position it was measured at.
type HealthWindowResult struct {
	Stride  int    `json:"stride"`
	Samples int    `json:"samples"`
	Span    string `json:"span"`
	Windows int    `json:"windows"`
	// Rho is the rank correlation between the score of the window and the score of the
	// checks that follow it, over the same nodes: 1 when the window orders the nodes
	// exactly as their coming checks do, 0 when it orders them at random.
	Rho float64 `json:"rho"`
	// Delta is the standard error of Rho over the positions, zero when the history only
	// fits one of them.
	Delta float64 `json:"delta"`
	// Pool is the number of nodes the selection made of the window would consider.
	Pool float64 `json:"pool"`
	// Agreement is the Jaccard index of the two pools, the nodes the window would select
	// against the nodes the checks after it select: 1 when they are the same set, 0 when
	// they share none. A load balance group serves from the whole pool, so this is how
	// much of the coming selection the window already agrees with.
	Agreement float64 `json:"agreement"`
	// Exact is the share of positions where the two pools were the same set.
	Exact float64 `json:"exact"`
	// Reaction is how many checks a node that turns bad stays in the pool, averaged over
	// Reactions reactions: 1 is the check where the score moved, and ahead+1 a node that was
	// still in the pool at the horizon.
	Reaction float64 `json:"reaction,omitempty"`
	// Reactions is how many times a node turned bad while it was in the pool. Reaction is
	// absent when there were none.
	Reactions int `json:"reactions"`
	// Recovery is the other direction: how many checks a node that turns good again takes to
	// come back into the pool, averaged over Recoveries recoveries.
	Recovery float64 `json:"recovery,omitempty"`
	// Recoveries is how many times a node turned good again while it was out of the pool.
	Recoveries int `json:"recoveries"`
}
