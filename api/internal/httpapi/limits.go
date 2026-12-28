package httpapi

import (
	"context"
	"net/http"
	"net/netip"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/jainishbharti05/seatgate/api/internal/ratelimit"
)

const (
	// bookingLimit is how many requests to one group of booking endpoints run at
	// once in this process. Another bookingBacklog wait up to bookingWait for a
	// place. docs/ARCHITECTURE.md says how this fits the database connections.
	bookingLimit   = 40
	bookingBacklog = 40
	bookingWait    = time.Second

	overCapacityRetry = 2 * time.Second
)

// findClientIP reads the address that the load balancer in front of us adds at
// the end of X-Forwarded-For. A visitor can write anything before it.
var findClientIP = middleware.ClientIPFromXFFTrustedProxies(1)

// clientAddress is the visitor's address, as a key for the rate limits.
func clientAddress(r *http.Request) string {
	ip := middleware.GetClientIPAddr(r.Context())
	if !ip.IsValid() { // no load balancer, as in tests
		addr, err := netip.ParseAddrPort(r.RemoteAddr)
		if err != nil {
			return r.RemoteAddr
		}
		ip = addr.Addr().Unmap()
	}
	if ip.Is6() {
		// One customer gets at least a /64, which is more addresses than anyone
		// could count one by one.
		if network, err := ip.Prefix(64); err == nil {
			return network.String()
		}
	}
	return ip.String()
}

func (s *server) limitIP(next http.Handler) http.Handler {
	return s.limitRate(next, s.Limits.IP, func(r *http.Request) string { return "ip:" + clientAddress(r) })
}

func (s *server) limitSignIn(next http.Handler) http.Handler {
	return s.limitRate(next, s.Limits.SignIn, func(r *http.Request) string { return "sign-in:" + clientAddress(r) })
}

func (s *server) limitCodes(next http.Handler) http.Handler {
	return s.limitRate(next, s.Limits.SignIn, func(r *http.Request) string { return "sign-in-code:" + clientAddress(r) })
}

func (s *server) limitAdminSignIn(next http.Handler) http.Handler {
	return s.limitRate(next, s.Limits.AdminSignIn, func(r *http.Request) string { return "admin-sign-in:" + clientAddress(r) })
}

// limitUser is only for routes behind requireUser.
func (s *server) limitUser(next http.Handler) http.Handler {
	return s.limitRate(next, s.Limits.User, func(r *http.Request) string { return "user:" + userID(r).String() })
}

func (s *server) limitRate(next http.Handler, limit ratelimit.Limit, key func(*http.Request) string) http.Handler {
	if s.RateLimiter == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if wait := s.RateLimiter.Take(r.Context(), key(r), limit); wait > 0 {
			s.writeError(w, r, tryLater(errRateLimited, wait))
			return
		}
		next.ServeHTTP(w, r)
	})
}

// limitInProgress refuses requests early when more are running than the database
// can use. chi has the same as ThrottleWithOpts, but that answers with plain
// text, and clients expect our error format.
func (s *server) limitInProgress(next http.Handler) http.Handler {
	// Channels with a fixed size count here: sending takes a place and
	// receiving frees it.
	admitted := make(chan struct{}, bookingLimit+bookingBacklog)
	running := make(chan struct{}, bookingLimit)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case admitted <- struct{}{}:
			defer func() { <-admitted }()
		default:
			s.writeError(w, r, tryLater(errOverCapacity, overCapacityRetry))
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), bookingWait)
		defer cancel()
		select {
		case running <- struct{}{}:
			defer func() { <-running }()
		case <-ctx.Done():
			s.writeError(w, r, tryLater(errOverCapacity, overCapacityRetry))
			return
		}
		next.ServeHTTP(w, r)
	})
}
