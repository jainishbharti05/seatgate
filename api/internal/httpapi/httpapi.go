// Package httpapi turns HTTP requests into calls to the other packages and
// their results into the responses described in docs/openapi.yaml.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"
	"uuid"

	"github.com/go-chi/chi/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/jainishbharti05/seatgate/api/internal/auth"
	"github.com/jainishbharti05/seatgate/api/internal/booking"
	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/gate"
	"github.com/jainishbharti05/seatgate/api/internal/hold"
	"github.com/jainishbharti05/seatgate/api/internal/payment"
	"github.com/jainishbharti05/seatgate/api/internal/ratelimit"
	"github.com/jainishbharti05/seatgate/api/internal/seatmap"
	"github.com/jainishbharti05/seatgate/api/internal/title"
	"github.com/jainishbharti05/seatgate/api/internal/waitroom"
)

// requestTimeout covers waiting for a database connection plus all queries.
const requestTimeout = 5 * time.Second

const maxBodyBytes = 64 << 10

// The interfaces below are what this package needs from other packages. In Go the caller declares the interface, and types such as
// hold.Service satisfy it without mentioning it.
type Events interface {
	List(ctx context.Context) ([]event.Event, error)
	Get(ctx context.Context, eventID uuid.UUID) (event.Event, error)
	SeatMap(ctx context.Context, eventID uuid.UUID) (event.SeatMap, error)
	SeatsTogether(ctx context.Context, eventID uuid.UUID, count int, sectionID int64) ([][]int64, error)
	Create(ctx context.Context, n event.New) (e event.Event, created bool, err error)
	SetRate(ctx context.Context, eventID uuid.UUID, perMinute int32) (event.Event, error)
	Sales(ctx context.Context, eventID uuid.UUID) (event.Sales, error)
}

type Titles interface {
	List(ctx context.Context) ([]title.Listed, error)
	Get(ctx context.Context, titleID uuid.UUID) (title.WithVenues, error)
	Poster(ctx context.Context, titleID uuid.UUID) (title.Poster, error)
}

type Holds interface {
	CreateOnce(ctx context.Context, key string, eventID, userID uuid.UUID, seatIDs []int64) (h hold.Hold, replayed bool, err error)
	Get(ctx context.Context, userID, holdID uuid.UUID) (hold.Hold, error)
	Release(ctx context.Context, userID, holdID uuid.UUID) error
}

type Bookings interface {
	List(ctx context.Context, userID uuid.UUID) ([]booking.Booking, error)
	Get(ctx context.Context, userID, bookingID uuid.UUID) (booking.Booking, error)
}

type Cancellations interface {
	Cancel(ctx context.Context, userID, bookingID uuid.UUID) (booking.Booking, error)
}

type Payments interface {
	Checkout(ctx context.Context, key string, userID, holdID uuid.UUID) (c payment.Checkout, replayed bool, err error)
}

type Webhooks interface {
	Receive(ctx context.Context, body []byte, signature string) error
}

type Auth interface {
	RequestCode(ctx context.Context, id uuid.UUID, email string) error
	SignInWithCode(ctx context.Context, id uuid.UUID, code string) (auth.User, error)
	SignInWithoutCode(ctx context.Context, email string) (auth.User, error)
	User(ctx context.Context, id uuid.UUID) (auth.User, error)
	NewSession(userID uuid.UUID) string
	VerifySession(session string) (uuid.UUID, error)
}

type Admin interface {
	SignIn(username, password string) (session string, err error)
	VerifySession(session string) error
}

type Gate interface {
	Scan(ctx context.Context, eventID, scanID uuid.UUID, code string) (gate.Answer, error)
}

type Queue interface {
	Join(ctx context.Context, eventID, userID uuid.UUID) (waitroom.Status, error)
	Poll(ctx context.Context, eventID, userID uuid.UUID, ticket string) (waitroom.Status, error)
	Leave(ctx context.Context, eventID, userID uuid.UUID) error
	Counts(ctx context.Context, eventID uuid.UUID) (waitroom.Counts, error)
}

