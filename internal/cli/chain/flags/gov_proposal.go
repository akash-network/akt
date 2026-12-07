package flags

import (
	"github.com/spf13/cobra"

	flagdefs "pkg.akt.dev/akt/internal/flags"
)

// AddModuleProposalFlags adds the governance proposal flags shared by the
// module propose-* commands, plus the standard transaction flags.
func AddModuleProposalFlags(cmd *cobra.Command, govAuthority string) {
	flags := cmd.Flags()
	flags.String(flagdefs.FlagTitle, "", "Proposal title (default: a description of the action)")
	flags.String(flagdefs.FlagSummary, "", "Proposal summary (default: a description of the action)")
	flags.String(flagdefs.FlagDeposit, "", "Initial proposal deposit, for example 50000000uakt")
	flags.String(flagdefs.FlagAuthority, govAuthority, "Authority the proposed message names (default: the governance module account)")
	flags.Bool(flagdefs.FlagExpedite, false, "Submit as an expedited proposal: shorter voting period, higher threshold")
	AddTxFlagsToCmd(cmd)
}
