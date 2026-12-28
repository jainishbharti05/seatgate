package email_test

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"io"
	"net"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/email"
)

// mailServer accepts one connection and returns what the client sent. Mailpit
// takes emails without a password, so it can't show what happens with one.
func mailServer(t *testing.T, certificate *tls.Config) (address string, heard func() string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })
	var said strings.Builder
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { conn.Close() }()
		answer := func(line string) { _, _ = io.WriteString(conn, line+"\r\n") }
		answer("220 ready")
		lines, encrypted := bufio.NewReader(conn), false
		for {
			line, err := lines.ReadString('\n')
			if err != nil {
				return
			}
			line = strings.TrimSpace(line)
			if encrypted {
				said.WriteString("encrypted ")
			}
			said.WriteString(line + "\n")
			switch command, _, _ := strings.Cut(line, " "); command {
			case "EHLO":
				answer("250-hello")
				if certificate != nil && !encrypted {
					answer("250-STARTTLS")
				}
				answer("250 AUTH PLAIN")
			case "STARTTLS":
				answer("220 go on")
				conn = tls.Server(conn, certificate)
				lines, encrypted = bufio.NewReader(conn), true
			case "AUTH":
				answer("235 welcome")
			case "DATA":
				answer("354 go on")
				for line != "." {
					if line, err = lines.ReadString('\n'); err != nil {
						return
					}
					line = strings.TrimSpace(line)
				}
				answer("250 taken")
			case "QUIT":
				answer("221 bye")
				return
			default:
				answer("250 fine")
			}
		}
	}()
	return ln.Addr().String(), func() string { <-done; return said.String() }
}

var greeting = email.Message{To: "a@example.com", Subject: "Hello", Text: "Hello", HTML: "Hello"}

func TestThePasswordGoesOnlyOverAnEncryptedConnection(t *testing.T) {
	web := httptest.NewTLSServer(nil) // only for its certificate, which is good for 127.0.0.1
	defer web.Close()
	trusted := x509.NewCertPool()
	trusted.AddCert(web.Certificate())
	server := func(address string) email.SMTP {
		return email.NewSMTP(email.SMTPConfig{Addr: address, Username: "seatgate", Password: "secret", From: sender})
	}
	password := base64.StdEncoding.EncodeToString([]byte("\x00seatgate\x00secret"))

	address, heard := mailServer(t, web.TLS)
	require.NoError(t, server(address).Trust(trusted).Send(t.Context(), uuid.New(), greeting))
	said := heard()
	require.Contains(t, said, "encrypted AUTH PLAIN "+password+"\n")
	require.Contains(t, said, "encrypted MAIL FROM:<tickets@seatgate.example>")

	address, heard = mailServer(t, web.TLS)
	require.ErrorContains(t, server(address).Send(t.Context(), uuid.New(), greeting), "certificate")
	require.NotContains(t, heard(), "AUTH")

	address, heard = mailServer(t, nil)
	require.ErrorContains(t, server(address).Send(t.Context(), uuid.New(), greeting), "no encryption")
	said = heard()
	require.NotContains(t, said, "AUTH")
	require.NotContains(t, said, "MAIL")
}