type Admissions interface {
	CheckAdmission(token string, eventID, userID uuid.UUID) error
}

type Seats interface {
	Watch(ctx context.Context, eventID uuid.UUID) (*seatmap.Viewer, error)
}

type RateLimiter interface {
	// Take returns 0 if the request may go on, or else how long to wait.
	Take(ctx context.Context, key string, limit ratelimit.Limit) time.Duration
}

// Limits says how often people may ask.
type Limits struct {
	IP     ratelimit.Limit // for everything together from one address
	SignIn ratelimit.Limit // also from one address, for codes sent and codes tried, each on its own
	User   ratelimit.Limit // for everything that one account does
	// AdminSignIn is per address and strict, because it slows down guessing.
	AdminSignIn ratelimit.Limit
}

// Deps is everything the handlers use.
type Deps struct {
	Logger   *slog.Logger
	Titles   Titles
	Events   Events
	Seats    Seats
	Holds    Holds
	Payments Payments
	Bookings Bookings
	// Cancellations is apart from Bookings, because it uses other connections.
	Cancellations Cancellations
	Webhooks      Webhooks
	Auth          Auth
	Admin         Admin
	Gate          Gate
	Queue         Queue
	// Admissions decides who may hold seats. It works while Redis is down.
	Admissions Admissions
	// RateLimiter can be nil in tests, and then nobody is limited.
	RateLimiter RateLimiter
	Limits      Limits
	// PingPostgres and PingRedis return nil if they get an answer.
	PingPostgres, PingRedis func(context.Context) error
	// Stopping is closed when this process is about to stop. It can be nil.
	Stopping <-chan struct{}
	// SkipSignInCode lets an email address alone sign in. Only for load tests.
	SkipSignInCode bool
	// SecureCookies makes browsers send cookies only over HTTPS.
	SecureCookies bool
}

// server embeds Deps, so handlers can write s.Holds instead of s.deps.Holds.
type server struct{ Deps }

// New returns the handler for the whole API.
func New(deps Deps) http.Handler {
	s := &server{deps}

	r := chi.NewRouter()
	r.Use(withRequestID, noStore, s.observe, s.recoverPanics)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, r, errNotFound)
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		s.writeError(w, r, errMethodNotAllowed)
	})

	r.Get("/healthz", s.healthz)
	r.Get("/readyz", s.readyz)
	r.Route("/api", func(r chi.Router) {
		r.Use(withTimeout(requestTimeout))
		r.Use(s.refuseOtherSites, findClientIP, s.limitIP, limitBody)

		r.Get("/titles", s.listTitles)
		r.Get("/titles/{title_id}", s.getTitle)
		r.Get("/titles/{title_id}/poster", s.getPoster)
		r.Get("/events", s.listEvents)
		r.Get("/events/{event_id}", s.getEvent)
		r.Get("/events/{event_id}/seats", s.getSeats)
		r.Get("/events/{event_id}/seats/together", s.suggestSeats)
		r.With(s.limitCodes).Post("/session/code", s.requestCode)
		r.With(s.limitSignIn).Post("/session", s.createSession)

		r.Group(func(r chi.Router) {
			r.Use(s.requireUser, s.limitUser)
			r.Get("/session", s.getSession)
			r.Delete("/session", s.deleteSession)
			r.Post("/events/{event_id}/queue", s.joinQueue)
			r.Get("/events/{event_id}/queue", s.pollQueue)
			r.Delete("/events/{event_id}/queue", s.leaveQueue)
			r.Get("/bookings", s.listBookings)
			r.Get("/bookings/{booking_id}", s.getBooking)
			r.Group(func(r chi.Router) {
				r.Use(s.limitInProgress)
				r.Post("/events/{event_id}/holds", s.createHold)
				r.Get("/holds/{hold_id}", s.getHold)
				r.Delete("/holds/{hold_id}", s.releaseHold)
				r.Post("/bookings/{booking_id}/cancel", s.cancelBooking)
			})
			// Counted on its own, because it waits for Stripe. When Stripe is
			// slow, people can still hold seats.
			r.With(s.limitInProgress).Post("/holds/{hold_id}/checkout", s.startCheckout)
		})

		r.With(s.limitAdminSignIn).Post("/admin/session", s.createAdminSession)
		r.Group(func(r chi.Router) {
			r.Use(s.requireAdmin)
			r.Get("/admin/session", s.getAdminSession)
			r.Delete("/admin/session", s.deleteAdminSession)
			r.Post("/admin/events", s.createEvent)
			r.Patch("/admin/events/{event_id}", s.updateEvent)
			r.Get("/admin/events/{event_id}/stats", s.getStats)
			r.Post("/admin/events/{event_id}/scans", s.scanTicket)
		})
	})
	// Outside the group above, because it has no time limit.
	r.With(s.refuseOtherSites, findClientIP, s.limitIP, limitBody).Get("/api/events/{event_id}/seats/stream", s.streamSeats)
	// Stripe has no session and no rate limit. It proves itself with a signature
	// on the body.
	r.With(withTimeout(requestTimeout), limitBody).Post("/webhooks/stripe", s.stripeWebhook)
	return r
}

