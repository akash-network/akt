package consensus

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRoundTimingsIncludeWaitsAndRequireBoundaries(t *testing.T) {
	start := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	var timings RoundTimings
	timings.ObserveStep(3, start)
	duration, known := timings.Propose.Duration(start.Add(time.Second))
	require.True(t, known)
	require.Equal(t, time.Second, duration)
	timings.ObserveStep(4, start.Add(2*time.Second))
	timings.ObserveStep(5, start.Add(3*time.Second))
	timings.ObserveStep(6, start.Add(5*time.Second))
	timings.ObserveStep(7, start.Add(6*time.Second))
	timings.ObserveStep(8, start.Add(8*time.Second))
	for _, tc := range []struct {
		phase PhaseTiming
		want  time.Duration
	}{
		{phase: timings.Propose, want: 2 * time.Second},
		{phase: timings.Prevote, want: 3 * time.Second},
		{phase: timings.Precommit, want: 3 * time.Second},
	} {
		duration, known = tc.phase.Duration(time.Time{})
		require.True(t, known)
		require.Equal(t, tc.want, duration)
	}

	timings = RoundTimings{}
	timings.ObserveStep(3, start)
	timings.ObserveStep(6, start.Add(3*time.Second))
	timings.ObserveStep(8, start.Add(4*time.Second))
	for _, phase := range []PhaseTiming{timings.Propose, timings.Prevote} {
		_, known = phase.Duration(start.Add(10 * time.Second))
		require.False(t, known, "skipped phase boundaries must remain unknown")
	}
	duration, known = timings.Precommit.Duration(time.Time{})
	require.True(t, known)
	require.Equal(t, time.Second, duration)
}

func TestPhaseTimingCannotInventCompletedOrNegativeDuration(t *testing.T) {
	now := time.Now()
	for _, timing := range []PhaseTiming{
		{},
		{Started: now},
		{Ended: now},
		{Started: now, Ended: now.Add(-time.Second)},
	} {
		_, known := timing.Duration(time.Time{})
		require.False(t, known)
	}
}
