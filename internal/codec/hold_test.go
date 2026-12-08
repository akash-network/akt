package codec_test

import (
	"bytes"
	"context"
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	signingtypes "github.com/cosmos/cosmos-sdk/types/tx/signing"
	authsigning "github.com/cosmos/cosmos-sdk/x/auth/signing"
	"github.com/stretchr/testify/require"

	"pkg.akt.dev/akt/internal/codec"
	types "pkg.akt.dev/go/node/hold/v1"
)

func TestHoldMessagesRoundTripAndResolveSigners(t *testing.T) {
	encoding := codec.MakeEncodingConfig()
	address := sdk.AccAddress(bytes.Repeat([]byte{7}, 20))
	for _, msg := range []sdk.Msg{
		&types.MsgFreeze{Address: address.String()},
		&types.MsgUpdateParams{
			Authority: address.String(),
			Params:    types.DefaultParams(),
		},
	} {
		t.Run(sdk.MsgTypeURL(msg), func(t *testing.T) {
			builder := encoding.TxConfig.NewTxBuilder()
			require.NoError(t, builder.SetMsgs(msg))
			raw, err := encoding.TxConfig.TxJSONEncoder()(builder.GetTx())
			require.NoError(t, err)
			decoded, err := encoding.TxConfig.TxJSONDecoder()(raw)
			require.NoError(t, err)
			require.Equal(t, []sdk.Msg{msg}, decoded.GetMsgs())
			msgsV2, err := decoded.GetMsgsV2()
			require.NoError(t, err)
			signers, err := encoding.TxConfig.SigningContext().GetSigners(msgsV2[0])
			require.NoError(t, err)
			require.Equal(t, [][]byte{address}, signers)
			for _, mode := range []signingtypes.SignMode{
				signingtypes.SignMode_SIGN_MODE_DIRECT,
				signingtypes.SignMode_SIGN_MODE_LEGACY_AMINO_JSON,
			} {
				signBytes, err := authsigning.GetSignBytesAdapter(context.Background(), encoding.TxConfig.SignModeHandler(),
					mode, authsigning.SignerData{
						Address: address.String(),
						ChainID: "hold-test",
					}, builder.GetTx())
				require.NoError(t, err)
				require.NotEmpty(t, signBytes)
			}
		})
	}
}
