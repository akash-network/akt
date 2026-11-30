package rpc

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"pkg.akt.dev/akt/internal/monitor/consensus"
)

func TestConsensusTimingSurvivesVotesAndRoundRetries(t *testing.T) {
	tracker := newConsensusTracker([]consensus.Validator{{Address: "AA", VotingPower: "100"}})
	start := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	step := func(height int, round int, name string, seconds int) *consensus.State {
		tracker.observedAt = start.Add(time.Duration(seconds) * time.Second)
		snapshot, ok := tracker.handleNewRoundStepEvent(json.RawMessage(fmt.Sprintf(
			`{"value":{"height":"%d","round":%d,"step":"RoundStep%s"}}`, height, round, name)))
		require.True(t, ok)
		return snapshot.State
	}
	state := step(42, 0, "NewHeight", 0)
	require.True(t, state.BlockStartObserved)
	step(42, 0, "Propose", 1)
	state = step(42, 0, "Prevote", 3)
	require.Equal(t, start, state.BlockStartTime)
	duration, known := state.Timings.Propose.Duration(time.Time{})
	require.True(t, known)
	require.Equal(t, 2*time.Second, duration)
	state = step(42, 0, "Prevote", 4)
	require.Equal(t, start.Add(3*time.Second), state.Timings.Prevote.Started, "duplicate step reset the phase")
	_, ok := tracker.handleNewRoundStepEvent(json.RawMessage(`{"value":{"height":"42","round":0,"step":"RoundStepPropose"}}`))
	require.False(t, ok)
	snapshot, ok := tracker.handleVoteEvent(json.RawMessage(`{"value":{"Vote":{"type":1,"height":"42","round":0,"validator_index":0}}}`))
	require.True(t, ok)
	require.Equal(t, state.Timings, snapshot.State.Timings)
	step(42, 0, "Precommit", 6)
	state = step(42, 1, "NewRound", 8)
	require.Equal(t, start, state.BlockStartTime, "round retry reset block total")
	require.True(t, state.BlockStartObserved)
	require.Equal(t, consensus.RoundTimings{}, state.Timings)
	step(42, 1, "Propose", 9)
	step(42, 1, "Prevote", 10)
	step(42, 1, "Precommit", 11)
	state = step(42, 1, "Commit", 12)
	duration, known = state.Timings.Precommit.Duration(time.Time{})
	require.True(t, known)
	require.Equal(t, time.Second, duration)
	state = step(43, 0, "NewHeight", 14)
	require.Equal(t, start.Add(14*time.Second), state.BlockStartTime)
	require.Equal(t, consensus.RoundTimings{}, state.Timings)
}

func TestConsensusBootstrapDoesNotInventPhaseStart(t *testing.T) {
	tracker := newConsensusTracker(nil)
	tracker.seed(&consensus.State{Height: 42, Round: 1, Step: 3})
	state := tracker.buildState()
	require.False(t, state.BlockStartObserved)
	require.Equal(t, consensus.RoundTimings{}, state.Timings)
	snapshot, ok := tracker.handleNewRoundStepEvent(json.RawMessage(`{"value":{"height":"42","round":1,"step":"RoundStepPrevote"}}`))
	require.True(t, ok)
	_, known := snapshot.State.Timings.Propose.Duration(time.Now())
	require.False(t, known)
	require.False(t, snapshot.State.Timings.Prevote.Started.IsZero())
}
