package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	sdkclient "github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	sdkquery "github.com/cosmos/cosmos-sdk/types/query"
	govv1 "github.com/cosmos/cosmos-sdk/x/gov/types/v1"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
	"gopkg.in/yaml.v3"

	"pkg.akt.dev/akt/internal/actionlog"
	"pkg.akt.dev/akt/internal/output/pretty"
	types "pkg.akt.dev/go/node/hold/v1"
)

type holdQueryCall struct {
	request interface{}
	height  []string
}

type holdQueryServer struct {
	types.UnimplementedQueryServer
	calls    chan holdQueryCall
	params   types.Params
	wallets  []string
	balance  types.Balance
	balances []types.Balance
	pending  bool
	page     *sdkquery.PageResponse
	err      error
}

func (s *holdQueryServer) record(ctx context.Context, req interface{}) {
	md, _ := metadata.FromIncomingContext(ctx)
	s.calls <- holdQueryCall{
		request: req,
		height:  md.Get("x-cosmos-block-height"),
	}
}

func (s *holdQueryServer) Params(ctx context.Context, req *types.QueryParamsRequest) (*types.QueryParamsResponse, error) {
	s.record(ctx, req)
	return &types.QueryParamsResponse{Params: s.params}, s.err
}

func (s *holdQueryServer) PendingWallets(ctx context.Context, req *types.QueryPendingWalletsRequest) (*types.QueryPendingWalletsResponse, error) {
	s.record(ctx, req)
	return &types.QueryPendingWalletsResponse{
		Wallets:    s.wallets,
		Pagination: s.page,
	}, s.err
}

func (s *holdQueryServer) Balance(ctx context.Context, req *types.QueryBalanceRequest) (*types.QueryBalanceResponse, error) {
	s.record(ctx, req)
	return &types.QueryBalanceResponse{
		Balance: s.balance,
		Pending: s.pending,
	}, s.err
}

func (s *holdQueryServer) Balances(ctx context.Context, req *types.QueryBalancesRequest) (*types.QueryBalancesResponse, error) {
	s.record(ctx, req)
	return &types.QueryBalancesResponse{
		Balances:   s.balances,
		Pagination: s.page,
	}, s.err
}

func newHoldQueryContext(t *testing.T, server *holdQueryServer) sdkclient.Context {
	t.Helper()
	listener := bufconn.Listen(1024 * 1024)
	grpcServer := grpc.NewServer()
	types.RegisterQueryServer(grpcServer, server)
	go func() { _ = grpcServer.Serve(listener) }()
	conn, err := grpc.NewClient("passthrough:///hold-test",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return listener.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = conn.Close()
		grpcServer.Stop()
		_ = listener.Close()
	})
	return newModuleTxFixture().cctx.WithGRPCClient(conn).WithCmdContext(context.Background())
}

func executeHoldQuery(t *testing.T, cctx sdkclient.Context, writer io.Writer, args ...string) error {
	t.Helper()
	pretty.RegisterHoldQueryFormatters()
	cmd := GetQueryHoldCmd()
	cmd.SetContext(context.WithValue(context.Background(), ClientContextKey, &cctx))
	cmd.SetOut(writer)
	cmd.SetErr(io.Discard)
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs(args)
	return cmd.Execute()
}

