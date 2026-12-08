package cli

import (
	"fmt"
	"strings"

	sdk "github.com/cosmos/cosmos-sdk/types"
	v1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	"github.com/spf13/cobra"

	flagdefs "pkg.akt.dev/akt/internal/flags"
	"pkg.akt.dev/akt/internal/output/pretty"
	aclient "pkg.akt.dev/go/node/client"
)

// moduleProposalAuthority returns the authority a proposed module message names.
func moduleProposalAuthority(cmd *cobra.Command) (string, error) {
	authority, err := cmd.Flags().GetString(flagdefs.FlagAuthority)
	if err != nil {
		return "", err
	}

	if _, err := sdk.AccAddressFromBech32(authority); err != nil {
		return "", fmt.Errorf("invalid authority %q: %w", authority, err)
	}

	return authority, nil
}

type moduleProposalMessage interface {
	sdk.Msg
	sdk.HasValidateBasic
}

// submitModuleProposal wraps one module message in a governance proposal signed
// by the selected account and broadcasts it through the logged chain client.
// Title and summary fall back to a description of the action.
func submitModuleProposal(cmd *cobra.Command, cl aclient.Client, msg moduleProposalMessage, defaultTitle, defaultSummary string) error {
	if msg == nil {
		return fmt.Errorf("build governance proposal: missing message")
	}
	if err := msg.ValidateBasic(); err != nil {
		return err
	}

	title, err := cmd.Flags().GetString(flagdefs.FlagTitle)
	if err != nil {
		return err
	}
	if strings.TrimSpace(title) == "" {
		title = defaultTitle
	}

	summary, err := cmd.Flags().GetString(flagdefs.FlagSummary)
	if err != nil {
		return err
	}
	if strings.TrimSpace(summary) == "" {
		summary = defaultSummary
	}

	depositArg, err := cmd.Flags().GetString(flagdefs.FlagDeposit)
	if err != nil {
		return err
	}

	deposit, err := sdk.ParseCoinsNormalized(depositArg)
	if err != nil {
		return fmt.Errorf("invalid proposal deposit %q: %w", depositArg, err)
	}

	expedite, err := cmd.Flags().GetBool(flagdefs.FlagExpedite)
	if err != nil {
		return err
	}

	cctx, err := GetClientTxContext(cmd)
	if err != nil {
		return err
	}

	proposal, err := v1.NewMsgSubmitProposal([]sdk.Msg{msg}, deposit, cctx.GetFromAddress().String(), "", title, summary, expedite)
	if err != nil {
		return fmt.Errorf("build governance proposal: %w", err)
	}

	resp, err := cl.Tx().BroadcastMsgs(cmd.Context(), []sdk.Msg{proposal})
	if err != nil {
		return err
	}

	return pretty.PrintTxResult(cmd, cl.ClientContext(), resp, proposal)
}
