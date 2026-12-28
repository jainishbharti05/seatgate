package testdb

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// mailImage matches the version in deploy/compose.yaml.
const mailImage = "axllent/mailpit:v1.35.1"

type mailServer struct{ smtp, api string }

var startMail = sync.OnceValues(func() (mailServer, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := testcontainers.Run(ctx, mailImage,
		testcontainers.WithExposedPorts("1025/tcp", "8025/tcp"),
		testcontainers.WithWaitStrategy(wait.ForHTTP("/readyz").WithPort("8025/tcp"), wait.ForListeningPort("1025/tcp")))
	if err != nil {
		return mailServer{}, err
	}
	smtp, err := c.PortEndpoint(ctx, "1025/tcp", "")
	if err != nil {
		return mailServer{}, err
	}
	api, err := c.PortEndpoint(ctx, "8025/tcp", "http")
	return mailServer{smtp, api}, err
})

// MailServer is the address of the package's mail server, which keeps
// everything it gets. Tests share it, so each should use its own recipients.
func MailServer(t *testing.T) string {
	t.Helper()
	server, err := startMail()
	require.NoError(t, err)
	return server.smtp
}

// Mail is an email as the mail server understood it.
type Mail struct {
	ID        string
	MessageID string
	From      struct{ Name, Address string }
	Subject   string
	Text      string
	HTML      string
	Inline    []MailImage
}

// MailImage is a picture inside an email.
type MailImage struct{ PartID, FileName, ContentType, ContentID string }

// Picture returns the bytes of a picture in an email.
func Picture(t *testing.T, m Mail, i MailImage) []byte {
	t.Helper()
	server, err := startMail()
	require.NoError(t, err)
	res, err := http.Get(server.api + "/api/v1/message/" + m.ID + "/part/" + i.PartID)
	require.NoError(t, err)
	defer res.Body.Close()
	require.Equal(t, http.StatusOK, res.StatusCode)
	picture, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return picture
}

// MailTo returns what has arrived for this address.
func MailTo(t *testing.T, address string) []Mail {
	t.Helper()
	server, err := startMail()
	require.NoError(t, err)
	get := func(path string, into any) {
		t.Helper()
		res, err := http.Get(server.api + path)
		require.NoError(t, err)
		defer res.Body.Close()
		require.Equal(t, http.StatusOK, res.StatusCode)
		require.NoError(t, json.NewDecoder(res.Body).Decode(into))
	}
	var found struct{ Messages []Mail }
	get("/api/v1/search?query="+url.QueryEscape(`to:"`+address+`"`), &found)
	mails := make([]Mail, len(found.Messages))
	for i, m := range found.Messages {
		get("/api/v1/message/"+m.ID, &mails[i])
	}
	return mails
}