// healthz tells a load balancer whether to send requests here.
func (s *server) healthz(w http.ResponseWriter, _ *http.Request) {
	select {
	case <-s.Stopping: // a nil channel is never ready
		w.WriteHeader(http.StatusServiceUnavailable)
	default:
		w.WriteHeader(http.StatusOK)
	}
}

// pathID reads an id from the URL, and notes it in the trace. A malformed one can't exist, so it is
// reported as not found.
func pathID(r *http.Request, name string) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, name))
	if err != nil {
		return uuid.UUID{}, errNotFound
	}
	trace.SpanFromContext(r.Context()).SetAttributes(attribute.String("seatgate."+name, id.String()))
	return id, nil
}

func (s *server) listTitles(w http.ResponseWriter, r *http.Request) {
	titles, err := s.Titles.List(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, map[string]any{"titles": titles})
}

func (s *server) getTitle(w http.ResponseWriter, r *http.Request) {
	titleID, err := pathID(r, "title_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	t, err := s.Titles.Get(r.Context(), titleID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, t)
}

func (s *server) getPoster(w http.ResponseWriter, r *http.Request) {
	titleID, err := pathID(r, "title_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	poster, err := s.Titles.Poster(r.Context(), titleID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", poster.MediaType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	// A new picture has a new address. The end keeps old ones from staying longer
	// than TMDB allows.
	w.Header().Set("Cache-Control", "public, max-age=604800, immutable")
	if _, err := w.Write(poster.Image); err != nil {
		s.Logger.DebugContext(r.Context(), "write poster", "request_id", requestID(r.Context()), "error", err)
	}
}

func (s *server) listEvents(w http.ResponseWriter, r *http.Request) {
	events, err := s.Events.List(r.Context())
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, map[string]any{"events": events})
}

func (s *server) getEvent(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	e, err := s.Events.Get(r.Context(), eventID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, e)
}

func (s *server) getSeats(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	seatMap, err := s.Events.SeatMap(r.Context(), eventID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, seatMap)
}

// maxTogether is the most seats that any event allows in one hold, by a check in
// the database.
const maxTogether = 10

func (s *server) suggestSeats(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	count, err := strconv.Atoi(r.URL.Query().Get("count"))
	if err != nil || count < 1 || count > maxTogether {
		s.writeError(w, r, invalidRequest("The number of seats must be from 1 to 10."))
		return
	}
	var sectionID int64 // 0 means anywhere
	if text := r.URL.Query().Get("section_id"); text != "" {
		if sectionID, err = strconv.ParseInt(text, 10, 64); err != nil || sectionID < 1 {
			s.writeError(w, r, invalidRequest("The section must be the id of one."))
			return
		}
	}
	groups, err := s.Events.SeatsTogether(r.Context(), eventID, count, sectionID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	s.writeJSON(w, r, http.StatusOK, map[string]any{"groups": groups})
}
