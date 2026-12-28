package httpapi_test

import (
	"log/slog"
	"net/http"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/title"
)

func TestTitlesMatchTheOpenAPIFile(t *testing.T) {
	pool := testdb.OwnPool(t)
	eventID, _ := newEvent(t, pool)
	titleID, _ := testdb.NewTitleAndVenue(t, pool)
	api := httpapi.New(httpapi.Deps{Logger: slog.New(slog.DiscardHandler), Titles: title.NewService(pool)})

	req, res := get(t, api, "/api/titles")
	require.Equal(t, http.StatusOK, res.Code)
	requireMatchesOpenAPI(t, req, res)
	list := decode[struct{ Titles []title.Listed }](t, res)
	require.Len(t, list.Titles, 1)
	require.Equal(t, titleID, list.Titles[0].ID)
	require.Equal(t, eventID, list.Titles[0].Showtimes[0].EventID)

	req, res = get(t, api, "/api/titles/"+titleID.String())
	require.Equal(t, http.StatusOK, res.Code)
	requireMatchesOpenAPI(t, req, res)
	one := decode[title.WithVenues](t, res)
	require.Equal(t, "Test", one.Name)
	require.Equal(t, eventID, one.Venues[0].Showtimes[0].EventID)

	for _, id := range []string{uuid.New().String(), "not-a-uuid"} {
		_, res = get(t, api, "/api/titles/"+id)
		requireError(t, res, http.StatusNotFound, "not_found")
	}
}
