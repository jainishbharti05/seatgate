package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/seatmap"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

// The pages follow the real api, and the report must be right about them.
func TestPages(t *testing.T) {
	pool := testdb.Pool(t)
	eventID, seats := testdb.NewEvent(t, pool, 300, 600, 3)
	logger := slog.New(slog.DiscardHandler)
	api := httptest.NewServer(httpapi.New(httpapi.Deps{Logger: logger, Seats: seatmap.NewHub(t.Context(), pool, logger)}))
	defer api.Close()
	defer api.CloseClientConnections() // the streams would keep it from closing
	p := newPages(t.Context(), pool, eventID, api.URL+"/api")

	type shown struct {
		Free    []int64 `json:"free"`
		SoldOut bool    `json:"sold_out"`
	}
	do := func(method, path string) *httptest.ResponseRecorder {
		res := httptest.NewRecorder()
		p.handler().ServeHTTP(res, httptest.NewRequest(method, path, nil))
		return res
	}
	look := func(method, path string) (s shown) {
		res := do(method, path)
		require.Equal(t, http.StatusOK, res.Code)
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &s))
		return s
	}

	require.Equal(t, http.StatusNotFound, do("GET", "/pages/1").Code)
	require.Equal(t, shown{Free: seats}, look("PUT", "/pages/1"))
	require.Equal(t, shown{Free: seats}, look("PUT", "/pages/2"))

	users := testdb.NewUsers(t, pool, 2)
	_, err := hold.NewService(pool).Create(t.Context(), eventID, users[0], seats[:1])
	require.NoError(t, err)
	require.Eventually(t, func() bool { return len(look("GET", "/pages/1").Free) == 2 }, 5*time.Second, 10*time.Millisecond)

	report, err := p.report(t.Context())
	require.NoError(t, err)
	require.Equal(t, 2, report.Pages)
	require.Equal(t, 2, report.Compared)
	require.Zero(t, report.Wrong)
	require.EqualValues(t, 2, report.DelayMS["count"], "one hold on two pages")
	require.Less(t, report.DelayMS["max"], 5000.0)

	// A page that stopped listening shows the wrong seats.
	p.open["2"].close()
	_, err = hold.NewService(pool).Create(t.Context(), eventID, users[1], seats[1:2])
	require.NoError(t, err)
	report, err = p.report(t.Context())
	require.NoError(t, err)
	require.Equal(t, 1, report.Wrong)

	testdb.Exec(t, pool, `UPDATE holds SET status = 'booked' WHERE event_id = $1`, eventID)
	require.Eventually(t, func() bool { return !look("GET", "/pages/1").SoldOut && len(look("GET", "/pages/1").Free) == 1 }, 5*time.Second, 10*time.Millisecond)
}

func TestHeldDelays(t *testing.T) {
	start := time.Now()
	at := func(ms int) time.Time { return start.Add(time.Duration(ms) * time.Millisecond) }
	is := func(state string, ms int) change { return change{seatState{7, state}, at(ms)} }
	holds := map[int64][]time.Time{7: {at(100), at(5000)}}

	require.Equal(t, []float64{150, 40}, heldDelays([]change{is("available", 0), is("held", 250), is("available", 3000), is("held", 5040)}, holds))
	require.Empty(t, heldDelays([]change{is("held", 250)}, holds), "it was held before the page opened")
	require.Empty(t, heldDelays([]change{is("available", 0), is("sold", 250)}, holds))
}

func TestSummarize(t *testing.T) {
	require.Equal(t, map[string]float64{"med": 2, "p(95)": 2, "p(99)": 2, "max": 3, "count": 3}, summarize([]float64{3, 1, 2}))
	require.Empty(t, summarize(nil))
}

func TestReadLiveReport(t *testing.T) {
	answer := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(answer)
		_ = json.NewEncoder(w).Encode(liveReport{Pages: 3, DelayMS: map[string]float64{"med": 5}})
	}))
	defer srv.Close()
	r, err := readLiveReport(t.Context(), srv.URL)
	require.NoError(t, err)
	require.Equal(t, liveReport{Pages: 3, DelayMS: map[string]float64{"med": 5}}, r)
	answer = http.StatusInternalServerError
	_, err = readLiveReport(t.Context(), srv.URL)
	require.Error(t, err)
}