func TestHoldQueriesUseGeneratedRPCsAndPreserveOutput(t *testing.T) {
	address := newModuleTxFixture().from.String()
	cursor := []byte{0, 255, 17}
	for _, command := range []string{"params", "pending-wallets", "balance", "balances"} {
		for _, format := range []string{"pretty", "json", "yaml"} {
			t.Run(command+"/"+format, func(t *testing.T) {
				server := &holdQueryServer{
					calls:   make(chan holdQueryCall, 1),
					params:  types.DefaultParams(),
					wallets: []string{address},
					balance: types.Balance{
						Address: address,
						Coins:   sdk.NewCoins(sdk.NewInt64Coin("uakt", 1_500_000)),
					},
					pending: true,
					page: &sdkquery.PageResponse{
						NextKey: cursor,
						Total:   9,
					},
				}
				server.balances = []types.Balance{server.balance}
				cctx := newHoldQueryContext(t, server)
				var out bytes.Buffer
				require.NoError(t, executeHoldQuery(t, cctx, &out, command, "-o", format, "--height", "42"))
				call := <-server.calls
				require.Equal(t, []string{"42"}, call.height)
				if command == "balance" {
					require.Equal(t, address, call.request.(*types.QueryBalanceRequest).Address)
				}
				if format == "pretty" {
					if command == "params" {
						for _, msg := range server.params.AllowedMsgs {
							require.Contains(t, out.String(), msg)
						}
					} else {
						require.Contains(t, out.String(), address)
					}
					if command == "balance" || command == "balances" {
						require.Contains(t, out.String(), "1.5 AKT")
					}
					return
				}
				var doc map[string]interface{}
				if format == "json" {
					require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
				} else {
					require.NoError(t, yaml.Unmarshal(out.Bytes(), &doc))
				}
				switch command {
				case "params":
					require.Equal(t, []interface{}{
						"/akash.deployment.v1beta4.MsgCloseDeployment",
						"/akash.market.v1beta5.MsgCloseLease",
					}, doc["allowed_msgs"])
				case "balance":
					require.Equal(t, true, doc["pending"])
					require.Equal(t, address, doc["balance"].(map[string]interface{})["address"])
				case "pending-wallets":
					require.Equal(t, []interface{}{address}, doc["wallets"])
				case "balances":
					require.Len(t, doc["balances"], 1)
				}
				if command == "pending-wallets" || command == "balances" {
					page := doc["pagination"].(map[string]interface{})
					require.Equal(t, base64.StdEncoding.EncodeToString(cursor), page["next_key"])
					require.Equal(t, "9", page["total"])
				}
			})
		}
	}
}

func TestHoldListPaginationReachesBothRPCs(t *testing.T) {
	for _, command := range []string{"pending-wallets", "balances"} {
		for _, cursor := range []bool{false, true} {
			t.Run(command+"/cursor="+strconv.FormatBool(cursor), func(t *testing.T) {
				server := &holdQueryServer{calls: make(chan holdQueryCall, 1)}
				cctx := newHoldQueryContext(t, server)
				args := []string{command, "--limit", "3", "--reverse", "--count-total"}
				want := &sdkquery.PageRequest{
					Limit:      3,
					Reverse:    true,
					CountTotal: true,
				}
				if cursor {
					want.Key = []byte{0, 255, 17}
					args = append(args, "--page-key", base64.StdEncoding.EncodeToString(want.Key))
				} else {
					want.Offset = 6
					args = append(args, "--page", "3")
				}
				require.NoError(t, executeHoldQuery(t, cctx, io.Discard, args...))
				call := <-server.calls
				switch request := call.request.(type) {
				case *types.QueryPendingWalletsRequest:
					require.Equal(t, want, request.Pagination)
				case *types.QueryBalancesRequest:
					require.Equal(t, want, request.Pagination)
				default:
					t.Fatalf("unexpected request %T", request)
				}
			})
		}
	}
}

func TestHoldQueriesRejectInvalidInputBeforeRPC(t *testing.T) {
	cases := [][]string{
		{"balance", "not-an-address"},
		{"balance", "first-address", "second-address"},
		{"balance"},
		{"params", "--height", "-1"},
		{"balances", "--page-key", "invalid"},
		{"pending-wallets", "--page-key", "AQ==", "--offset", "1"},
		{"balances", "--page", "2", "--offset", "1"},
		{"balances", "--page", "2", "--limit", "0"},
		{"balances", "--page", "18446744073709551615", "--limit", "100"},
		{"balances", "unexpected"},
	}
	for _, args := range cases {
		t.Run(strings.Join(args, "/"), func(t *testing.T) {
			server := &holdQueryServer{calls: make(chan holdQueryCall, 1)}
			cctx := newHoldQueryContext(t, server).WithFrom("").WithFromAddress(nil)
			var out bytes.Buffer
			require.Error(t, executeHoldQuery(t, cctx, &out, args...))
			require.Empty(t, out.String())
			require.Empty(t, server.calls)
		})
	}
}

