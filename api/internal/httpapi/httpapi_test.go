package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"uuid"

	"github.com/go-chi/chi/v5"
	"github.com/pb33f/libopenapi"
	validator "github.com/pb33f/libopenapi-validator"
	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/httpapi"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/testdb"
)

const demoEvent = "00000000-0000-4000-8000-000000000001"

func TestGetSeatsMatchesTheOpenAPIFile(t *testing.T) {
	pool := testdb.Pool(t)
	seed, err := os.ReadFile("../../db/seed.sql")
	require.NoError(t, err)
	_, err = pool.Exec(t.Context(), string(seed))
	require.NoError(t, err)
	api := newAPI(event.NewService(pool))

	req, res := get(t, api, "/api/events/"+demoEvent+"/seats")
	require.Equal(t, http.StatusOK, res.Code)
	requireMatchesOpenAPI(t, req, res)

	var body event.SeatMap
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body))
	seats := 0
	for _, section := range body.Sections {
		for _, row := range section.Rows {
			seats += len(row.Seats)
		}
	}
	require.Equal(t, 500, seats)
}

func TestSeatsTogether(t *testing.T) {
	pool := testdb.Pool(t)
	api := newAPI(event.NewService(pool))
	eventID, seats := testdb.NewEvent(t, pool, 300, 600, 3)
	path := "/api/events/" + eventID.String() + "/seats/together"

	req, res := get(t, api, path+"?count=3")
	require.Equal(t, http.StatusOK, res.Code)
	requireMatchesOpenAPI(t, req, res)
	want, err := json.Marshal(map[string]any{"groups": [][]int64{seats}})
	require.NoError(t, err)
	require.JSONEq(t, string(want), res.Body.String())

	// A section that this event doesn't have, and more seats than there are.
	for _, query := range []string{"?count=2&section_id=9999999", "?count=4"} {
		req, res = get(t, api, path+query)
		requireMatchesOpenAPI(t, req, res)
		require.JSONEq(t, `{"groups":[]}`, res.Body.String())
	}
	for _, query := range []string{"", "?count=0", "?count=11", "?count=two", "?count=2&section_id=x"} {
		_, res = get(t, api, path+query)
		requireError(t, res, http.StatusBadRequest, "invalid_request")
	}
	_, res = get(t, api, "/api/events/"+uuid.New().String()+"/seats/together?count=2")
	requireError(t, res, http.StatusNotFound, "not_found")
}

func TestUnknownOrMalformedEventIsNotFound(t *testing.T) {
	api := newAPI(event.NewService(testdb.Pool(t)))

	req, res := get(t, api, "/api/events/"+uuid.New().String()+"/seats")
	requireError(t, res, http.StatusNotFound, "not_found")
	requireMatchesOpenAPI(t, req, res)

	_, res = get(t, api, "/api/events/not-a-uuid/seats")
	requireError(t, res, http.StatusNotFound, "not_found")
}

func TestUnreachablePostgresIsUnavailable(t *testing.T) {
	pool, err := store.NewPool(t.Context(), "postgres://seatgate@127.0.0.1:1/seatgate", 1)
	require.NoError(t, err)
	defer pool.Close()
	api := newAPI(event.NewService(pool))

	_, res := get(t, api, "/api/events/"+demoEvent+"/seats")
	requireError(t, res, http.StatusServiceUnavailable, "unavailable")
	require.NotEmpty(t, res.Header().Get("Retry-After"))
}

// events is a stand-in for failures that a real database can't produce on request.
type events func(context.Context) (event.SeatMap, error)

func (f events) SeatMap(ctx context.Context, _ uuid.UUID) (event.SeatMap, error) { return f(ctx) }
func (f events) List(context.Context) ([]event.Event, error)                     { panic("not used") }
func (f events) Get(context.Context, uuid.UUID) (event.Event, error)             { panic("not used") }
func (f events) SeatsTogether(context.Context, uuid.UUID, int, int64) ([][]int64, error) {
	panic("not used")
}
func (f events) Create(context.Context, event.New) (event.Event, bool, error)   { panic("not used") }
func (f events) SetRate(context.Context, uuid.UUID, int32) (event.Event, error) { panic("not used") }
func (f events) Sales(context.Context, uuid.UUID) (event.Sales, error)          { panic("not used") }

// newAPI is for tests that only read events.
func newAPI(events httpapi.Events) http.Handler {
	return httpapi.New(httpapi.Deps{Logger: slog.New(slog.DiscardHandler), Events: events})
}

func TestUnexpectedErrorsAreLoggedButNotShown(t *testing.T) {
	cases := map[string]events{
		"error": func(context.Context) (event.SeatMap, error) { return event.SeatMap{}, errors.New("secret detail") },
		"panic": func(context.Context) (event.SeatMap, error) { panic("secret detail") },
	}
	for name, failure := range cases {
		t.Run(name, func(t *testing.T) {
			var logs bytes.Buffer
			api := httpapi.New(httpapi.Deps{Logger: slog.New(slog.NewJSONHandler(&logs, nil)), Events: failure})

			_, res := get(t, api, "/api/events/"+demoEvent+"/seats")
			requestID := requireError(t, res, http.StatusInternalServerError, "internal")
			require.NotContains(t, res.Body.String(), "secret detail")
			require.Contains(t, logs.String(), "secret detail")
			require.Contains(t, logs.String(), requestID)
		})
	}
}

