package movies_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/movies"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/title"
)

const token = "eyJ-for-tests"

// standIn answers like TMDB, with fields that we don't use left out. It was
// written from TMDB's documentation and has never been compared with the real one.
type standIn struct {
	*httptest.Server
	mu     sync.Mutex
	order  []int
	films  map[int]map[string]any
	images map[string][]byte
}

func newStandIn(t *testing.T) *standIn {
	t.Helper()
	s := &standIn{films: map[int]map[string]any{}, images: map[string][]byte{}}
	mux := http.NewServeMux()
	api := func(answer func(r *http.Request) any) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer "+token {
				http.Error(w, `{"status_code":7}`, http.StatusUnauthorized)
				return
			}
			s.mu.Lock()
			defer s.mu.Unlock()
			body := answer(r)
			if body == nil {
				http.Error(w, `{"status_code":34}`, http.StatusNotFound)
				return
			}
			assert.NoError(t, json.NewEncoder(w).Encode(body))
		}
	}
	mux.HandleFunc("GET /3/configuration", api(func(*http.Request) any {
		return map[string]any{"images": map[string]any{"secure_base_url": s.URL + "/t/p/"}}
	}))
	mux.HandleFunc("GET /3/movie/now_playing", api(func(r *http.Request) any {
		assert.Equal(t, "IN", r.URL.Query().Get("region"))
		results := []map[string]any{}
		for _, id := range s.order {
			results = append(results, map[string]any{"id": id, "adult": s.films[id]["adult"] == true})
		}
		return map[string]any{"page": 1, "results": results}
	}))
	mux.HandleFunc("GET /3/movie/{id}", api(func(r *http.Request) any {
		assert.Equal(t, "release_dates", r.URL.Query().Get("append_to_response"))
		for id, f := range s.films {
			if fmt.Sprint(id) == r.PathValue("id") && f["broken"] == nil {
				return f
			}
		}
		return nil
	}))
	mux.HandleFunc("GET /t/p/w342/{file}", func(w http.ResponseWriter, r *http.Request) {
		assert.Empty(t, r.Header.Get("Authorization"), "the picture server must not see the token")
		s.mu.Lock()
		defer s.mu.Unlock()
		_, err := w.Write(s.images[r.PathValue("file")])
		assert.NoError(t, err)
	})
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// add puts a film at the end of the list. Extra replaces its usual fields.
func (s *standIn) add(id int, name string, extra map[string]any) {
	f := map[string]any{
		"id": id, "title": name, "overview": "About " + name + ".", "runtime": 142, "adult": false, "poster_path": nil,
		"original_language": "hi",
		"spoken_languages":  []map[string]any{{"iso_639_1": "en", "english_name": "English"}, {"iso_639_1": "hi", "english_name": "Hindi"}},
		"release_dates":     certified("UA 13+"),
	}
	for key, value := range extra {
		f[key] = value
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.films[id] == nil {
		s.order = append(s.order, id)
	}
	s.films[id] = f
}

func certified(certificate string) map[string]any {
	release := func(country, text string) map[string]any {
		// The first release, for example at a festival, often has no certificate.
		return map[string]any{"iso_3166_1": country, "release_dates": []map[string]any{{"certification": ""}, {"certification": text}}}
	}
	return map[string]any{"results": []map[string]any{release("US", "R"), release("IN", certificate)}}
}

func picture(t *testing.T, width int) []byte {
	t.Helper()
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewGray(image.Rect(0, 0, width, 3))))
	return b.Bytes()
}

func run(t *testing.T, pool *pgxpool.Pool, s *standIn) movies.Result {
	t.Helper()
	result, err := movies.Import(t.Context(), pool, movies.NewTMDB(s.URL, token))
	require.NoError(t, err)
	return result
}

func byName(t *testing.T, pool *pgxpool.Pool) map[string]title.Listed {
	t.Helper()
	list, err := title.NewService(pool).List(t.Context())
	require.NoError(t, err)
	titles := map[string]title.Listed{}
	for _, item := range list {
		titles[item.Name] = item
	}
	return titles
}

