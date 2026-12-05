//go:build race

package mail

// The race detector slows the engine 10–20x and the backfill batches a
// command waits behind even more; budgets only guard against gross
// regressions in this mode.
const raceFactor = 40