func TestHoldQueriesRejectInvalidContextBeforeRPC(t *testing.T) {
	for _, command := range []string{"params", "pending-wallets", "balance", "balances"} {
		t.Run(command, func(t *testing.T) {
			server := &holdQueryServer{calls: make(chan holdQueryCall, 1)}
			cctx := newHoldQueryContext(t, server)
			var out bytes.Buffer
			err := executeHoldQuery(t, cctx, &out, command, "--node", "")
			require.ErrorContains(t, err, "--node cannot be empty")
			require.Empty(t, out.String())
			require.Empty(t, server.calls)
		})
	}
}

func TestHoldBalanceRejectsUnresolvableDefaultAccount(t *testing.T) {
	server := &holdQueryServer{calls: make(chan holdQueryCall, 1)}
	cctx := newHoldQueryContext(t, server).WithFrom("missing-key").WithFromAddress(nil).WithKeyring(nil)
	var out bytes.Buffer
	err := executeHoldQuery(t, cctx, &out, "balance")
	require.ErrorContains(t, err, `resolve default account "missing-key": keyring is unavailable`)
	require.Empty(t, out.String())
	require.Empty(t, server.calls)
}

func TestHoldBalanceExplicitAddressDoesNotResolveDefaultKey(t *testing.T) {
	address := newModuleTxFixture().owner.String()
	server := &holdQueryServer{
		calls:   make(chan holdQueryCall, 1),
		balance: types.Balance{Address: address},
		pending: true,
	}
	cctx := newHoldQueryContext(t, server).WithFrom("missing-key").WithFromAddress(nil).WithKeyring(nil)
	var out bytes.Buffer
	require.NoError(t, executeHoldQuery(t, cctx, &out, "balance", address, "-o", "json"))
	require.Equal(t, address, (<-server.calls).request.(*types.QueryBalanceRequest).Address)
	var doc struct {
		Pending bool `json:"pending"`
		Balance struct {
			Coins []interface{} `json:"coins"`
		} `json:"balance"`
	}
	require.NoError(t, json.Unmarshal(out.Bytes(), &doc))
	require.True(t, doc.Pending)
	require.Empty(t, doc.Balance.Coins)
}

func TestHoldQueriesPropagateTransportAndWriterFailures(t *testing.T) {
	for _, command := range []string{"params", "pending-wallets", "balance", "balances"} {
		t.Run(command, func(t *testing.T) {
			server := &holdQueryServer{
				calls: make(chan holdQueryCall, 2),
				err:   status.Error(codes.Unavailable, "hold unavailable"),
			}
			cctx := newHoldQueryContext(t, server)
			var out bytes.Buffer
			err := executeHoldQuery(t, cctx, &out, command)
			require.Equal(t, codes.Unavailable, status.Code(err))
			require.Empty(t, out.String())
		})
	}
	server := &holdQueryServer{
		calls:   make(chan holdQueryCall, 3),
		balance: types.Balance{Address: newModuleTxFixture().from.String()},
	}
	cctx := newHoldQueryContext(t, server)
	for _, format := range []string{"pretty", "json", "yaml"} {
		err := executeHoldQuery(t, cctx, holdErrorWriter{}, "balance", "-o", format)
		require.ErrorIs(t, err, io.ErrClosedPipe)
	}
}

type holdErrorWriter struct{}

