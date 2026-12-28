package httpapi_test

import (
	"log/slog"
	"net/http"
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/event"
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

	_, res = get(t, api, "/api/titles/"+titleID.String()+"/poster")
	requireError(t, res, http.StatusNotFound, "not_found")

	for _, id := range []string{uuid.New().String(), "not-a-uuid"} {
		_, res = get(t, api, "/api/titles/"+id)
		requireError(t, res, http.StatusNotFound, "not_found")
	}
}

func TestPostersMatchTheOpenAPIFileAndCanBeCached(t *testing.T) {
	pool := testdb.OwnPool(t)
	eventID, _ := newEvent(t, pool)
	titleID, _ := testdb.NewTitleAndVenue(t, pool)
	picture := "\xff\xd8\xff and so on"
	testdb.Exec(t, pool, `UPDATE titles SET tmdb_id = 7, poster_key = 'abc123' WHERE id = $1`, titleID)
	testdb.Exec(t, pool, `INSERT INTO posters (title_id, media_type, image) VALUES ($1, 'image/jpeg', $2)`, titleID, []byte(picture))
	api := httpapi.New(httpapi.Deps{
		Logger: slog.New(slog.DiscardHandler), Titles: title.NewService(pool), Events: event.NewService(pool),
	})

	req, res := get(t, api, "/api/events/"+eventID.String())
	requireMatchesOpenAPI(t, req, res)
	shown := decode[event.Event](t, res)
	require.EqualValues(t, 7, *shown.TMDBID)
	req, res = get(t, api, "/api/titles/"+titleID.String())
	requireMatchesOpenAPI(t, req, res)
	require.Equal(t, shown.PosterURL, decode[title.WithVenues](t, res).PosterURL)

	req, res = get(t, api, shown.PosterURL)
	require.Equal(t, http.StatusOK, res.Code)
	requireMatchesOpenAPI(t, req, res)
	require.Equal(t, picture, res.Body.String())
	require.Equal(t, "image/jpeg", res.Header().Get("Content-Type"))
	require.Contains(t, res.Header().Get("Cache-Control"), "immutable")
}
