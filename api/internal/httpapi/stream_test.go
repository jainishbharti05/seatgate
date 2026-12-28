package httpapi_test

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/seatmap"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

// streaming starts a real server, because a response that never ends needs one.
// The returned function ends the seat map as a shutdown does.
func streaming(t *testing.T) (url string, eventID uuid.UUID, seats []int64, stop func()) {
	pool := testdb.Pool(t)
	eventID, seats = newEvent(t, pool)
	ctx, stop := context.WithCancel(t.Context())
	logger := slog.New(slog.DiscardHandler)
	srv := httptest.NewServer(httpapi.New(httpapi.Deps{Logger: logger, Seats: seatmap.NewHub(ctx, pool, logger)}))
	t.Cleanup(srv.Close)
	t.Cleanup(stop)
	return srv.URL, eventID, seats, stop
}

func openStream(t *testing.T, url string, eventID uuid.UUID) *http.Response {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/api/events/"+eventID.String()+"/seats/stream", nil)
	require.NoError(t, err)
	res, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	t.Cleanup(func() { _ = res.Body.Close() })
	return res
}

func requireLines(t *testing.T, r *bufio.Reader, want ...string) {
	t.Helper()
	for _, w := range want {
		line, err := r.ReadString('\n')
		require.NoError(t, err)
		require.Equal(t, w+"\n", line)
	}
}

func TestSeatStream(t *testing.T) {
	url, eventID, seats, stop := streaming(t)
	res := openStream(t, url, eventID)
	require.Equal(t, http.StatusOK, res.StatusCode)
	require.Equal(t, "text/event-stream", res.Header.Get("Content-Type"))
	require.Equal(t, "no-store", res.Header.Get("Cache-Control"))

	body := bufio.NewReader(res.Body)
	pairs := ""
	for i, id := range seats {
		if i > 0 {
			pairs += ","
		}
		pairs += fmt.Sprintf(`[%d,"available"]`, id)
	}
	requireLines(t, body, "event: snapshot", `data: {"seats":[`+pairs+`]}`, "")

	pool := testdb.Pool(t)
	require.Equal(t, http.StatusCreated, signedIn(t, pool).createHold(eventID, "some-key-1", seatsBody(seats[0])).Code)
	requireLines(t, body, "event: delta", fmt.Sprintf(`data: {"seats":[[%d,"held"]]}`, seats[0]), "")

	stop()
	_, err := body.ReadString('\n')
	require.ErrorIs(t, err, io.EOF, "the stream ends by itself, so a shutdown doesn't wait for it")
}

func TestAQuietStreamIsKeptOpen(t *testing.T) {
	httpapi.SetHeartbeat(t, 50*time.Millisecond)
	url, eventID, _, _ := streaming(t)
	body := bufio.NewReader(openStream(t, url, eventID).Body)
	for range 3 {
		_, err := body.ReadString('\n')
		require.NoError(t, err)
	}
	requireLines(t, body, ": still here", "", ": still here", "")
}

func TestSeatStreamRefusals(t *testing.T) {
	pool := testdb.Pool(t)
	ctx, stop := context.WithCancel(t.Context())
	logger := slog.New(slog.DiscardHandler)
	api := httpapi.New(httpapi.Deps{Logger: logger, Seats: seatmap.NewHub(ctx, pool, logger)})

	req, res := get(t, api, "/api/events/"+uuid.New().String()+"/seats/stream")
	requireError(t, res, http.StatusNotFound, "not_found")
	requireMatchesOpenAPI(t, req, res)
	_, res = get(t, api, "/api/events/not-a-uuid/seats/stream")
	requireError(t, res, http.StatusNotFound, "not_found")

	eventID, _ := newEvent(t, pool)
	stop()
	_, res = get(t, api, "/api/events/"+eventID.String()+"/seats/stream")
	requireError(t, res, http.StatusServiceUnavailable, "unavailable")
}
