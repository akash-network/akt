package cli

import (
	"fmt"
	"os"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/spf13/cobra"

	cflags "pkg.akt.dev/akt/internal/cli/chain/flags"
	"pkg.akt.dev/akt/internal/output/pretty"
	types "pkg.akt.dev/go/node/hold/v1"
)

// GetTxHoldCmd returns the hold transaction commands.
func GetTxHoldCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     types.ModuleName,
		Short:   "Hold wallet transaction commands",
		Example: "  akt tx hold freeze --from mykey\n  akt tx hold propose-params hold-params.json --from mykey",
		RunE:    ValidateCmd,
	}
	cmd.AddCommand(GetTxHoldFreezeCmd(), GetTxHoldProposeParamsCmd())
	return cmd
}

// GetTxHoldFreezeCmd freezes the resolved signing wallet.
func GetTxHoldFreezeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "freeze",
		Short: "Permanently freeze the signing wallet",
		Long: `Permanently freeze the wallet selected by --from or the context's default account.
There is no unfreeze transaction. A frozen wallet can sign or pay fees only for
messages in the hold module's allowed_msgs list (by default, closing deployments
and leases). Staking and distribution payouts are held, and incoming transfers
are restricted. Inspect the current rules with "akt query hold params".

Use --generate-only to prepare an unsigned transaction without freezing anything.`,
		Example: `  akt tx hold freeze --from mykey
  akt tx hold freeze --from mykey --generate-only -o json`,
		Args:              cobra.NoArgs,
		PersistentPreRunE: TxPersistentPreRunE,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cctx, err := GetClientTxContext(cmd)
			if err != nil {
				return err
			}
			msg := &types.MsgFreeze{Address: cctx.GetFromAddress().String()}
			if err := msg.ValidateBasic(); err != nil {
				return err
			}

			cl := MustClientFromContext(cmd.Context())
			resp, err := cl.Tx().BroadcastMsgs(cmd.Context(), []sdk.Msg{msg})
			if err != nil {
				return err
			}
			return pretty.PrintTxResult(cmd, cl.ClientContext(), resp, msg)
		},
	}
	cflags.AddTxFlagsToCmd(cmd)
	return cmd
}

// GetTxHoldProposeParamsCmd submits a governance proposal replacing hold parameters.
func GetTxHoldProposeParamsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "propose-params <params.json>",
		Short: "Propose a complete replacement of hold parameters through governance",
		Long: `Submit a governance proposal containing MsgUpdateParams. The JSON file must
contain the complete parameter object printed by "akt query hold params -o json".
The allowed_msgs list replaces the current list; an empty list allows no messages.
Parameters change only after governance passes and executes the proposal.`,
		Example: `  akt query hold params -o json > hold-params.json
  # Edit hold-params.json, then submit it:
  akt tx hold propose-params hold-params.json --deposit 50000000uakt --from mykey`,
		Args:              cobra.ExactArgs(1),
		PersistentPreRunE: TxPersistentPreRunE,
		RunE: func(cmd *cobra.Command, args []string) error {
			authority, err := moduleProposalAuthority(cmd)
			if err != nil {
				return err
			}
			raw, err := os.ReadFile(args[0])
			if err != nil {
				return fmt.Errorf("read hold parameters: %w", err)
			}

			cl := MustClientFromContext(cmd.Context())
			var params types.Params
			if err := cl.ClientContext().Codec.UnmarshalJSON(raw, &params); err != nil {
				return fmt.Errorf("parse hold parameters %s: %w", args[0], err)
			}
			msg := &types.MsgUpdateParams{
				Authority: authority,
				Params:    params,
			}
			return submitModuleProposal(cmd, cl, msg,
				"Update hold parameters",
				"Replace the hold module's allowed message list.")
		},
	}
	cflags.AddModuleProposalFlags(cmd, DefaultGovAuthority.String())
	return cmd
}
