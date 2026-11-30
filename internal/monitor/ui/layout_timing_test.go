package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/stretchr/testify/require"

	"pkg.akt.dev/akt/internal/monitor/consensus"
	"pkg.akt.dev/akt/internal/monitor/rpc"
)

func TestBlockTableShowsTotalAndPhaseTimes(t *testing.T) {
	start := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	timings := consensus.RoundTimings{
		Propose: consensus.PhaseTiming{
			Started: start.Add(time.Second),
			Ended:   start.Add(3 * time.Second),
		},
		Prevote: consensus.PhaseTiming{
			Started: start.Add(3 * time.Second),
			Ended:   start.Add(6 * time.Second),
		},
		Precommit: consensus.PhaseTiming{Started: start.Add(6 * time.Second)},
	}
	state := &consensus.State{
		Height:             42,
		ObservedAt:         start.Add(10 * time.Second),
		BlockStartTime:     start,
		BlockStartObserved: true,
		Timings:            timings,
	}
	completed := timings
	completed.Precommit.Ended = start.Add(10 * time.Second)
	history := []BlockRecord{
		{Height: 41, Elapsed: 7 * time.Second, Timings: completed},
		{Height: 40, Timings: timings},
	}
	table := newTestBlockTableModel(state, history)
	rows := table.Rows()
	require.Equal(t, []string{"10.0s", "2.0s", "3.0s", "4.0s"}, []string(rows[0][3:7]))
	require.Equal(t, []string{"7.0s", "2.0s", "3.0s", "4.0s"}, []string(rows[1][3:7]))
	require.Equal(t, []string{"-", "2.0s", "3.0s", "-"}, []string(rows[2][3:7]))
	view := ansi.Strip(table.View())
	for _, heading := range []string{"Total", "Propose", "Prevote", "Precommit"} {
		require.Contains(t, view, heading)
	}
	state.BlockStartObserved = false
	require.Equal(t, ">=10.0s", liveBlockTiming(state, false).Total)
	state.BlockStartTime = start.Add(20 * time.Second)
	require.Equal(t, ">=0ms", liveBlockTiming(state, false).Total)

	for _, expanded := range []int{0, 1, 2} {
		view = ansi.Strip(renderBlockDetailOverlay(ViewContext{
			State:         state,
			Width:         80,
			Height:        24,
			BlockHistory:  history,
			ExpandedBlock: expanded,
		}))
		for _, heading := range []string{"Total:", "Propose:", "Prevote:", "Precommit:"} {
			require.Contains(t, view, heading)
		}
	}
}

func TestPhaseHistorySurvivesHeaderUpdatesAndFreezesOnDisconnect(t *testing.T) {
	start := time.Now().Add(-10 * time.Second)
	state := &consensus.State{
		Height:             42,
		BlockStartTime:     start,
		BlockStartObserved: true,
		ObservedAt:         start.Add(time.Second),
		Timings: consensus.RoundTimings{
			Propose: consensus.PhaseTiming{
				Started: start,
				Ended:   start.Add(time.Second),
			},
			Prevote: consensus.PhaseTiming{Started: start.Add(time.Second)},
		},
	}
	m := Model{
		state:           state,
		wsConnected:     true,
		peakHeight:      42,
		firstHeightSeen: true,
		blockTable:      newTestBlockTableModel(nil, nil),
		validatorTable:  newTestValidatorTableModel(nil, nil, nil, nil),
	}
	m.freezeConsensusTiming()
	frozen := liveBlockTiming(m.state, false)
	require.NotEqual(t, "-", frozen.Prevote)
	m.freezeConsensusTiming()
	require.Equal(t, frozen, liveBlockTiming(m.state, false))
	m.handleStateMsg(stateMsg{state: &consensus.State{Height: 43}})
	require.Len(t, m.blockHistory, 1)
	require.Equal(t, state.Timings, m.blockHistory[0].Timings)
	m.handleCommittedBlock(&rpc.CommittedBlock{Height: 41, Time: start})
	m.handleCommittedBlock(&rpc.CommittedBlock{Height: 42, Time: start.Add(6 * time.Second)})
	require.Equal(t, []string{"6.0s", "1.0s", "-", "-"}, []string(m.blockTable.Rows()[1][3:7]))
}

func TestValidatorColumnsShrinkAfterMonikerLookup(t *testing.T) {
	state := newTestConsensusState(2)
	state.Validators[0].Address = strings.Repeat("AB", 20)
	m := Model{
		width:          240,
		state:          state,
		validatorTable: newTestValidatorTableModel(nil, nil, nil, nil),
		valSignHistory: map[int][]bool{0: {true, false}, 1: {false, true}},
	}
	m.rebuildValidatorTableRows()
	require.Contains(t, ansi.Strip(m.validatorTable.View()), state.Validators[0].Address)
	m.monikers = map[string]string{"pubkey0000": "Alpha", "pubkey0001": "東京"}
	m.rebuildValidatorTableRows()
	for _, width := range []int{80, 120, 240, 80} {
		m.width = width
		m.rebuildValidatorTableRows()
		view := ansi.Strip(m.validatorTable.View())
		header := strings.Split(view, "\n")[0]
		require.LessOrEqual(t, strings.Index(header, "Power"), 15)
		require.Contains(t, view, "Alpha")
		require.Contains(t, view, "東京")
		require.Contains(t, view, "●●")
	}
}

func TestExpandedValidatorsKeepVotesBesideNames(t *testing.T) {
	votes := []BlockValidatorVote{
		{Address: "AA", PubKey: "a", VotingPower: 60, Prevoted: true},
		{Address: "BB", PubKey: "b", VotingPower: 40, Precommited: true},
	}
	view := ansi.Strip(renderExpandedValidators(votes, map[string]string{"a": "Tokyo", "b": "東京"}, 20, 0))
	lines := strings.Split(view, "\n")
	require.Less(t, strings.Index(lines[0], "PV"), 40)
	firstPower := ansi.StringWidth(lines[1][:strings.Index(lines[1], "60 ")])
	secondPower := ansi.StringWidth(lines[2][:strings.Index(lines[2], "40 ")])
	require.Equal(t, firstPower, secondPower, "wide Unicode name misaligned its vote row")
	view = ansi.Strip(renderExpandedValidators([]BlockValidatorVote{{Address: strings.Repeat("AB", 20)}}, nil, 20, 0))
	require.Contains(t, view, strings.Repeat("AB", 20))
}

func TestMonitorTimingColumnsFitNormalAndWideTerminals(t *testing.T) {
	state := newTestConsensusState(2)
	history := newTestBlockHistory(3)
	for _, width := range []int{80, 120, 240} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			ctx := ViewContext{
				State:         state,
				Width:         width,
				Height:        24,
				BlockHistory:  history,
				BlockTable:    newTestBlockTableModel(state, history),
				ExpandedBlock: -1,
			}
			overview := renderBlockProgress(ctx)
			ctx.ExpandedBlock = 1
			for _, view := range []string{overview, renderBlockDetailOverlay(ctx)} {
				for _, line := range strings.Split(view, "\n") {
					require.LessOrEqual(t, ansi.StringWidth(line), width, "clipped timing row: %s", line)
				}
			}
		})
	}
}