func (holdErrorWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestHoldBalanceRejectsMissingOrWrongWallet(t *testing.T) {
	for _, address := range []string{"", newModuleTxFixture().owner.String()} {
		server := &holdQueryServer{
			calls:   make(chan holdQueryCall, 1),
			balance: types.Balance{Address: address},
		}
		var out bytes.Buffer
		err := executeHoldQuery(t, newHoldQueryContext(t, server), &out, "balance")
		require.ErrorContains(t, err, "wallet address mismatch")
		require.Empty(t, out.String())
	}
}

func TestHoldQueriesRejectMalformedBalances(t *testing.T) {
	address := newModuleTxFixture().from.String()
	duplicateCoins := sdk.Coins{
		sdk.NewInt64Coin("uakt", 1),
		sdk.NewInt64Coin("uakt", 2),
	}
	for _, test := range []struct {
		name    string
		command string
		balance types.Balance
		wantErr string
	}{
		{
			name:    "single balance with duplicate denominations",
			command: "balance",
			balance: types.Balance{
				Address: address,
				Coins:   duplicateCoins,
			},
			wantErr: "hold balance query returned malformed coins",
		},
		{
			name:    "list with invalid wallet",
			command: "balances",
			balance: types.Balance{Address: "not-an-address"},
			wantErr: "hold balances query returned malformed wallet address",
		},
		{
			name:    "list with duplicate denominations",
			command: "balances",
			balance: types.Balance{
				Address: address,
				Coins:   duplicateCoins,
			},
			wantErr: "hold balances query returned malformed coins",
		},
	} {
		for _, format := range []string{"pretty", "json", "yaml"} {
			t.Run(test.name+"/"+format, func(t *testing.T) {
				server := &holdQueryServer{
					calls:    make(chan holdQueryCall, 1),
					balance:  test.balance,
					balances: []types.Balance{test.balance},
				}
				var out bytes.Buffer
				err := executeHoldQuery(t, newHoldQueryContext(t, server), &out, test.command, "-o", format)
				require.ErrorContains(t, err, test.wantErr)
				require.Empty(t, out.String())
				require.Len(t, server.calls, 1)
			})
		}
	}
}

func holdTestDir(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	root := filepath.Join(filepath.Dir(file), "..", "..", "..", ".cache", "hold-tests")
	require.NoError(t, os.MkdirAll(root, 0700))
	dir, err := os.MkdirTemp(root, "case-")
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.RemoveAll(dir)) })
	return dir
}

func TestHoldFreezeUsesSignerAndPropagatesBroadcastFailure(t *testing.T) {
	fixture := newModuleTxFixture()
	capture := &moduleTxCapture{response: &sdk.TxResponse{TxHash: "FREEZE"}}
	require.NoError(t, runModuleTxHandler(t, fixture, GetTxHoldFreezeCmd(), capture, io.Discard))
	msg := requireSingleModuleMessage[*types.MsgFreeze](t, capture)
	require.Equal(t, fixture.from.String(), msg.Address)
	require.NoError(t, msg.ValidateBasic())

	fixture.cctx = fixture.cctx.WithFrom("").WithFromAddress(nil)
	capture = &moduleTxCapture{}
	require.Error(t, runModuleTxHandler(t, fixture, GetTxHoldFreezeCmd(), capture, io.Discard))
	require.Empty(t, capture.messages)

	wantErr := errors.New("broadcast unavailable")
	capture = &moduleTxCapture{err: wantErr}
	require.ErrorIs(t, runModuleTxHandler(t, newModuleTxFixture(), GetTxHoldFreezeCmd(), capture, io.Discard), wantErr)
}

func TestHoldTransactionsRejectInvalidConfigurationBeforeBroadcast(t *testing.T) {
	t.Run("invalid fee payer", func(t *testing.T) {
		cmd := GetTxHoldFreezeCmd()
		require.NoError(t, cmd.Flags().Set("fee-payer", "not-an-address"))
		capture := &moduleTxCapture{}
		var out bytes.Buffer
		err := runModuleTxHandler(t, newModuleTxFixture(), cmd, capture, &out)
		require.Error(t, err)
		require.Empty(t, capture.messages)
		require.Empty(t, out.String())
	})
	t.Run("invalid proposal authority", func(t *testing.T) {
		cmd := GetTxHoldProposeParamsCmd()
		require.NoError(t, cmd.Flags().Set("authority", "not-an-address"))
		capture := &moduleTxCapture{}
		var out bytes.Buffer
		err := runModuleTxHandler(t, newModuleTxFixture(), cmd, capture, &out, "unused.json")
		require.ErrorContains(t, err, "invalid authority")
		require.Empty(t, capture.messages)
		require.Empty(t, out.String())
	})
	t.Run("missing parameter file", func(t *testing.T) {
		file := filepath.Join(holdTestDir(t), "missing.json")
		capture := &moduleTxCapture{}
		var out bytes.Buffer
		err := runModuleTxHandler(t, newModuleTxFixture(), GetTxHoldProposeParamsCmd(), capture, &out, file)
		require.ErrorIs(t, err, os.ErrNotExist)
		require.ErrorContains(t, err, "read hold parameters")
		require.Empty(t, capture.messages)
		require.Empty(t, out.String())
	})
}

