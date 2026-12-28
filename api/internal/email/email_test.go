package email_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/mail"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/email"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

func queue(t *testing.T, pool *pgxpool.Pool, m email.Message) {
	t.Helper()
	require.NoError(t, email.Queue(t.Context(), store.New(pool), m, time.Minute))
}

func waiting(t *testing.T, pool *pgxpool.Pool) int {
	t.Helper()
	return testdb.QueryOne[int](t, pool, `SELECT count(*) FROM emails`)
}

func newAddress() string { return uuid.New().String() + "@example.com" }

var sender = mail.Address{Name: "SeatGate", Address: "tickets@seatgate.example"}

func smtpAt(address string) email.SMTP {
	return email.NewSMTP(email.SMTPConfig{Addr: address, From: sender})
}

func outbox(pool *pgxpool.Pool, address string) *email.Outbox {
	return email.NewOutbox(pool, smtpAt(address), slog.New(slog.DiscardHandler))
}

func TestAnEmailArrivesOnceAndIsThenForgotten(t *testing.T) {
	pool, to := testdb.OwnPool(t), newAddress()
	long := "A line that is much longer than the 76 characters that quoted-printable allows, with ₹ and ünïcode = fine."
	queue(t, pool, email.Message{To: to, Subject: "Grüße from SeatGate", Text: long + "\n.\nThe end", HTML: "<p>" + long + "</p>"})

	o := outbox(pool, testdb.MailServer(t))
	require.NoError(t, o.Work(t.Context()))
	require.NoError(t, o.Work(t.Context()))

	mails := testdb.MailTo(t, to)
	require.Len(t, mails, 1)
	require.Equal(t, "Grüße from SeatGate", mails[0].Subject)
	require.Equal(t, "SeatGate", mails[0].From.Name)
	require.Contains(t, mails[0].Text, long)
	require.Contains(t, mails[0].Text, "The end")
	require.Contains(t, mails[0].HTML, "<p>"+long+"</p>")
	require.NotEmpty(t, mails[0].MessageID)
	require.Zero(t, waiting(t, pool), "it can have a code in it")
}

func TestAnEmailBringsItsPictures(t *testing.T) {
	pool, to := testdb.OwnPool(t), newAddress()
	large := bytes.Repeat([]byte("not really a png \x00\xff"), 100) // more than one line of base64
	images := []email.Image{{Name: "ticket-1", PNG: large}, {Name: "ticket-2", PNG: []byte("\x89PNG")}}
	html := `<img src="` + string(images[0].Source()) + `"><img src="` + string(images[1].Source()) + `">`
	queue(t, pool, email.Message{To: to, Subject: "Pictures", Text: "Two pictures", HTML: html, Images: images})
	require.NoError(t, outbox(pool, testdb.MailServer(t)).Work(t.Context()))

	mails := testdb.MailTo(t, to)
	require.Len(t, mails, 1)
	require.Contains(t, mails[0].Text, "Two pictures")
	require.Contains(t, mails[0].HTML, "<img")
	require.Len(t, mails[0].Inline, 2)
	for i, inline := range mails[0].Inline {
		require.Equal(t, "image/png", inline.ContentType)
		require.Equal(t, images[i].Name+".png", inline.FileName)
		require.Equal(t, string(images[i].Source()), "cid:"+inline.ContentID)
		require.Equal(t, images[i].PNG, testdb.Picture(t, mails[0], inline))
	}
}

func TestSeveralWorkersSendEachEmailOnce(t *testing.T) {
	pool := testdb.OwnPool(t)
	addresses := make([]string, 60)
	for i := range addresses {
		addresses[i] = newAddress()
		queue(t, pool, email.Message{To: addresses[i], Subject: "Hello", Text: "Hello", HTML: "Hello"})
	}
	var workers sync.WaitGroup
	for range 4 {
		workers.Go(func() {
			o := outbox(pool, testdb.MailServer(t))
			for range 3 {
				if err := o.Work(t.Context()); err != nil {
					t.Error(err)
				}
			}
		})
	}
	workers.Wait()
	for _, to := range addresses {
		require.Len(t, testdb.MailTo(t, to), 1)
	}
}

func TestAnEmailWaitsUntilTheMailServerIsBack(t *testing.T) {
	pool, to := testdb.OwnPool(t), newAddress()
	queue(t, pool, email.Message{To: to, Subject: "Hello", Text: "Hello", HTML: "Hello"})
	var logs bytes.Buffer
	down := email.NewOutbox(pool, smtpAt("127.0.0.1:1"), slog.New(slog.NewJSONHandler(&logs, nil)))
	require.NoError(t, down.Work(t.Context()))
	require.Equal(t, 1, waiting(t, pool))
	require.NotEmpty(t, testdb.QueryOne[string](t, pool, `SELECT last_error FROM emails`))
	require.Contains(t, logs.String(), "email not sent")
	require.NotContains(t, logs.String(), to)

	up := outbox(pool, testdb.MailServer(t))
	require.NoError(t, up.Work(t.Context()))
	require.Empty(t, testdb.MailTo(t, to), "it is not due yet")
	testdb.Exec(t, pool, `UPDATE emails SET next_attempt_at = now()`)
	require.NoError(t, up.Work(t.Context()))
	require.Len(t, testdb.MailTo(t, to), 1)
}

func TestASilentMailServerDoesNotHangTheWorker(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0") // connects, but nobody ever says anything
	require.NoError(t, err)
	defer ln.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	err = smtpAt(ln.Addr().String()).Send(ctx, uuid.New(), email.Message{To: "a@example.com"})
	require.Error(t, err)
	require.Less(t, time.Since(start), 2*time.Second)
}

func TestOneBadEmailDoesNotStopTheOthers(t *testing.T) {
	pool := testdb.OwnPool(t)
	queue(t, pool, email.Message{To: "bad@example.com"})
	queue(t, pool, email.Message{To: "good@example.com"})
	var mu sync.Mutex
	var sent []string
	o := email.NewOutbox(pool, senderFunc(func(_ context.Context, _ uuid.UUID, m email.Message) error {
		if m.To == "bad@example.com" {
			return errors.New("no such person")
		}
		mu.Lock()
		defer mu.Unlock()
		sent = append(sent, m.To)
		return nil
	}), slog.New(slog.DiscardHandler))
	require.NoError(t, o.Work(t.Context()))
	require.Equal(t, []string{"good@example.com"}, sent)
	require.Equal(t, "bad@example.com", testdb.QueryOne[string](t, pool, `SELECT recipient FROM emails`))
}

type senderFunc func(context.Context, uuid.UUID, email.Message) error

func (f senderFunc) Send(ctx context.Context, id uuid.UUID, m email.Message) error {
	return f(ctx, id, m)
}

func TestAnExpiredEmailIsDeletedAndNotSent(t *testing.T) {
	pool, to := testdb.OwnPool(t), newAddress()
	queue(t, pool, email.Message{To: to, Subject: "Old", Text: "Old", HTML: "Old"})
	testdb.Exec(t, pool, `UPDATE emails SET expires_at = now()`)
	queue(t, pool, email.Message{To: newAddress(), Subject: "New", Text: "New", HTML: "New"})
	o := outbox(pool, testdb.MailServer(t))
	deleted, err := o.DeleteExpired(t.Context())
	require.NoError(t, err)
	require.EqualValues(t, 1, deleted)
	require.NoError(t, o.Work(t.Context()))
	require.Empty(t, testdb.MailTo(t, to))
	require.Zero(t, waiting(t, pool))
}
