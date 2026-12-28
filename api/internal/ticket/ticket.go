// Package ticket makes the code on a ticket, as text and as a QR code.
package ticket

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"

	"rsc.io/qr"
)

// ErrInvalidCode means that we never made this code, or that it has a typo.
var ErrInvalidCode = errors.New("not a valid ticket code")

const (
	idBytes = 6 // the id has 48 bits, which a constraint on tickets checks
	// 4 bytes are few for a signature, but nobody can test a guess without asking
	// us, and they would have to guess the id as well. Together they fit the
	// smallest QR code, and people can type them. See docs/adr/0017.
	signatureBytes = 4
	codeLength     = (idBytes + signatureBytes) * 8 / 5
)

// encoding is Crockford's base32. It has no I, L, O and U, which look like other
// characters or turn codes into words.
var encoding = base32.NewEncoding("0123456789ABCDEFGHJKMNPQRSTVWXYZ").WithPadding(base32.NoPadding)

// normalize undoes what people do when they type a code.
var normalize = strings.NewReplacer(" ", "", "-", "", "O", "0", "I", "1", "L", "1")

// Codes makes and checks codes with one key. With another key, every ticket that
// was given out stops working.
type Codes struct{ key []byte }

func NewCodes(key []byte) Codes { return Codes{key} }

// Code returns the 16 characters on a ticket: its id and a signature. It says
// nothing about the person, the show or the seat.
func (c Codes) Code(ticketID int64) string {
	var id [8]byte
	binary.BigEndian.PutUint64(id[:], uint64(ticketID))
	return encoding.EncodeToString(c.sign(id[8-idBytes:]))
}

// sign returns the id with its signature after it.
func (c Codes) sign(id []byte) []byte {
	mac := hmac.New(sha256.New, c.key)
	mac.Write([]byte("ticket\x00"))
	mac.Write(id)
	return append(id[:idBytes:idBytes], mac.Sum(nil)[:signatureBytes]...)
}

// Parse returns the id in a code, or ErrInvalidCode. It doesn't know whether the
// ticket is still good, only that it is one of ours.
func (c Codes) Parse(code string) (ticketID int64, err error) {
	code = normalize.Replace(strings.ToUpper(code))
	signed, err := encoding.DecodeString(code)
	// The decoder ignores some characters at the end, so the length counts too.
	if err != nil || len(code) != codeLength || !hmac.Equal(signed, c.sign(signed[:idBytes])) {
		return 0, ErrInvalidCode
	}
	var id [8]byte
	copy(id[8-idBytes:], signed)
	return int64(binary.BigEndian.Uint64(id[:])), nil
}

// Spaced splits a code into groups of four, for people to read.
func Spaced(code string) string {
	return code[:4] + " " + code[4:8] + " " + code[8:12] + " " + code[12:]
}

// QR is the picture of a code: 21 by 21 squares. A quarter of it can be dirty or
// covered, and scanners can still read it.
type QR struct{ code *qr.Code }

func NewQR(code string) (QR, error) {
	c, err := qr.Encode(code, qr.Q)
	if err != nil {
		return QR{}, fmt.Errorf("make QR code: %w", err)
	}
	return QR{c}, nil
}

// Rows returns the squares from top to bottom, "1" for a black one. Whoever draws
// them has to leave a white edge of 4 squares.
func (q QR) Rows() []string {
	rows := make([]string, q.code.Size)
	for y := range rows {
		row := make([]byte, q.code.Size)
		for x := range row {
			row[x] = '0'
			if q.code.Black(x, y) {
				row[x] = '1'
			}
		}
		rows[y] = string(row)
	}
	return rows
}

// PNG returns the picture as a file, with the white edge.
func (q QR) PNG() []byte { return q.code.PNG() }
