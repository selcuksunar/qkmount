package mount

import (
	"testing"
	"time"
)

func TestRestartDelayGrowsAndCaps(t *testing.T) {
	cases := []struct {
		failures int
		want     time.Duration
	}{
		{-1, time.Second},
		{0, time.Second},
		{1, 2 * time.Second},
		{2, 4 * time.Second},
		{5, 32 * time.Second},
		{6, maxRestartDelay},
		{50, maxRestartDelay},
	}
	for _, tc := range cases {
		if got := restartDelay(tc.failures); got != tc.want {
			t.Errorf("restartDelay(%d) = %v, want %v", tc.failures, got, tc.want)
		}
	}
}
