// Package gate decides at the entrance who gets in. docs/adr/0018 explains it.
package gate

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/event"
	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/ticket"
)

// What a scan can lead to. Only Admitted lets someone in.
const (
	Admitted    = "admitted"
	AlreadyUsed = "already_used"
	OtherEvent  = "other_event" // the ticket is good, but for something else
	NotValid    = "not_valid"   // no paid ticket has this code
)

// Answer is the ScanAnswer schema in docs/openapi.yaml.
type Answer struct {
	Result string `json:"result"`
	// Seat and UsedAt are set for Admitted and AlreadyUsed.
	Seat   *Seat      `json:"seat,omitempty"`
	UsedAt *time.Time `json:"used_at,omitempty"`
	// Event is where the ticket belongs, only for OtherEvent.
	Event *event.Event `json:"event,omitempty"`
}

type Seat struct {
	Section string `json:"section"`
	Row     string `json:"row"`
	Number  int32  `json:"number"`
}

type Service struct {
	queries *store.Queries
	events  *event.Service
	codes   ticket.Codes
}

func NewService(pool *pgxpool.Pool, codes ticket.Codes) *Service {
	return &Service{queries: store.New(pool), events: event.NewService(pool), codes: codes}
}

// Scan uses the ticket with this code, once. The scanner makes up a new scanID
// for each ticket it is shown. If the answer gets lost, it sends the same scan
// again and gets the same answer, instead of hearing that the ticket was used.
func (s *Service) Scan(ctx context.Context, eventID, scanID uuid.UUID, code string) (Answer, error) {
	ticketID, err := s.codes.Parse(code)
	if err != nil {
		return Answer{Result: NotValid}, nil
	}
	err = s.queries.UseTicket(ctx, store.UseTicketParams{TicketID: ticketID, ScanID: scanID, EventID: eventID})
	if err != nil {
		return Answer{}, fmt.Errorf("use ticket: %w", err)
	}
	// Whether this scan or another one has used the ticket, the row now says so.
	t, err := s.queries.ScannedTicket(ctx, ticketID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Answer{Result: NotValid}, nil
	}
	if err != nil {
		return Answer{}, fmt.Errorf("read scanned ticket: %w", err)
	}
	if t.EventID != eventID {
		e, err := s.events.Get(ctx, t.EventID)
		if err != nil {
			return Answer{}, err
		}
		return Answer{Result: OtherEvent, Event: &e}, nil
	}
	if t.UsedAt == nil {
		// Its booking was confirmed between the two queries. The next scan works.
		return Answer{}, errors.New("ticket is valid but was not marked as used")
	}
	answer := Answer{
		Result: AlreadyUsed,
		Seat:   &Seat{Section: t.SectionName, Row: t.RowLabel, Number: t.SeatNumber},
		UsedAt: new(t.UsedAt.UTC()),
	}
	if *t.ScanID == scanID {
		answer.Result = Admitted
	}
	return answer, nil
}
