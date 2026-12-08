package consensus

import (
	"time"

	cstypes "github.com/cometbft/cometbft/consensus/types"
)

// PhaseTiming records observed boundaries for one consensus phase.
type PhaseTiming struct {
	Started time.Time
	Ended   time.Time
}

// Duration uses now only for an ongoing phase. A zero now requests a completed
// measurement, so unfinished phases cannot keep growing in block history.
func (p PhaseTiming) Duration(now time.Time) (time.Duration, bool) {
	end := p.Ended
	if end.IsZero() {
		end = now
	}
	if p.Started.IsZero() || end.IsZero() || end.Before(p.Started) {
		return 0, false
	}
	return end.Sub(p.Started), true
}

// RoundTimings includes vote-wait steps in their corresponding vote phase.
type RoundTimings struct {
	Propose   PhaseTiming
	Prevote   PhaseTiming
	Precommit PhaseTiming
}

// ObserveStep is called only for forward step transitions in one round.
func (t *RoundTimings) ObserveStep(step int, at time.Time) {
	t.Propose.observe(step, int(cstypes.RoundStepPropose), int(cstypes.RoundStepPrevote), at)
	t.Prevote.observe(step, int(cstypes.RoundStepPrevote), int(cstypes.RoundStepPrecommit), at)
	t.Precommit.observe(step, int(cstypes.RoundStepPrecommit), int(cstypes.RoundStepCommit), at)
}

func (p *PhaseTiming) observe(step, start, end int, at time.Time) {
	if step == start {
		p.Started = at
	}
	if p.Ended.IsZero() && step >= end {
		if step == end {
			p.Ended = at
		} else {
			// The end boundary was skipped; its duration is unavailable.
			p.Started = time.Time{}
		}
	}
}
