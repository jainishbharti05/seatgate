package email

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"slices"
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
	if err := writeText(parts, "text/plain", m.Text); err != nil {
		return nil, err
	}
	if len(m.Images) == 0 {
		if err := writeText(parts, "text/html", m.HTML); err != nil {
			return nil, err
		}
	} else if err := writeWithImages(parts, m); err != nil {
		return nil, err
	}
	if err := parts.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func writeText(parts *multipart.Writer, mediaType, text string) error {
	w, err := parts.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {mediaType + "; charset=utf-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return err
	}
	qp := quotedprintable.NewWriter(w)
	if _, err := io.WriteString(qp, text); err != nil {
		return err
	}
	return qp.Close()
}

// writeWithImages writes one part that contains the HTML and its images.
func writeWithImages(parts *multipart.Writer, m Message) error {
	var inside bytes.Buffer
	related := multipart.NewWriter(&inside)
	if err := writeText(related, "text/html", m.HTML); err != nil {
		return err
	}
	for _, image := range m.Images {
		w, err := related.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {"image/png"},
			"Content-Transfer-Encoding": {"base64"},
			"Content-ID":                {"<" + image.contentID() + ">"},
			"Content-Disposition":       {mime.FormatMediaType("inline", map[string]string{"filename": image.Name + ".png"})},
		})
		if err != nil {
			return err
		}
		// Lines in an email are at most 76 characters long.
		for line := range slices.Chunk([]byte(base64.StdEncoding.EncodeToString(image.PNG)), 76) {
			if _, err := fmt.Fprintf(w, "%s\r\n", line); err != nil {
				return err
			}
		}
	}
	if err := related.Close(); err != nil {
		return err
	}
	w, err := parts.CreatePart(textproto.MIMEHeader{
		"Content-Type": {`multipart/related; type="text/html"; boundary=` + related.Boundary()},
	})
	if err != nil {
		return err
	}
	_, err = w.Write(inside.Bytes())
	return err
}
