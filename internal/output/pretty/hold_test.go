package pretty

import (
	"bytes"
	"encoding/base64"
	"io"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	sdkclient "github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkquery "github.com/cosmos/cosmos-sdk/types/query"
	"github.com/cosmos/gogoproto/proto"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"

	types "pkg.akt.dev/go/node/hold/v1"
)

func TestHoldPrettyBalanceKeepsStatusIndependentOfCoins(t *testing.T) {
	RegisterHoldQueryFormatters()
	address := sdk.AccAddress(bytes.Repeat([]byte{7}, 20)).String()
	for _, pending := range []bool{true, false} {
		for _, coins := range []sdk.Coins{nil, sdk.NewCoins(sdk.NewInt64Coin("uakt", 1500000))} {
			var out bytes.Buffer
			cmd := &cobra.Command{}
			cmd.SetOut(&out)
			require.NoError(t, PrintQueryResult(cmd, sdkclient.Context{}, &types.QueryBalanceResponse{
				Balance: types.Balance{
					Address: address,
					Coins:   coins,
				},
				Pending: pending,
			}))
			plain := strings.Join(strings.Fields(ansi.Strip(out.String())), " ")
			require.Contains(t, plain, address)
			if pending {
				require.Contains(t, plain, "Payouts held: Yes")
			} else {
				require.Contains(t, plain, "Payouts held: No")
			}
			if len(coins) == 0 {
				require.Contains(t, plain, "Held coins: None")
			} else {
				require.Contains(t, plain, "Held coins: 1.5 AKT")
			}
		}
	}
}

func TestHoldPrettyListsKeepCursorAndEmptyState(t *testing.T) {
	RegisterHoldQueryFormatters()
	page := &sdkquery.PageResponse{
		NextKey: []byte{0, 255, 17},
		Total:   12,
	}
	for _, msg := range []proto.Message{
		&types.QueryPendingWalletsResponse{Pagination: page},
		&types.QueryBalancesResponse{Pagination: page},
	} {
		var out bytes.Buffer
		cmd := &cobra.Command{}
		cmd.SetOut(&out)
		require.NoError(t, PrintQueryResult(cmd, sdkclient.Context{}, msg))
		plain := ansi.Strip(out.String())
		require.Contains(t, plain, "(no ")
		require.Contains(t, plain, "12")
		require.Contains(t, plain, base64.StdEncoding.EncodeToString(page.NextKey))
		require.Contains(t, plain, "--height")
		require.Contains(t, plain, "--reverse")
	}
	params := types.DefaultParams()
	plain := ansi.Strip(RenderHoldParams(params))
	for _, typeURL := range params.AllowedMsgs {
		require.Contains(t, plain, typeURL)
	}
	lines := strings.Split(strings.TrimSpace(plain), "\n")
	require.Equal(t, strings.Index(lines[1], "/akash"), strings.Index(lines[2], "/akash"))
	require.Contains(t, RenderHoldParams(types.Params{}), "None")
}

func TestHoldTxFormattersKeepWalletAndProposedPolicy(t *testing.T) {
	RegisterAllTxFormatters()
	address := sdk.AccAddress(bytes.Repeat([]byte{8}, 20)).String()
	params := types.DefaultParams()
	for _, msg := range []sdk.Msg{
		&types.MsgFreeze{Address: address},
		&types.MsgUpdateParams{
			Authority: address,
			Params:    params,
		},
	} {
		formatter, ok := LookupTx(msg)
		require.True(t, ok)
		var out bytes.Buffer
		require.NoError(t, formatter.FormatTx(&out, &cobra.Command{}, sdkclient.Context{}, msg, &sdk.TxResponse{}, 0))
		require.Contains(t, out.String(), address)
		if _, ok := msg.(*types.MsgUpdateParams); ok {
			require.Contains(t, out.String(), RenderHoldParams(params))
		} else {
			require.Contains(t, out.String(), "Permanent freeze")
		}
	}
}

func TestHoldFreezePendingAndFailureDoNotClaimCompletion(t *testing.T) {
	RegisterAllTxFormatters()
	msg := &types.MsgFreeze{Address: sdk.AccAddress(bytes.Repeat([]byte{8}, 20)).String()}
	for _, receipt := range []*sdk.TxResponse{
		{TxHash: "PENDING"},
		{
			TxHash: "FAILED",
			Height: 42,
			Code:   1,
			RawLog: "wallet is already frozen",
		},
	} {
		var out bytes.Buffer
		cmd := &cobra.Command{}
		cmd.SetOut(&out)
		cmd.SetErr(io.Discard)
		_ = PrintTxResult(cmd, sdkclient.Context{}, receipt, msg)
		require.NotContains(t, out.String(), "Permanent freeze")
	}
}