func TestImportedFilmsAreOnSaleWithTheirPosters(t *testing.T) {
	pool, tmdb := testdb.OwnPool(t), newStandIn(t)
	first := picture(t, 2)
	tmdb.images["one.png"] = first
	tmdb.add(101, "Monsoon Express", map[string]any{"poster_path": "/one.png"})
	tmdb.add(102, "Unknown Quantity", map[string]any{"runtime": 0, "overview": "", "spoken_languages": []any{}, "release_dates": certified("")})
	tmdb.add(103, "Not For Us", map[string]any{"adult": true})
	require.Equal(t, movies.Result{Films: 2, NewShowtimes: 12}, run(t, pool, tmdb))

	films := byName(t, pool)
	require.Len(t, films, 2)
	film := films["Monsoon Express"]
	id, minutes, age := int32(101), int32(142), int32(13)
	require.Equal(t, title.Title{
		ID: film.ID, Name: "Monsoon Express", Category: "movie", Description: "About Monsoon Express.",
		Languages: []string{"Hindi"}, DurationMinutes: &minutes, MinAge: &age, TMDBID: &id, PosterURL: film.PosterURL,
	}, film.Title)
	cities := map[string]bool{}
	for _, s := range film.Showtimes {
		cities[s.City] = true
		require.Equal(t, title.Available, s.Availability)
		require.GreaterOrEqual(t, s.FromCents, int64(480))
	}
	require.Len(t, film.Showtimes, 6)
	require.Len(t, cities, 3)
	require.Equal(t, 12*96, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM seats`))

	unknown := films["Unknown Quantity"]
	require.Nil(t, unknown.DurationMinutes)
	require.Nil(t, unknown.MinAge)
	require.Empty(t, unknown.PosterURL)
	require.Equal(t, []string{}, unknown.Languages, "nil would become null in JSON")

	titles := title.NewService(pool)
	poster, err := titles.Poster(t.Context(), film.ID)
	require.NoError(t, err)
	require.Equal(t, title.Poster{MediaType: "image/png", Image: first}, poster)
	_, err = titles.Poster(t.Context(), unknown.ID)
	require.ErrorIs(t, err, title.ErrNotFound)
}

func TestAnotherImportUpdatesFilmsAndAddsNothingTwice(t *testing.T) {
	pool, tmdb := testdb.OwnPool(t), newStandIn(t)
	tmdb.images["one.png"] = picture(t, 2)
	tmdb.add(101, "Working Title", map[string]any{"poster_path": "/one.png"})
	run(t, pool, tmdb)
	before := byName(t, pool)["Working Title"]
	require.Equal(t, movies.Result{Films: 1}, run(t, pool, tmdb))
	require.Equal(t, before, byName(t, pool)["Working Title"])

	tmdb.images["two.png"] = picture(t, 4)
	tmdb.add(101, "Final Title", map[string]any{"poster_path": "/two.png"})
	run(t, pool, tmdb)
	after := byName(t, pool)["Final Title"]
	require.Equal(t, before.ID, after.ID, "links and bookings still work")
	require.NotEqual(t, before.PosterURL, after.PosterURL, "or browsers would keep the old picture")
	require.Len(t, byName(t, pool), 1)

	tmdb.add(101, "Final Title", nil)
	run(t, pool, tmdb)
	require.Empty(t, byName(t, pool)["Final Title"].PosterURL)
	require.Zero(t, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM posters`))
}

func TestTwoImportsAtOnceAddEachShowtimeOnce(t *testing.T) {
	pool, tmdb := testdb.OwnPool(t), newStandIn(t)
	for id := 201; id <= 204; id++ {
		tmdb.add(id, fmt.Sprint("Film ", id), nil)
	}
	var imports sync.WaitGroup
	for range 4 {
		imports.Go(func() {
			_, err := movies.Import(t.Context(), pool, movies.NewTMDB(tmdb.URL, token))
			assert.NoError(t, err)
		})
	}
	imports.Wait()
	require.Equal(t, 4*6, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM events`))
}

// The worker visits every open sale several times a second.
func TestALongListIsCut(t *testing.T) {
	pool, tmdb := testdb.OwnPool(t), newStandIn(t)
	for id := 1; id <= 20; id++ {
		tmdb.add(id, fmt.Sprint("Film ", id), nil)
	}
	require.Equal(t, movies.Result{Films: 12, NewShowtimes: 72}, run(t, pool, tmdb))
	require.Contains(t, byName(t, pool), "Film 12")
	require.NotContains(t, byName(t, pool), "Film 13")
}

func TestFilmsMayShareTheirName(t *testing.T) {
	pool, tmdb := testdb.OwnPool(t), newStandIn(t)
	testdb.Exec(t, pool, `INSERT INTO titles (name, category) VALUES ('Night Swim', 'movie')`)
	tmdb.add(1, "Night Swim", nil)
	tmdb.add(2, "Night Swim", nil)
	run(t, pool, tmdb)
	require.Equal(t, 3, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM titles WHERE name = 'Night Swim'`))
}

