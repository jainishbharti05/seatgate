// Package fakepay is a small server that speaks the part of Stripe's API that
// SeatGate uses. Tests and load tests point the real Stripe client at it,
// because the Stripe sandbox allows only 25 requests a second. It keeps
// everything in memory. The real service never imports it.
package fakepay

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	mathrand "math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

// Config says how the server behaves. Rates go from 0 (never) to 1 (always).
type Config struct {
	WebhookURL    string // empty means no webhooks
	WebhookSecret string
	MinDelay      time.Duration // before each answer
	MaxDelay      time.Duration
	DuplicateRate float64 // webhooks sent twice
	DropRate      float64 // webhooks never sent
	DeclineRate   float64 // cards declined, on top of those that ask for it
	Logger        *slog.Logger
}

// Intent is a PaymentIntent, with Stripe's field names.
type Intent struct {
	ID               string            `json:"id"`
	Object           string            `json:"object"`
	Amount           int64             `json:"amount"`
	AmountCapturable int64             `json:"amount_capturable"`
	AmountReceived   int64             `json:"amount_received"`
	CaptureMethod    string            `json:"capture_method"`
	ClientSecret     string            `json:"client_secret"`
	Created          int64             `json:"created"`
	Currency         string            `json:"currency"`
	Livemode         bool              `json:"livemode"`
	Metadata         map[string]string `json:"metadata"`
	Status           string            `json:"status"`

	// Stripe has this on the charge, and list answers with it there.
	AmountRefunded int64 `json:"-"`
}

// Refunded says whether all the money went back.
func (pi *Intent) Refunded() bool {
	return pi.AmountRefunded > 0 && pi.AmountRefunded >= pi.AmountReceived
}

const (
	requiresPaymentMethod = string(stripe.PaymentIntentStatusRequiresPaymentMethod)
	requiresAction        = string(stripe.PaymentIntentStatusRequiresAction)
	requiresCapture       = string(stripe.PaymentIntentStatusRequiresCapture)
	succeeded             = string(stripe.PaymentIntentStatusSucceeded)
	canceled              = string(stripe.PaymentIntentStatusCanceled)
)

// Fault is a way in which Stripe can fail.
type Fault int

const (
	// ErrorBefore answers 500 and does nothing.
	ErrorBefore Fault = iota + 1
	// ErrorAfter does the work and then answers 500.
	ErrorAfter
	// LostAnswer does the work and then drops the connection.
	LostAnswer
)

// Moment says when Interrupt strikes.
type Moment int

const (
	Before Moment = iota // the request never arrives
	After                // the work is done, but nobody hears the answer
)

type interruption struct {
	when Moment
	f    func()
}

type answer struct {
	status int
	body   []byte
}

// stored is what an idempotency key remembers. A nil answer means that the
// first request is still running.
type stored struct {
	request string
	answer  *answer
}

type Server struct {
	cfg  Config
	mux  *http.ServeMux
	sent sync.WaitGroup // webhooks on their way

	mu      sync.Mutex // guards everything below
	intents map[string]*Intent
	order   []*Intent // oldest first
	keys    map[string]*stored
	faults  map[string]Fault
	cuts    map[string]interruption
}

func New(cfg Config) *Server {
	if cfg.Logger == nil {
		cfg.Logger = slog.New(slog.DiscardHandler)
	}
	s := &Server{
		cfg: cfg, mux: http.NewServeMux(),
		intents: map[string]*Intent{}, keys: map[string]*stored{}, faults: map[string]Fault{},
		cuts: map[string]interruption{},
	}
	s.mux.HandleFunc("GET /healthz", func(http.ResponseWriter, *http.Request) {})
	s.handle("POST /v1/payment_intents", "create", s.create)
	s.handle("GET /v1/payment_intents", "list", s.list)
	s.handle("GET /v1/payment_intents/{id}", "get", s.withIntent(func(pi *Intent, _ *http.Request) (int, any) {
		return http.StatusOK, pi
	}))
	s.handle("POST /v1/payment_intents/{id}/confirm", "confirm", s.withIntent(s.confirm))
	s.handle("POST /v1/payment_intents/{id}/capture", "capture", s.withIntent(s.capture))
	s.handle("POST /v1/payment_intents/{id}/cancel", "cancel", s.withIntent(s.cancel))
	s.handle("POST /v1/refunds", "refund", s.refund)
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) { s.mux.ServeHTTP(w, r) }