func TestRequestsHaveADeadline(t *testing.T) {
	api := newAPI(events(func(ctx context.Context) (event.SeatMap, error) {
		_, ok := ctx.Deadline()
		require.True(t, ok)
		return event.SeatMap{}, context.DeadlineExceeded
	}))
	_, res := get(t, api, "/api/events/"+demoEvent+"/seats")
	requireError(t, res, http.StatusServiceUnavailable, "unavailable")
}

func TestUnknownRoutesUseTheErrorFormat(t *testing.T) {
	api := newAPI(nil)

	_, res := get(t, api, "/api/nothing")
	requireError(t, res, http.StatusNotFound, "not_found")

	res = httptest.NewRecorder()
	api.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/api/events/"+demoEvent+"/seats", nil))
	requireError(t, res, http.StatusMethodNotAllowed, "method_not_allowed")
}

// The other tests compare answers with docs/openapi.yaml. This one compares the
// lists of endpoints, so neither side can have one that the other lacks.
func TestEveryEndpointIsInTheOpenAPIFile(t *testing.T) {
	routes, ok := newAPI(nil).(chi.Routes)
	require.True(t, ok)
	var built []string
	require.NoError(t, chi.Walk(routes, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		built = append(built, method+" "+path)
		return nil
	}))

	spec, err := os.ReadFile("../../../docs/openapi.yaml")
	require.NoError(t, err)
	doc, err := libopenapi.NewDocument(spec)
	require.NoError(t, err)
	model, err := doc.BuildV3Model()
	require.NoError(t, err)
	var described []string
	for path, item := range model.Model.Paths.PathItems.FromOldest() {
		for method := range item.GetOperations().FromOldest() {
			described = append(described, strings.ToUpper(method)+" "+path)
		}
	}
	require.ElementsMatch(t, described, built)
}

func TestHealthz(t *testing.T) {
	_, res := get(t, newAPI(nil), "/healthz")
	require.Equal(t, http.StatusOK, res.Code)
}

// The load balancer then sends new requests to the other instances.
func TestHealthzAnswers503WhileStopping(t *testing.T) {
	stopping := make(chan struct{})
	api := httpapi.New(httpapi.Deps{Logger: slog.New(slog.DiscardHandler), Stopping: stopping})
	req, res := get(t, api, "/healthz")
	require.Equal(t, http.StatusOK, res.Code)
	requireMatchesOpenAPI(t, req, res)

	close(stopping)
	req, res = get(t, api, "/healthz")
	require.Equal(t, http.StatusServiceUnavailable, res.Code)
	requireMatchesOpenAPI(t, req, res)
}

func TestEachRequestIsLoggedOnce(t *testing.T) {
	var logs bytes.Buffer
	api := httpapi.New(httpapi.Deps{Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	_, res := get(t, api, "/api/nothing")

	var line map[string]any
	require.NoError(t, json.Unmarshal(logs.Bytes(), &line), "want exactly one JSON line")
	require.Equal(t, "GET", line["method"])
	require.Equal(t, "/api/nothing", line["path"])
	require.EqualValues(t, http.StatusNotFound, line["status"])
	require.Equal(t, res.Header().Get("X-Request-Id"), line["request_id"])
	require.Contains(t, line, "duration_ms")
}

func get(t *testing.T, api http.Handler, path string) (*http.Request, *httptest.ResponseRecorder) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://localhost:8080"+path, nil)
	res := httptest.NewRecorder()
	api.ServeHTTP(res, req)
	return req, res
}

// requireError checks the shape shared by all errors and returns the request id.
func requireError(t *testing.T, res *httptest.ResponseRecorder, status int, code string) string {
	t.Helper()
	require.Equal(t, status, res.Code)
	require.Equal(t, "application/json", res.Header().Get("Content-Type"))
	var body struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			RequestID string `json:"request_id"`
		} `json:"error"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &body))
	require.Equal(t, code, body.Error.Code)
	require.NotEmpty(t, body.Error.Message)
	require.NotEmpty(t, body.Error.RequestID)
	require.Equal(t, res.Header().Get("X-Request-Id"), body.Error.RequestID)
	return body.Error.RequestID
}

func requireMatchesOpenAPI(t *testing.T, req *http.Request, res *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := os.ReadFile("../../../docs/openapi.yaml")
	require.NoError(t, err)
	doc, err := libopenapi.NewDocument(spec)
	require.NoError(t, err)
	v, errs := validator.NewValidator(doc)
	require.Empty(t, errs)
	ok, problems := v.ValidateHttpResponse(req, res.Result())
	require.True(t, ok, "%v", problems)
}
