package payment_test

import (
	"bytes"
	"context"
	"errors"
	"image/png"
	"log/slog"
	"net/mail"
	"testing"
	"uuid"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/booking"
	"github.com/jainishbharti05/seatgate/api/internal/email"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

func TestABookingSendsItsTickets(t *testing.T) {
	s := newShop(t)
	codes := ticket.NewCodes([]byte("a key that only this test uses"))
	s.payments.OnConfirmed = booking.NewConfirmation(codes, "https://tickets.example").Queue
	testdb.Exec(t, s.pool, `UPDATE titles SET name = 'Rain & Songs', tmdb_id = 7`)
	testdb.Exec(t, s.pool, `UPDATE events SET starts_at = '2090-06-15 14:00Z'`) // 19:30 in Mumbai

	user, h, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	require.NoError(t, s.payments.ProcessWebhooks(t.Context()))
	require.Equal(t, 0, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM tickets`), "the money isn't taken yet")
	require.Equal(t, 0, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM emails`))
	for range 3 { // everything again must not send a second one
		s.work()
		s.later()
		s.deliver(authorized)
	}
	require.Equal(t, bookedAndPaid, s.state(h))
	testdb.RequireCleanAudits(t, s.pool)
	require.Equal(t, 1, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM emails`))

	outbox := email.NewOutbox(s.pool, email.NewSMTP(email.SMTPConfig{
		Addr: testdb.MailServer(t), From: mail.Address{Address: "tickets@seatgate.example"},
	}), slog.New(slog.DiscardHandler))
	require.NoError(t, outbox.Work(t.Context()))
	mails := testdb.MailTo(t, testdb.QueryOne[string](t, s.pool, `SELECT email FROM users WHERE id = $1`, user))
	require.Len(t, mails, 1)
	m := mails[0]
	require.Equal(t, "Your tickets for Rain & Songs", m.Subject)
	bookingID := testdb.QueryOne[uuid.UUID](t, s.pool, `SELECT id FROM bookings`)
	for _, body := range []string{m.Text, m.HTML} {
		require.Contains(t, body, "Hall, Mumbai")
		require.Contains(t, body, "Thursday 15 June 2090, 7:30 PM, local time")
		require.Contains(t, body, "Row A, seat 1")
		require.Contains(t, body, "Row A, seat 2")
		require.Contains(t, body, "Paid: $100.00")
		require.Contains(t, body, "https://tickets.example/orders/"+bookingID.String())
		require.Contains(t, body, "not endorsed or certified by TMDB")
	}
	require.Contains(t, m.HTML, "Rain &amp; Songs")
	require.Contains(t, m.HTML, "#94306f", "the colour of a concert")
	require.NotContains(t, m.HTML, "ZgotmplZ", "what html/template writes when it refuses a value")

	require.Len(t, m.Inline, 2)
	for i, inline := range m.Inline {
		img, err := png.Decode(bytes.NewReader(testdb.Picture(t, m, inline)))
		require.NoError(t, err)
		bitmap, err := gozxing.NewBinaryBitmapFromImage(img)
		require.NoError(t, err)
		read, err := qrcode.NewQRCodeReader().Decode(bitmap, nil)
		require.NoError(t, err)
		id, err := codes.Parse(read.GetText())
		require.NoError(t, err)
		require.Equal(t, h.SeatIDs[i], testdb.QueryOne[int64](t, s.pool, `SELECT seat_id FROM tickets WHERE id = $1`, id))
		require.Contains(t, m.HTML, "cid:"+inline.ContentID)
		require.Contains(t, m.HTML, ticket.Spaced(read.GetText()))
		require.Contains(t, m.Text, ticket.Spaced(read.GetText()))
	}
}

func TestABookingIsConfirmedOnlyTogetherWithItsEmail(t *testing.T) {
	s := newShop(t)
	s.payments.OnConfirmed = func(context.Context, *store.Queries, uuid.UUID) error { return errors.New("no email today") }
	_, h, ref := s.checkout()
	require.NoError(t, s.fake.Pay(ref))
	s.deliver(authorized)
	s.work()
	require.Equal(t, [3]string{"booked", "pending_capture", "capture_pending"}, s.state(h))
	require.Equal(t, 0, testdb.QueryOne[int](t, s.pool, `SELECT count(*) FROM tickets`))

	calls := 0
	s.payments.OnConfirmed = func(context.Context, *store.Queries, uuid.UUID) error { calls++; return nil }
	s.later()
	s.work()
	s.later()
	s.work()
	require.Equal(t, bookedAndPaid, s.state(h))
	require.Equal(t, 1, calls)
	testdb.RequireCleanAudits(t, s.pool)
}