// Break makes an operation (create, get, list, confirm, capture, cancel or
// refund) fail in the given way until Fix is called.
func (s *Server) Break(operation string, f Fault) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.faults[operation] = f
}

func (s *Server) Fix(operation string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.faults, operation)
}

// Interrupt runs f during the next request for an operation and then drops the
// connection. Tests use it to kill a process at an exact step.
func (s *Server) Interrupt(operation string, when Moment, f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cuts[operation] = interruption{when, f}
}

// Intent returns a copy of a PaymentIntent, or an empty one if there is none.
func (s *Server) Intent(id string) Intent {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pi := s.intents[id]; pi != nil {
		return *pi
	}
	return Intent{}
}

// Intents returns a copy of every PaymentIntent.
func (s *Server) Intents() []Intent {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []Intent
	for _, pi := range s.intents {
		all = append(all, *pi)
	}
	return all
}

// Pay does what a shopper with a good card does.
func (s *Server) Pay(id string) error { return s.payWith(id, "pm_card_visa") }

// Decline does what a shopper with a bad card does.
func (s *Server) Decline(id string) error { return s.payWith(id, "pm_card_visa_chargeDeclined") }

func (s *Server) payWith(id, card string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	pi := s.intents[id]
	if pi == nil {
		return fmt.Errorf("no PaymentIntent %q", id)
	}
	if status, body := s.pay(pi, card); status != http.StatusOK {
		return fmt.Errorf("status %d: %v", status, body)
	}
	return nil
}

// Change edits a PaymentIntent behind the back of the service, as a bank or a
// person in the Stripe dashboard could. It sends no webhook.
func (s *Server) Change(id string, edit func(*Intent)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	edit(s.intents[id])
}

// Wait returns when every webhook so far was delivered or given up on.
func (s *Server) Wait() { s.sent.Wait() }

// An operation runs with the lock held and returns a status and a JSON body.
type operation func(r *http.Request) (int, any)

// handle adds what all endpoints share: the key check, idempotency, delays and
// faults.
func (s *Server) handle(pattern, name string, op operation) {
	s.mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		// The web app calls from another origin, as it does with Stripe.
		w.Header().Set("Access-Control-Allow-Origin", "*")
		if err := r.ParseForm(); err != nil {
			write(w, encode(invalidRequest("", "The form could not be read.")))
			return
		}
		if !s.authorized(r, name) {
			write(w, encode(http.StatusUnauthorized, stripeError("invalid_request_error", "", "Invalid API key provided.")))
			return
		}

		key := r.Header.Get("Idempotency-Key")
		if r.Method == http.MethodGet {
			key = ""
		}
		request := r.URL.Path + "?" + r.Form.Encode()
		s.mu.Lock()
		cut, interrupted := s.cuts[name]
		delete(s.cuts, name)
		if interrupted && cut.when == Before {
			s.mu.Unlock()
			cut.f()
			panic(http.ErrAbortHandler) // net/http's way to drop a connection
		}
		first := s.keys[key]
		if key != "" && first == nil {
			s.keys[key] = &stored{request: request}
		}
		fault := s.faults[name]
		s.mu.Unlock()

		if key != "" && first != nil {
			s.replay(w, first, request, fault)
			return
		}
		time.Sleep(s.cfg.MinDelay + mathrand.N(max(1, s.cfg.MaxDelay-s.cfg.MinDelay)))

		s.mu.Lock()
		a := s.run(op, r, fault)
		if key != "" {
			s.keys[key].answer = &a
		}
		s.mu.Unlock()
		if interrupted {
			cut.f()
		}
		if fault == LostAnswer || interrupted {
			panic(http.ErrAbortHandler)
		}
		write(w, a)
	})
}

func (s *Server) authorized(r *http.Request, operation string) bool {
	if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer sk_test_") {
		return true
	}
	// Browsers confirm with the client secret, which belongs to one payment.
	pi := s.Intent(r.PathValue("id"))
	return operation == "confirm" && pi.ID != "" && r.Form.Get("client_secret") == pi.ClientSecret
}

func (s *Server) run(op operation, r *http.Request, fault Fault) answer {
	broken := stripeError("api_error", "", "Something went wrong at fakepay.")
	if fault == ErrorBefore {
		return encode(http.StatusInternalServerError, broken)
	}
	a := encode(op(r))
	if fault == ErrorAfter {
		return encode(http.StatusInternalServerError, broken)
	}
	return a
}

