package main

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRunExplainsItsCommands(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"api", "extra"}} {
		err := run(t.Context(), args, func(string) string { return "" }, io.Discard)
		require.ErrorContains(t, err, "usage: seatgate api|migrate")
	}
}

func TestServeFinishesRequestsInProgressBeforeStopping(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	ctx, stop := context.WithCancel(t.Context())
	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		stop() // the shutdown signal arrives while this request is running
		for {  // wait until the server has stopped accepting connections
			conn, err := net.Dial("tcp", ln.Addr().String())
			if err != nil {
				break
			}
			conn.Close()
		}
		io.WriteString(w, "done")
	})

	served := make(chan error, 1)
	go func() { served <- serve(ctx, slog.New(slog.DiscardHandler), ln, handler) }()

	res, err := http.Get("http://" + ln.Addr().String())
	require.NoError(t, err)
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	require.Equal(t, "done", string(body))
	require.NoError(t, <-served)
}