func TestHoldParameterProposalWrapsAndValidatesCompleteParams(t *testing.T) {
	for _, raw := range []string{
		`{"allowed_msgs":["/akash.deployment.v1beta4.MsgCloseDeployment","/akash.market.v1beta5.MsgCloseLease"]}`,
		`{"allowed_msgs":[]}`,
	} {
		fixture := newModuleTxFixture()
		file := filepath.Join(holdTestDir(t), "params.json")
		require.NoError(t, os.WriteFile(file, []byte(raw), 0600))
		cmd := GetTxHoldProposeParamsCmd()
		require.NoError(t, cmd.Flags().Set("deposit", "50000000uakt"))
		require.NoError(t, cmd.Flags().Set("title", "Hold policy"))
		require.NoError(t, cmd.Flags().Set("summary", "Allow selected messages"))
		require.NoError(t, cmd.Flags().Set("expedite", "true"))
		capture := &moduleTxCapture{response: &sdk.TxResponse{TxHash: "PROPOSE"}}
		require.NoError(t, runModuleTxHandler(t, fixture, cmd, capture, io.Discard, file))
		proposal := requireSingleModuleMessage[*govv1.MsgSubmitProposal](t, capture)
		require.Equal(t, fixture.from.String(), proposal.Proposer)
		require.Equal(t, "Hold policy", proposal.Title)
		require.Equal(t, "Allow selected messages", proposal.Summary)
		require.True(t, proposal.Expedited)
		require.Equal(t, sdk.NewCoins(sdk.NewInt64Coin("uakt", 50_000_000)), proposal.InitialDeposit)
		messages, err := proposal.GetMsgs()
		require.NoError(t, err)
		require.Len(t, messages, 1)
		msg := messages[0].(*types.MsgUpdateParams)
		require.Equal(t, DefaultGovAuthority.String(), msg.Authority)
		var params types.Params
		require.NoError(t, fixture.cctx.Codec.UnmarshalJSON([]byte(raw), &params))
		require.Equal(t, params, msg.Params)
	}
	for _, raw := range []string{
		`not json`,
		`{"allowed_msgs":["not-a-type-url"]}`,
		`{"allowed_msgs":["/cosmos.bank.v1beta1.MsgSend","/cosmos.bank.v1beta1.MsgSend"]}`,
		`{"allowed_msgs":["/cosmos.distribution.v1beta1.MsgSetWithdrawAddress"]}`,
	} {
		file := filepath.Join(holdTestDir(t), "invalid.json")
		require.NoError(t, os.WriteFile(file, []byte(raw), 0600))
		capture := &moduleTxCapture{}
		require.Error(t, runModuleTxHandler(t, newModuleTxFixture(), GetTxHoldProposeParamsCmd(), capture, io.Discard, file))
		require.Empty(t, capture.messages)
	}
}

func TestHoldFreezeUsesExistingActionLog(t *testing.T) {
	log, err := actionlog.Open(filepath.Join(holdTestDir(t), "actions.log"))
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, log.Close()) })
	fixture := newModuleTxFixture()
	tx := &loggingTxClient{
		tx: &moduleTxCapture{
			response: &sdk.TxResponse{
				TxHash: "HOLD-LOG",
				Height: 42,
			},
		},
		log:  log,
		cctx: fixture.cctx,
	}
	_, err = tx.BroadcastMsgs(context.Background(), []sdk.Msg{&types.MsgFreeze{Address: fixture.from.String()}})
	require.NoError(t, err)
	entries, err := log.Read(actionlog.Filter{})
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.Equal(t, "hold.MsgFreeze", entries[0].Action)
	require.Equal(t, "HOLD-LOG", entries[0].TxHash)
}