func TestOneBrokenFilmDoesNotStopTheOthers(t *testing.T) {
	pool, tmdb := testdb.OwnPool(t), newStandIn(t)
	tmdb.images["page.png"] = []byte("<html><script>alert(1)</script></html>")
	tmdb.add(1, "Gone", map[string]any{"broken": true})
	tmdb.add(2, "No Picture", map[string]any{"poster_path": "/page.png"})
	tmdb.add(3, "Fine", nil)
	result, err := movies.Import(t.Context(), pool, movies.NewTMDB(tmdb.URL, token))
	require.ErrorContains(t, err, "film 1: TMDB answered 404")
	require.ErrorContains(t, err, "not a picture")
	require.Equal(t, 1, result.Films)
	require.Contains(t, byName(t, pool), "Fine")
}

func TestProblemsWithTMDBAreExplainedWithoutTheToken(t *testing.T) {
	pool, tmdb := testdb.OwnPool(t), newStandIn(t)
	_, err := movies.Import(t.Context(), pool, movies.NewTMDB(tmdb.URL, "eyJ-wrong"))
	require.ErrorContains(t, err, "TMDB_READ_TOKEN")
	require.NotContains(t, err.Error(), "eyJ-wrong")

	_, err = movies.Import(t.Context(), pool, movies.NewTMDB(tmdb.URL, token))
	require.ErrorContains(t, err, "no films")

	busy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) }))
	defer busy.Close()
	_, err = movies.Import(t.Context(), pool, movies.NewTMDB(busy.URL, token))
	require.ErrorContains(t, err, "Try again in a minute")

	gone, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = movies.Import(gone, pool, movies.NewTMDB(tmdb.URL, token))
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, strings.Contains(err.Error(), token))
}

func TestWhatTMDBAllowsForSixMonthsIsDeletedInTime(t *testing.T) {
	pool, tmdb := testdb.OwnPool(t), newStandIn(t)
	tmdb.images["one.png"] = picture(t, 2)
	tmdb.add(1, "Old", map[string]any{"poster_path": "/one.png"})
	tmdb.add(2, "New", map[string]any{"poster_path": "/one.png"})
	run(t, pool, tmdb)
	testdb.Exec(t, pool, `UPDATE titles SET tmdb_fetched_at = now() - interval '171 days' WHERE name = 'Old'`)
	testdb.Exec(t, pool, `UPDATE titles SET tmdb_fetched_at = now() - interval '169 days' WHERE name = 'New'`)
	own := testdb.QueryOne[uuid.UUID](t, pool, `INSERT INTO titles (name, category, description) VALUES ('Ours', 'movie', 'Kept.') RETURNING id`)

	forgotten, err := movies.ForgetOld(t.Context(), pool)
	require.NoError(t, err)
	require.EqualValues(t, 1, forgotten)
	films := byName(t, pool)
	require.Empty(t, films["Old"].Description)
	require.Empty(t, films["Old"].PosterURL)
	require.NotEmpty(t, films["New"].PosterURL)
	require.Equal(t, 1, testdb.QueryOne[int](t, pool, `SELECT count(*) FROM posters`))
	require.Equal(t, "Kept.", testdb.QueryOne[string](t, pool, `SELECT description FROM titles WHERE id = $1`, own))
	forgotten, err = movies.ForgetOld(t.Context(), pool)
	require.NoError(t, err)
	require.Zero(t, forgotten, "once is enough")
	run(t, pool, tmdb)
	require.NotEmpty(t, byName(t, pool)["Old"].PosterURL, "a new import brings it back")
}
