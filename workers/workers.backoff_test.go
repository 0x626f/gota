package workers

import (
	"math"
	"testing"
	"time"
)

func TestNextBackoff(t *testing.T) {
	for _, test := range []struct {
		current, maximum time.Duration
		multiplier       float64
		want             time.Duration
	}{
		{time.Second, time.Minute, 2, 2 * time.Second},
		{40 * time.Second, time.Minute, 2, time.Minute},
		{time.Minute, time.Minute, 2, time.Minute},
		{2 * time.Minute, time.Minute, 2, time.Minute},
		{time.Second, time.Minute, math.MaxFloat64, time.Minute},
		{time.Second, time.Minute, 0.5, time.Minute},
		{time.Duration(math.MaxInt64 / 2), time.Duration(math.MaxInt64), 3, time.Duration(math.MaxInt64)},
	} {
		if got := NextBackoff(test.current, test.maximum, test.multiplier); got != test.want {
			t.Errorf("NextBackoff(%v, %v, %v) = %v, want %v", test.current, test.maximum, test.multiplier, got, test.want)
		}
	}
}
