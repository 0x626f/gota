package workers

import "time"

// NextBackoff is the delay after current in an exponential backoff: current
// times multiplier, capped at maximum. It never overflows and never returns
// less than current or more than maximum.
func NextBackoff(current, maximum time.Duration, multiplier float64) time.Duration {
	if current >= maximum || multiplier >= float64(maximum)/float64(current) {
		return maximum
	}
	next := time.Duration(float64(current) * multiplier)
	if next < current || next > maximum {
		return maximum
	}
	return next
}
