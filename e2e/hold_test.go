package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	"github.com/stretchr/testify/require"

	aktcodec "pkg.akt.dev/akt/internal/codec"
	types "pkg.akt.dev/go/node/hold/v1"
)

func TestHoldOfflineTransactionsThroughBinary(t *testing.T) {
	cache := filepath.Dir(filepath.Dir(aktBinary(t)))
	scratch, err := os.MkdirTemp(cache, "hold-e2e-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(scratch)) })
	t.Setenv("TMPDIR", scratch)
	home := setupContextHome(t)
	address := sdk.AccAddress(bytes.Repeat([]byte{7}, 20)).String()
	paramsFile := filepath.Join(scratch, "params.json")
	require.NoError(t, os.WriteFile(paramsFile, []byte(`{"allowed_msgs":[]}`), 0600))
	encoding := aktcodec.MakeEncodingConfig()

	for _, test := range []struct {
		name string
		args []string
	}{
		{
			name: "freeze",
			args: []string{"tx", "hold", "freeze"},
		},
		{
			name: "proposal",
			args: []string{"tx", "hold", "propose-params", paramsFile, "--deposit", "50000000uakt"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			args := append(append([]string(nil), test.args...),
				"--node", unreachableNode, "--from", address, "--generate-only", "-o", "json")
			stdout, stderr, code := runAkt(t, home, args...)
			require.Zero(t, code, "stdout: %s\nstderr: %s", stdout, stderr)
			var doc map[string]interface{}
			require.NoError(t, json.Unmarshal([]byte(stdout), &doc))
			require.Contains(t, doc, "body")
			require.NotContains(t, stderr, `"body"`)
			tx, err := encoding.TxConfig.TxJSONDecoder()([]byte(stdout))
			require.NoError(t, err)
			require.Len(t, tx.GetMsgs(), 1)
			msgsV2, err := tx.GetMsgsV2()
			require.NoError(t, err)
			signers, err := encoding.TxConfig.SigningContext().GetSigners(msgsV2[0])
			require.NoError(t, err)
			wantSigner, err := sdk.AccAddressFromBech32(address)
			require.NoError(t, err)
			require.Equal(t, [][]byte{wantSigner}, signers)
			if test.name == "freeze" {
				msg := tx.GetMsgs()[0].(*types.MsgFreeze)
				require.Equal(t, address, msg.Address)
			} else {
				proposal := tx.GetMsgs()[0].(*govv1.MsgSubmitProposal)
				require.Equal(t, address, proposal.Proposer)
				require.Equal(t, sdk.NewCoins(sdk.NewInt64Coin("uakt", 50_000_000)), proposal.InitialDeposit)
				messages, err := proposal.GetMsgs()
				require.NoError(t, err)
				require.Len(t, messages, 1)
				msg := messages[0].(*types.MsgUpdateParams)
				require.Empty(t, msg.Params.AllowedMsgs)
				require.NotEqual(t, address, msg.Authority)
			}
		})
	}

	for _, args := range [][]string{
		{"tx", "hold", "freeze", address},
		{"query", "hold", "balance", "not-an-address"},
		{"query", "hold", "balances", "--page-key", "invalid"},
	} {
		stdout, _, code := runAkt(t, home, append(args, "--node", unreachableNode)...)
		require.NotZero(t, code)
		require.Empty(t, stdout)
	}
}
