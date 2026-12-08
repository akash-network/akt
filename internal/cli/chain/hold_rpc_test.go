package cli

import (
	"bytes"
	"context"
	"testing"

	abci "github.com/cometbft/cometbft/abci/types"
	cmtbytes "github.com/cometbft/cometbft/libs/bytes"
	rpcclient "github.com/cometbft/cometbft/rpc/client"
	rpcclientmock "github.com/cometbft/cometbft/rpc/client/mock"
	coretypes "github.com/cometbft/cometbft/rpc/core/types"
	"github.com/stretchr/testify/require"

	types "pkg.akt.dev/go/node/hold/v1"
)

type holdRPCProbe struct {
	rpcclientmock.Client
	path   string
	data   []byte
	height int64
	value  []byte
}

func (p *holdRPCProbe) ABCIQueryWithOptions(_ context.Context, path string, data cmtbytes.HexBytes, opts rpcclient.ABCIQueryOptions) (*coretypes.ResultABCIQuery, error) {
	p.path = path
	p.data = data
	p.height = opts.Height
	return &coretypes.ResultABCIQuery{
		Response: abci.ResponseQuery{
			Value:  p.value,
			Height: opts.Height,
		},
	}, nil
}

func TestHoldBalancePreservesABCIPathHeightAndIdentity(t *testing.T) {
	fixture := newModuleTxFixture()
	response := &types.QueryBalanceResponse{
		Balance: types.Balance{Address: fixture.from.String()},
		Pending: true,
	}
	value, err := response.Marshal()
	require.NoError(t, err)
	probe := &holdRPCProbe{value: value}
	cctx := fixture.cctx.WithClient(probe)
	var out bytes.Buffer
	require.NoError(t, executeHoldQuery(t, cctx, &out, "balance", "--height", "97", "-o", "json"))
	require.Equal(t, "/akash.hold.v1.Query/Balance", probe.path)
	require.EqualValues(t, 97, probe.height)
	var request types.QueryBalanceRequest
	require.NoError(t, request.Unmarshal(probe.data))
	require.Equal(t, fixture.from.String(), request.Address)
	require.Contains(t, out.String(), `"pending":true`)
}
