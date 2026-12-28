package email

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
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
	"strings"
	"time"
	"uuid"
)

// SMTPConfig says which mail server to use and whom the emails are from.
type SMTPConfig struct {
	Addr string // host and port
	// Username and Password can both be empty, for a server on this machine.
	Username, Password string
	From               mail.Address
}

// SMTP sends emails to a mail server. It encrypts the connection if the server
// can, and never sends a password without encryption.
type SMTP struct {
	cfg SMTPConfig
	// roots are the certificates to trust. nil means those of the system, and
	// only tests set others.
	roots *x509.CertPool
}

func NewSMTP(cfg SMTPConfig) SMTP { return SMTP{cfg: cfg} }

func (s SMTP) Send(ctx context.Context, id uuid.UUID, m Message) (err error) {
	content, err := encode(id, s.cfg.From, m, time.Now())
	if err != nil {
		return fmt.Errorf("write email: %w", err)
	}
	// smtp.SendMail would be shorter, but it can wait forever.
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", s.cfg.Addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	// Closing the connection ends whatever waits for the server.
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	host, _, err := net.SplitHostPort(s.cfg.Addr)
	if err != nil {
		return err
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	if err := s.secure(client, host); err != nil {
		return err
	}
	if err := client.Mail(s.cfg.From.Address); err != nil {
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

// secure starts encryption and signs in, before anything about the email is sent.
func (s SMTP) secure(client *smtp.Client, host string) error {
	encrypted, _ := client.Extension("STARTTLS")
	if encrypted {
		if err := client.StartTLS(&tls.Config{ServerName: host, RootCAs: s.roots}); err != nil {
			return fmt.Errorf("start encryption: %w", err)
		}
	}
	if s.cfg.Username == "" {
		return nil
	}
	if !encrypted {
		return errors.New("the mail server offers no encryption, so it doesn't get the password")
	}
	if err := client.Auth(smtp.PlainAuth("", s.cfg.Username, s.cfg.Password, host)); err != nil {
		return fmt.Errorf("sign in to the mail server: %w", err)
	}
	return nil
}

// encode writes the email in the format of the internet, once as plain text and
// once as HTML. The reader's program shows the one it prefers.
func encode(id uuid.UUID, from mail.Address, m Message, now time.Time) ([]byte, error) {
	_, domain, _ := strings.Cut(from.Address, "@")
	var out bytes.Buffer
	parts := multipart.NewWriter(&out)
	for _, header := range [][2]string{
		{"From", from.String()},
		{"To", (&mail.Address{Address: m.To}).String()},
		{"Subject", mime.QEncoding.Encode("utf-8", m.Subject)},
		{"Date", now.UTC().Format(time.RFC1123Z)},
		{"Message-ID", "<" + id.String() + "@" + domain + ">"}, // so an email sent twice can be recognized
		{"Auto-Submitted", "auto-generated"},                   // no out-of-office replies, please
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
