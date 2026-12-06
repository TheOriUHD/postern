package updates

import "time"

// Failure remembers a version whose update failed, so it isn't tried again
// every cycle: after the first failure in 5 minutes, then in 15, then hourly.
// A newer version starts afresh.
type Failure struct {
	Version string    `json:"version"`
	Count   int       `json:"count"`
	Reason  string    `json:"reason"`
	At      time.Time `json:"at"`
	RetryAt time.Time `json:"retryAt"`
}

// RetryDelay is the pause after the n-th failure of the same version (n ≥ 1).
func RetryDelay(n int) time.Duration {
	switch {
	case n <= 1:
		return 5 * time.Minute
	case n == 2:
		return 15 * time.Minute
	default:
		return time.Hour
	}
}

// RecordFailure returns the failure memory after version failed at now with
// reason, given the previous memory prev (nil when none).
func RecordFailure(prev *Failure, version, reason string, now time.Time) *Failure {
	n := 1
	if prev != nil && prev.Version == version {
		n = prev.Count + 1
	}
	return &Failure{Version: version, Count: n, Reason: reason, At: now, RetryAt: now.Add(RetryDelay(n))}
}

// MayTry reports whether an automatic update to version may start at now.
func (f *Failure) MayTry(version string, now time.Time) bool {
	return f == nil || f.Version != version || !now.Before(f.RetryAt)
}
