package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jainishbharti05/seatgate/api/internal/seatmap"
)

// heartbeat is how long a stream may be silent. Proxies close connections that
// look unused, after a minute for nginx and for an AWS load balancer.
var heartbeat = 15 * time.Second

// streamWriteTimeout ends streams to browsers that are gone without a goodbye.
const streamWriteTimeout = 10 * time.Second

// streamSeats sends the seats of an event as they change, until the visitor
// leaves or this process stops. The browser then connects again.
func (s *server) streamSeats(w http.ResponseWriter, r *http.Request) {
	eventID, err := pathID(r, "event_id")
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	startCtx, cancel := context.WithTimeout(r.Context(), requestTimeout)
	defer cancel()
	viewer, err := s.Seats.Watch(startCtx, eventID)
	if err != nil {
		s.writeError(w, r, err)
		return
	}
	defer viewer.Close()

	// The server's own limit on reading a request would end this one too.
	// ResponseController reaches the connection behind the wrapped writer.
	conn := http.NewResponseController(w)
	if err := conn.SetReadDeadline(time.Time{}); err != nil {
		s.writeError(w, r, fmt.Errorf("prepare stream: %w", err))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // tells nginx to pass each message on at once
	for {
		text, err := nextText(r.Context(), viewer)
		if err != nil {
			return // the visitor left or this process stops
		}
		if conn.SetWriteDeadline(time.Now().Add(streamWriteTimeout)) != nil {
			return
		}
		if _, err := w.Write(text); err != nil {
			return
		}
		if conn.Flush() != nil {
			return
		}
	}
}

// nextText waits for the next message, or returns a comment line, which
// browsers ignore, when it is time for a heartbeat.
func nextText(ctx context.Context, viewer *seatmap.Viewer) ([]byte, error) {
	waitCtx, cancel := context.WithTimeout(ctx, heartbeat)
	defer cancel()
	m, err := viewer.Next(waitCtx)
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return []byte(": still here\n\n"), nil
	}
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "event: %s\ndata: %s\n\n", m.Event, m.Data), nil
}