func (s *Server) replay(w http.ResponseWriter, first *stored, request string, fault Fault) {
	s.mu.Lock()
	a := first.answer
	s.mu.Unlock()
	switch {
	case first.request != request:
		write(w, encode(http.StatusBadRequest, stripeError("idempotency_error", "", "Keys for idempotent requests can only be used with the same parameters they were first used with.")))
	case a == nil:
		write(w, encode(http.StatusConflict, stripeError("idempotency_error", "idempotency_key_in_use", "Another request with this key is still running.")))
	case fault == LostAnswer:
		panic(http.ErrAbortHandler)
	default:
		w.Header().Set("Idempotent-Replayed", "true")
		write(w, *a)
	}
}

func (s *Server) create(r *http.Request) (int, any) {
	var amount int64
	if _, err := fmt.Sscan(r.Form.Get("amount"), &amount); err != nil || amount < 50 {
		return invalidRequest("amount_too_small", "Amount must be at least 50 cents.")
	}
	if r.Form.Get("currency") != "usd" || r.Form.Get("capture_method") != "manual" {
		return invalidRequest("", "fakepay supports only usd and manual capture.")
	}
	metadata := map[string]string{}
	for name, values := range r.Form {
		if inner, ok := strings.CutPrefix(name, "metadata["); ok {
			metadata[strings.TrimSuffix(inner, "]")] = values[0]
		}
	}
	id := "pi_" + rand.Text()
	pi := &Intent{
		ID: id, Object: "payment_intent", Amount: amount, CaptureMethod: "manual",
		ClientSecret: id + "_secret_" + rand.Text(), Created: time.Now().Unix(), Currency: "usd",
		Metadata: metadata, Status: requiresPaymentMethod,
	}
	s.intents[id] = pi
	s.order = append(s.order, pi)
	return http.StatusOK, pi
}

// list answers newest first, in pages, as Stripe does.
func (s *Server) list(r *http.Request) (int, any) {
	number := func(name string, otherwise int64) int64 {
		if n, err := strconv.ParseInt(r.Form.Get(name), 10, 64); err == nil {
			return n
		}
		return otherwise
	}
	oldest, limit := number("created[gte]", 0), number("limit", 10)

	// The charge is part of the answer only because the audit asks for it.
	type listed struct {
		*Intent
		LatestCharge any `json:"latest_charge"`
	}
	page, more := []listed{}, false
	after := r.Form.Get("starting_after")
	for _, pi := range slices.Backward(s.order) {
		if after != "" { // skip to the end of the page before
			if pi.ID == after {
				after = ""
			}
			continue
		}
		if pi.Created < oldest {
			continue
		}
		if int64(len(page)) == limit {
			more = true
			break
		}
		entry := listed{Intent: pi}
		if pi.Status == succeeded {
			entry.LatestCharge = map[string]any{"id": "ch_" + pi.ID, "object": "charge",
				"refunded": pi.Refunded(), "amount_refunded": pi.AmountRefunded}
		}
		page = append(page, entry)
	}
	return http.StatusOK, map[string]any{"object": "list", "url": "/v1/payment_intents", "has_more": more, "data": page}
}

// withIntent finds the PaymentIntent that the URL names.
func (s *Server) withIntent(op func(*Intent, *http.Request) (int, any)) operation {
	return func(r *http.Request) (int, any) {
		pi := s.intents[r.PathValue("id")]
		if pi == nil {
			return http.StatusNotFound, stripeError("invalid_request_error", "resource_missing", "No such payment_intent.")
		}
		return op(pi, r)
	}
}

func (s *Server) confirm(pi *Intent, r *http.Request) (int, any) {
	return s.pay(pi, r.Form.Get("payment_method"))
}

func (s *Server) pay(pi *Intent, card string) (int, any) {
	if pi.Status != requiresPaymentMethod && pi.Status != requiresAction {
		return unexpectedState(pi)
	}
	if strings.HasSuffix(card, "authenticationRequired") {
		// The shopper would now have to approve it at their bank. That never
		// happens here, but another card can be used.
		pi.Status = requiresAction
		return http.StatusOK, pi
	}
	if strings.HasSuffix(card, "chargeDeclined") || mathrand.Float64() < s.cfg.DeclineRate {
		s.send(stripe.EventTypePaymentIntentPaymentFailed, pi)
		return http.StatusPaymentRequired, withPaymentIntent(stripeError("card_error", "card_declined", "Your card was declined."), pi)
	}
	pi.Status, pi.AmountCapturable = requiresCapture, pi.Amount
	s.send(stripe.EventTypePaymentIntentAmountCapturableUpdated, pi)
	return http.StatusOK, pi
}

