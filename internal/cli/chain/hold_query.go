package cli

import (
	"fmt"
	"math"
	"strconv"

	sdkclient "github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	grpctypes "github.com/cosmos/cosmos-sdk/types/grpc"
	sdkquery "github.com/cosmos/cosmos-sdk/types/query"
	"github.com/spf13/cobra"
	"google.golang.org/grpc/metadata"

	cflags "pkg.akt.dev/akt/internal/cli/chain/flags"
	flagdefs "pkg.akt.dev/akt/internal/flags"
	"pkg.akt.dev/akt/internal/output/pretty"
	types "pkg.akt.dev/go/node/hold/v1"
)

// GetQueryHoldCmd returns all hold module queries.
func GetQueryHoldCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     types.ModuleName,
		Short:   "Query held funds and wallet restrictions",
		Example: "  akt query hold params\n  akt query hold balance\n  akt query hold pending-wallets",
		RunE:    ValidateCmd,
	}
	cmd.AddCommand(
		GetQueryHoldParamsCmd(),
		GetQueryHoldPendingWalletsCmd(),
		GetQueryHoldBalanceCmd(),
		GetQueryHoldBalancesCmd(),
	)

	return cmd
}

// GetQueryHoldParamsCmd queries the complete hold parameter object.
func GetQueryHoldParamsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "params",
		Short:   "Query messages allowed for frozen wallets",
		Example: "  akt query hold params\n  akt query hold params -o json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cctx, err := getHoldQueryContext(cmd)
			if err != nil {
				return err
			}
			res, err := types.NewQueryClient(cctx).Params(cctx.CmdContext, &types.QueryParamsRequest{})
			if err != nil {
				return err
			}
			if err := requireQueryResponse("hold params", res); err != nil {
				return err
			}
			return pretty.PrintQueryResult(cmd, cctx, &res.Params)
		},
	}
	cflags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// GetQueryHoldPendingWalletsCmd lists wallets through the retained PendingWallets API.
func GetQueryHoldPendingWalletsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "pending-wallets",
		Short: "List wallets whose payouts are held (frozen on v2.4.0)",
		Long: `List one page of wallets whose payouts are held. On v2.4.0 these wallets
are permanently frozen, including those with no held coins. The API retains
the name pending-wallets. Continue with --page-key from the response, keeping
--height and --reverse unchanged for a consistent snapshot.`,
		Example: "  akt query hold pending-wallets\n  akt query hold pending-wallets --limit 50 --count-total -o json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			page, err := readHoldPageRequest(cmd)
			if err != nil {
				return err
			}
			cctx, err := getHoldQueryContext(cmd)
			if err != nil {
				return err
			}
			res, err := types.NewQueryClient(cctx).PendingWallets(cctx.CmdContext, &types.QueryPendingWalletsRequest{Pagination: page})
			if err != nil {
				return err
			}
			if err := requireQueryResponse("hold pending-wallets", res); err != nil {
				return err
			}
			return pretty.PrintQueryResult(cmd, cctx, res)
		},
	}
	cflags.AddQueryFlagsToCmd(cmd)
	cflags.AddPaginationFlagsToCmd(cmd, "pending wallets")
	return cmd
}

// GetQueryHoldBalanceCmd queries one wallet without conflating held coins and status.
func GetQueryHoldBalanceCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "balance [address]",
		Short: "Query held coins and payout restrictions for one wallet",
		Long: `Query an explicit wallet address, or the context's default account.
The response's pending flag indicates that payouts are held; on v2.4.0 it also
means the wallet is frozen. An empty balance does not mean the wallet is unfrozen.`,
		Example: "  akt query hold balance\n  akt query hold balance <wallet-address> -o json",
		Args: func(cmd *cobra.Command, args []string) error {
			if err := cobra.MaximumNArgs(1)(cmd, args); err != nil {
				return err
			}
			if len(args) == 1 {
				_, err := sdk.AccAddressFromBech32(args[0])
				return err
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			cctx, err := getHoldQueryContext(cmd)
			if err != nil {
				return err
			}
			var address string
			if len(args) == 1 {
				address = args[0]
			} else {
				address, err = resolveDefaultAccountAddress(cctx)
				if err != nil {
					return err
				}
			}
			if address == "" {
				return fmt.Errorf("hold balance requires an address or a configured default account")
			}
			if _, err := sdk.AccAddressFromBech32(address); err != nil {
				return fmt.Errorf("invalid hold wallet address: %w", err)
			}

			res, err := types.NewQueryClient(cctx).Balance(cctx.CmdContext, &types.QueryBalanceRequest{Address: address})
			if err != nil {
				return err
			}
			if err := requireQueryResponse("hold balance", res); err != nil {
				return err
			}
			if res.Balance.Address != address {
				return fmt.Errorf("hold balance query returned malformed node response: wallet address mismatch")
			}
			if err := res.Balance.Coins.Validate(); err != nil {
				return fmt.Errorf("hold balance query returned malformed coins: %w", err)
			}
			return pretty.PrintQueryResult(cmd, cctx, res)
		},
	}
	cflags.AddQueryFlagsToCmd(cmd)
	return cmd
}

