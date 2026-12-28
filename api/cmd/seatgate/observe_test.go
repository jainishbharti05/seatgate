package main

import (
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/stretchr/testify/require"
	collector "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracev1 "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"github.com/jainishbharti05/seatgate/api/internal/testdb"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// jaeger is a stand-in that keeps the spans it is sent.
type jaeger struct {
	mu    sync.Mutex
	spans []*tracev1.Span
}

func (j *jaeger) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var request collector.ExportTraceServiceRequest
	if r.URL.Path != "/v1/traces" || proto.Unmarshal(body, &request) != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, resource := range request.ResourceSpans {
		for _, scope := range resource.ScopeSpans {
			j.spans = append(j.spans, scope.Spans...)
		}
	}
}

// trace returns the names of the spans in the trace that has a span called name.
func (j *jaeger) trace(name string) (names []string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for _, span := range j.spans {
		if span.Name != name {
			continue
		}
		for _, other := range j.spans {
			if string(other.TraceId) == string(span.TraceId) {
				names = append(names, other.Name)
			}
		}
		return names
	}
	return nil
}

func freeAddress(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer ln.Close()
	return ln.Addr().String()
}

func body(t *testing.T, url string) string {
	res, err := http.Get(url)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	require.NoError(t, err)
	return string(b)
}

// The day 11 check, with the real program: one hold is one trace with its SQL,
// and the state of the queue is visible while no worker is running.
func TestTheProgramSendsTracesAndServesMetrics(t *testing.T) {
	th := newTheatre(t, 0)
	traces := &jaeger{}
	server := httptest.NewServer(traces)
	t.Cleanup(server.Close)
	addr, metrics := freeAddress(t), freeAddress(t)
	th.startProcess("api", "HTTP_ADDR="+addr, "METRICS_ADDR="+metrics,
		"OTEL_EXPORTER_OTLP_ENDPOINT="+server.URL, "REDIS_URL="+testdb.RedisURL(t))
	eventuallyTrue(t, "the api answers", func() bool { return body(t, "http://"+addr+"/api/events") != "" })

	eventID, seats := testdb.NewEvent(t, th.pool, 300, 600, 1)
	jar, err := cookiejar.New(nil)
	require.NoError(t, err)
	browser := &http.Client{Jar: jar}
	res, err := browser.Post("http://"+addr+"/api/session", "application/json", strings.NewReader(`{"email":"a@example.com"}`))
	require.NoError(t, err)
	res.Body.Close()
	user := testdb.QueryOne[uuid.UUID](t, th.pool, `SELECT id FROM users WHERE email = 'a@example.com'`)
	token, err := waitroom.NewTokens([]byte(crashTokenKey)).NewAdmission(eventID, user, time.Now().Add(time.Minute))
	require.NoError(t, err)
	req, err := http.NewRequest("POST", "http://"+addr+"/api/events/"+eventID.String()+"/holds",
		strings.NewReader(`{"seat_ids":[`+testdb.QueryOne[string](t, th.pool, `SELECT $1::bigint::text`, seats[0])+`]}`))
	require.NoError(t, err)
	req.Header.Set("X-Admission-Token", token)
	req.Header.Set("Idempotency-Key", "one-traced-hold")
	res, err = browser.Do(req)
	require.NoError(t, err)
	res.Body.Close()
	require.Equal(t, http.StatusCreated, res.StatusCode)

	eventuallyTrue(t, "the trace arrives", func() bool {
		return len(traces.trace("POST /api/events/{event_id}/holds")) > 0
	})
	require.Subset(t, traces.trace("POST /api/events/{event_id}/holds"),
		[]string{"evalsha", "pool.acquire", "LockSeats", "InsertHold", "InsertSeatClaims"})

	page := body(t, "http://"+metrics+"/metrics")
	for _, line := range []string{
		`seatgate_queue_length{event_id="` + eventID.String() + `"} 0`,
		`seatgate_seats_available{event_id="` + eventID.String() + `"} 0`,
		`seatgate_booking_requests_total{code="",operation="hold",result="ok"} 1`,
		`seatgate_dependency_up{dependency="redis"} 1`,
		`seatgate_hold_expiry_lag_seconds 0`,
		`seatgate_payment_oldest_unfinished_seconds 0`,
		`http_server_request_duration_seconds_count{http_request_method="POST",http_response_status_code="201",http_route="/api/events/{event_id}/holds"} 1`,
	} {
		require.Contains(t, page, line)
	}
	require.NotContains(t, body(t, "http://"+addr+"/metrics"), "seatgate_", "the public port must not show them")
}
