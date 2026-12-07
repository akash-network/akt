package pretty

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"strconv"

	sdkclient "github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkquery "github.com/cosmos/cosmos-sdk/types/query"
	"github.com/cosmos/gogoproto/proto"
	"github.com/spf13/cobra"

	types "pkg.akt.dev/go/node/hold/v1"
)

// RegisterHoldQueryFormatters installs Hold renderers during command-tree setup.
func RegisterHoldQueryFormatters() {
	Register((*types.Params)(nil), PrettyFormatterFunc(formatHoldParams))
	Register((*types.QueryPendingWalletsResponse)(nil), PrettyFormatterFunc(formatHoldPendingWallets))
	Register((*types.QueryBalanceResponse)(nil), PrettyFormatterFunc(formatHoldBalance))
	Register((*types.QueryBalancesResponse)(nil), PrettyFormatterFunc(formatHoldBalances))
}

func registerHoldTxFormatters() {
	RegisterTx((*types.MsgFreeze)(nil), TxPrettyFormatterFunc{
		TitleStr: "Freeze Wallet",
		FormatFn: fmtHoldFreeze,
	})
	RegisterTx((*types.MsgUpdateParams)(nil), TxPrettyFormatterFunc{
		TitleStr: "Update Hold Parameters",
		FormatFn: fmtHoldUpdateParams,
	})
}

// RenderHoldParams shows every allowed message, including an explicitly empty list.
func RenderHoldParams(params types.Params) string {
	var buf bytes.Buffer
	fmt.Fprintln(&buf, Section("Hold Parameters"))
	if len(params.AllowedMsgs) == 0 {
		KV(&buf, "Allowed messages", "None")
	} else {
		KV(&buf, "Allowed messages", params.AllowedMsgs[0])
		for _, typeURL := range params.AllowedMsgs[1:] {
			fmt.Fprintf(&buf, "  %*s %s\n", KVKeyWidth, "", typeURL)
		}
	}
	return buf.String()
}

func formatHoldParams(w io.Writer, _ *cobra.Command, _ sdkclient.Context, msg proto.Message) error {
	_, err := fmt.Fprint(w, RenderHoldParams(*msg.(*types.Params)))
	return err
}

func formatHoldPendingWallets(w io.Writer, _ *cobra.Command, _ sdkclient.Context, msg proto.Message) error {
	res := msg.(*types.QueryPendingWalletsResponse)
	rows := make([][]string, 0, len(res.Wallets))
	for _, wallet := range res.Wallets {
		rows = append(rows, []string{wallet})
	}
	WriteTableOrEmpty(w, []string{"WALLET"}, rows, "(no pending wallets)")
	fmt.Fprintln(w, Dim("Pending wallets are frozen on v2.4.0, even with no held coins."))
	writeHoldPagination(w, res.Pagination)
	return nil
}

func formatHoldBalance(w io.Writer, _ *cobra.Command, _ sdkclient.Context, msg proto.Message) error {
	res := msg.(*types.QueryBalanceResponse)
	fmt.Fprintln(w, Section("Held Balance"))
	KV(w, "Wallet", res.Balance.Address)
	KV(w, "Payouts held", FormatBool(res.Pending))
	KV(w, "Held coins", holdCoins(res.Balance.Coins))
	return nil
}

func formatHoldBalances(w io.Writer, _ *cobra.Command, _ sdkclient.Context, msg proto.Message) error {
	res := msg.(*types.QueryBalancesResponse)
	rows := make([][]string, 0, len(res.Balances))
	for _, balance := range res.Balances {
		rows = append(rows, []string{balance.Address, holdCoins(balance.Coins)})
	}
	WriteTableOrEmpty(w, []string{"WALLET", "HELD COINS"}, rows, "(no held balances)")
	writeHoldPagination(w, res.Pagination)
	return nil
}

func holdCoins(coins sdk.Coins) string {
	if len(coins) == 0 {
		return "None"
	}
	return FormatCoins(coins)
}

func writeHoldPagination(w io.Writer, page *sdkquery.PageResponse) {
	if page == nil {
		return
	}
	if page.Total > 0 {
		KV(w, "Total", strconv.FormatUint(page.Total, 10))
	}
	if len(page.NextKey) > 0 {
		KV(w, "Next page key", base64.StdEncoding.EncodeToString(page.NextKey))
		fmt.Fprintln(w, Dim("Continue with --page-key; retain --height and --reverse for a consistent snapshot."))
	}
}

func fmtHoldFreeze(w io.Writer, _ *cobra.Command, _ sdkclient.Context, msg sdk.Msg, _ *sdk.TxResponse, _ int) error {
	KV(w, "Wallet", msg.(*types.MsgFreeze).Address)
	KV(w, "Effect", "Permanent freeze; no unfreeze transaction")
	return nil
}

func fmtHoldUpdateParams(w io.Writer, _ *cobra.Command, _ sdkclient.Context, msg sdk.Msg, _ *sdk.TxResponse, _ int) error {
	m := msg.(*types.MsgUpdateParams)
	KV(w, "Authority", m.Authority)
	Newline(w)
	_, err := fmt.Fprint(w, RenderHoldParams(m.Params))
	return err
}
