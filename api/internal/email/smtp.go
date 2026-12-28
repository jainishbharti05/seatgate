package email

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"time"
	"uuid"
)

// from never gets an answer. The domain .example can't belong to anyone.
var from = mail.Address{Name: "SeatGate", Address: "tickets@seatgate.example"}

// SMTP sends to the mail server at addr without encryption or a password. That
// is right only for one on the same machine, see docs/adr/0016.
type SMTP struct{ addr string }

func NewSMTP(addr string) SMTP { return SMTP{addr} }

func (s SMTP) Send(ctx context.Context, id uuid.UUID, m Message) (err error) {
	content, err := encode(id, m, time.Now())
	if err != nil {
		return fmt.Errorf("write email: %w", err)
	}
	// smtp.SendMail would be shorter, but it can wait forever.
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", s.addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Closing the connection ends whatever waits for the server.
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	host, _, err := net.SplitHostPort(s.addr)
	if err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	if err := client.Mail(from.Address); err != nil {
		return err
	}
	if err := client.Rcpt(m.To); err != nil {
		return err
	}
	body, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := body.Write(content); err != nil {
		return err
	}
	if err := body.Close(); err != nil { // the server says here if it took the email
		return err
	}
	_ = client.Quit() // it has the email, so nothing after this matters
	return nil
}

// encode writes the email in the format of the internet, once as plain text and
// once as HTML. The reader's program shows the one it prefers.
func encode(id uuid.UUID, m Message, now time.Time) ([]byte, error) {
	var out bytes.Buffer
	parts := multipart.NewWriter(&out)
	for _, header := range [][2]string{
		{"From", from.String()},
		{"To", (&mail.Address{Address: m.To}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", m.Subject)},
		{"Date", now.UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + id.String() + "@seatgate.example>"}, // so an email sent twice can be recognized
		{"Auto-Submitted", "auto-generated"},                     // no out-of-office replies, please
		{"MIME-Version", "1.0"},
		{"Content-Type", "multipart/alternative; boundary=" + parts.Boundary()},
	} {
		fmt.Fprintf(&out, "%s: %s\r\n", header[0], header[1])
	}
	out.WriteString("\r\n")
	for _, part := range [][2]string{{"text/plain", m.Text}, {"text/html", m.HTML}} {
		w, err := parts.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {part[0] + "; charset=utf-8"},
			"Content-Transfer-Encoding": {"quoted-printable"},
		})
		if err != nil {
			return nil, err
		}
		qp := quotedprintable.NewWriter(w)
		if _, err := io.WriteString(qp, part[1]); err != nil {
			return nil, err
		}
		if err := qp.Close(); err != nil {
			return nil, err
		}
	}
	if err := parts.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