// GetQueryHoldBalancesCmd lists held balances across the network.
func GetQueryHoldBalancesCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "balances",
		Short: "List held balances for all wallets",
		Long: `List one page of held balances across the network. Continue with --page-key
from the response, keeping --height and --reverse unchanged for a consistent snapshot.
Use pending-wallets to include frozen wallets that have no held coins.`,
		Example: "  akt query hold balances\n  akt query hold balances --limit 50 --count-total -o json",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			page, err := readHoldPageRequest(cmd)
			if err != nil {
				return err
			}
			cctx, err := getHoldQueryContext(cmd)
			if err != nil {
				return err
			}
			res, err := types.NewQueryClient(cctx).Balances(cctx.CmdContext, &types.QueryBalancesRequest{Pagination: page})
			if err != nil {
				return err
			}
			if err := requireQueryResponse("hold balances", res); err != nil {
				return err
			}
			for _, balance := range res.Balances {
				if _, err := sdk.AccAddressFromBech32(balance.Address); err != nil {
					return fmt.Errorf("hold balances query returned malformed wallet address: %w", err)
				}
				if err := balance.Coins.Validate(); err != nil {
					return fmt.Errorf("hold balances query returned malformed coins: %w", err)
				}
			}
			return pretty.PrintQueryResult(cmd, cctx, res)
		},
	}
	cflags.AddQueryFlagsToCmd(cmd)
	cflags.AddPaginationFlagsToCmd(cmd, "held balances")
	return cmd
}

func readHoldPageRequest(cmd *cobra.Command) (*sdkquery.PageRequest, error) {
	pageNumber, _ := cmd.Flags().GetUint64(flagdefs.FlagPage)
	limit, _ := cmd.Flags().GetUint64(flagdefs.FlagLimit)
	if pageNumber > 1 && limit == 0 {
		return nil, fmt.Errorf("pagination --page requires a positive --limit")
	}
	if pageNumber > 1 && limit > math.MaxUint64/(pageNumber-1) {
		return nil, fmt.Errorf("pagination offset exceeds uint64")
	}
	page, err := ReadPageRequest(cmd.Flags())
	if err != nil {
		return nil, err
	}
	if page.Offset > 0 && len(page.Key) > 0 {
		return nil, fmt.Errorf("--page-key cannot be combined with --offset or --page")
	}
	return page, nil
}

// getHoldQueryContext retains historical height on both ABCI and direct gRPC.
// The SDK context forwards a gRPC request without adding height metadata.
func getHoldQueryContext(cmd *cobra.Command) (sdkclient.Context, error) {
	cctx, err := GetClientQueryContext(cmd)
	if err != nil {
		return cctx, err
	}
	if cctx.Height < 0 {
		return cctx, fmt.Errorf("query height must not be negative")
	}
	ctx := cmd.Context()
	if cctx.Height > 0 {
		md, _ := metadata.FromOutgoingContext(ctx)
		md = md.Copy()
		md.Set(grpctypes.GRPCBlockHeightHeader, strconv.FormatInt(cctx.Height, 10))
		ctx = metadata.NewOutgoingContext(ctx, md)
	}
	verboseQueryEndpoint(cmd, cctx)
	return cctx.WithCmdContext(ctx), nil
}