func (s *Server) capture(pi *Intent, _ *http.Request) (int, any) {
	if pi.Status != requiresCapture {
		return unexpectedState(pi)
	}
	pi.Status, pi.AmountReceived, pi.AmountCapturable = succeeded, pi.AmountCapturable, 0
	s.send(stripe.EventTypePaymentIntentSucceeded, pi)
	return http.StatusOK, pi
}

func (s *Server) cancel(pi *Intent, _ *http.Request) (int, any) {
	if pi.Status == succeeded || pi.Status == canceled {
		return unexpectedState(pi)
	}
	pi.Status, pi.AmountCapturable = canceled, 0
	s.send(stripe.EventTypePaymentIntentCanceled, pi)
	return http.StatusOK, pi
}

func (s *Server) refund(r *http.Request) (int, any) {
	pi := s.intents[r.Form.Get("payment_intent")]
	if pi == nil || pi.Status != succeeded {
		return invalidRequest("resource_missing", "There is no charge to refund.")
	}
	if pi.Refunded() {
		return invalidRequest("charge_already_refunded", "The charge has already been refunded.")
	}
	pi.AmountRefunded += pi.AmountReceived
	return http.StatusOK, map[string]any{
		"id": "re_" + rand.Text(), "object": "refund", "amount": pi.AmountReceived,
		"currency": pi.Currency, "payment_intent": pi.ID, "status": "succeeded",
	}
}

// send delivers an event in the background. The caller holds the lock, so the
// payload shows the state at this moment.
func (s *Server) send(eventType stripe.EventType, pi *Intent) {
	if s.cfg.WebhookURL == "" || mathrand.Float64() < s.cfg.DropRate {
		return
	}
	payload, err := json.Marshal(map[string]any{
		"id": "evt_" + rand.Text(), "object": "event", "api_version": stripe.APIVersion,
		"created": time.Now().Unix(), "livemode": false, "type": eventType,
		"data": map[string]any{"object": pi},
	})
	if err != nil {
		panic(err) // a map of plain values always encodes
	}
	times := 1
	if mathrand.Float64() < s.cfg.DuplicateRate {
		times = 2
	}
	for range times {
		s.sent.Go(func() { s.deliver(payload) })
	}
}

func (s *Server) deliver(payload []byte) {
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: s.cfg.WebhookSecret})
	req, err := http.NewRequest(http.MethodPost, s.cfg.WebhookURL, bytes.NewReader(payload))
	if err != nil {
		s.cfg.Logger.Error("webhook", "error", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Stripe-Signature", signed.Header)
	client := http.Client{Timeout: 10 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		// Stripe would try again later. SeatGate must cope without that.
		s.cfg.Logger.Warn("webhook not delivered", "error", err)
		return
	}
	defer res.Body.Close()
	io.Copy(io.Discard, res.Body) // so the connection can be used again
	if res.StatusCode != http.StatusOK {
		s.cfg.Logger.Warn("webhook refused", "status", res.StatusCode)
	}
}

func stripeError(errorType, code, message string) map[string]any {
	e := map[string]any{"type": errorType, "message": message}
	if code != "" {
		e["code"] = code
	}
	return map[string]any{"error": e}
}

func invalidRequest(code, message string) (int, map[string]any) {
	return http.StatusBadRequest, stripeError("invalid_request_error", code, message)
}

func unexpectedState(pi *Intent) (int, any) {
	status, body := invalidRequest("payment_intent_unexpected_state", "This PaymentIntent has the status "+pi.Status+".")
	return status, withPaymentIntent(body, pi)
}

// withPaymentIntent adds what Stripe adds to some errors. It has the client
// secret in it, so tests can notice when such an error is logged.
func withPaymentIntent(body map[string]any, pi *Intent) map[string]any {
	body["error"].(map[string]any)["payment_intent"] = pi
	return body
}

func encode(status int, body any) answer {
	b, err := json.Marshal(body)
	if err != nil {
		panic(err) // plain structs and maps always encode
	}
	return answer{status, b}
}

func write(w http.ResponseWriter, a answer) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Request-Id", "req_"+rand.Text())
	if a.status == http.StatusInternalServerError {
		w.Header().Set("Stripe-Should-Retry", "false") // the key would only replay it
	}
	w.WriteHeader(a.status)
	w.Write(a.body)
}
