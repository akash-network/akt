package ui

import (
	"time"

	"pkg.akt.dev/akt/internal/monitor/consensus"
)

type blockTimingText struct {
	Total     string
	Propose   string
	Prevote   string
	Precommit string
}

func liveBlockTiming(state *consensus.State, connected bool) blockTimingText {
	now := state.ObservedAt
	if connected {
		now = time.Now()
	}
	elapsed := max(state.Elapsed, 0)
	if !state.BlockStartTime.IsZero() {
		elapsed = max(now.Sub(state.BlockStartTime), 0)
	}
	total := formatDuration(elapsed)
	if !state.BlockStartObserved {
		total = ">=" + total
	}
	return formatBlockTiming(total, state.Timings, now)
}

func completedBlockTiming(record BlockRecord) blockTimingText {
	total := "-"
	if record.Elapsed > 0 {
		total = formatDuration(record.Elapsed)
	}
	return formatBlockTiming(total, record.Timings, time.Time{})
}

func formatBlockTiming(total string, timings consensus.RoundTimings, now time.Time) blockTimingText {
	return blockTimingText{
		Total:     total,
		Propose:   formatPhaseTiming(timings.Propose, now),
		Prevote:   formatPhaseTiming(timings.Prevote, now),
		Precommit: formatPhaseTiming(timings.Precommit, now),
	}
}

func formatPhaseTiming(timing consensus.PhaseTiming, now time.Time) string {
	duration, known := timing.Duration(now)
	if !known {
		return "-"
	}
	return formatDuration(duration)
}
