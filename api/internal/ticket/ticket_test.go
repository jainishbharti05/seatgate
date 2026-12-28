package ticket_test

import (
	"bytes"
	"image/png"
	"strings"
	"testing"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

const largestID = 1<<48 - 1

var codes = ticket.NewCodes([]byte("a key that only this test uses"))

func TestACodeLeadsBackToItsTicket(t *testing.T) {
	for _, id := range []int64{0, 1, 123456789, largestID} {
		code := codes.Code(id)
		require.Regexp(t, "^[0-9A-HJKMNP-TV-Z]{16}$", code)
		got, err := codes.Parse(code)
		require.NoError(t, err)
		require.Equal(t, id, got)
	}
	require.NotEqual(t, codes.Code(1), codes.Code(2))
}

func TestACodeCanBeTypedCarelessly(t *testing.T) {
	const id = 4_398_046_511_137 // its code has a 0 and a 1
	code := codes.Code(id)
	require.Contains(t, code, "0")
	require.Contains(t, code, "1")
	for _, typed := range []string{
		ticket.Spaced(code),
		strings.ToLower(ticket.Spaced(code)),
		strings.ReplaceAll(ticket.Spaced(code), " ", "-"),
		strings.NewReplacer("0", "O", "1", "I").Replace(code),
		strings.NewReplacer("0", "o", "1", "l").Replace(code),
	} {
		got, err := codes.Parse(typed)
		require.NoError(t, err, typed)
		require.EqualValues(t, id, got)
	}
}

func TestOtherCodesAreRefused(t *testing.T) {
	code := codes.Code(42)
	for i := range code { // one wrong character, anywhere
		other := "A"
		if code[i] == 'A' {
			other = "B"
		}
		_, err := codes.Parse(code[:i] + other + code[i+1:])
		require.ErrorIs(t, err, ticket.ErrInvalidCode)
	}
	for _, bad := range []string{"", "0", code[:15], code + "0", code + code, "ÄÖÜ!", ticket.NewCodes([]byte("another key")).Code(42)} {
		_, err := codes.Parse(bad)
		require.ErrorIs(t, err, ticket.ErrInvalidCode, bad)
	}
}

// Another library has to read the picture, because the one that drew it would
// agree with its own mistakes.
func TestAScannerReadsTheQRCode(t *testing.T) {
	for _, id := range []int64{0, 987654321, largestID} {
		q, err := ticket.NewQR(codes.Code(id))
		require.NoError(t, err)
		require.Len(t, q.Rows(), 21)
		require.True(t, strings.HasPrefix(q.Rows()[0], "11111110"), "it starts with a corner square")

		img, err := png.Decode(bytes.NewReader(q.PNG()))
		require.NoError(t, err)
		bitmap, err := gozxing.NewBinaryBitmapFromImage(img)
		require.NoError(t, err)
		read, err := qrcode.NewQRCodeReader().Decode(bitmap, nil)
		require.NoError(t, err)
		require.Equal(t, codes.Code(id), read.GetText())
	}
}
