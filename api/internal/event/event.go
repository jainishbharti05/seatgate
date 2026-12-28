// Package event creates and reads events and their seats.
package event

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
	"github.com/jainishbharti05/seatgate/api/internal/title"
)

// CancelNotice is how long before the start a booking can still be canceled.
const CancelNotice = 24 * time.Hour

// ErrNotFound is returned when there is no event with the given id.
var ErrNotFound = errors.New("event not found")

// Event is one showtime of a title, and the Event schema in docs/openapi.yaml.
type Event struct {
	ID              uuid.UUID `json:"id"`
	TitleID         uuid.UUID `json:"title_id"`
	Name            string    `json:"name"` // of the title
	Category        string    `json:"category"`
	Artwork         string    `json:"artwork"`
	PosterURL       string    `json:"poster_url"`
	TMDBID          *int32    `json:"tmdb_id"`
	Venue           string    `json:"venue"`
	City            string    `json:"city"`
	TimeZone        string    `json:"time_zone"` // of the venue
	StartsAt        time.Time `json:"starts_at"`
	CancelUntil     time.Time `json:"cancel_until"` // the last moment to cancel a booking
	LobbyOpensAt    time.Time `json:"lobby_opens_at"`
	SaleStartsAt    time.Time `json:"sale_starts_at"`
	Currency        string    `json:"currency"`
	AdmitPerMinute  int32     `json:"admit_per_minute"`
	MaxSeatsPerHold int32     `json:"max_seats_per_hold"`
	MaxSeatsPerUser int32     `json:"max_seats_per_user"` // in all of their bookings together
}

// SeatMap is the SeatMap schema in docs/openapi.yaml.
type SeatMap struct {
	EventID  uuid.UUID `json:"event_id"`
	Sections []Section `json:"sections"`
}

type Section struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	PriceCents int64  `json:"price_cents"`
	Rows       []Row  `json:"rows"`
}

type Row struct {
	Label string `json:"label"`
	Seats []Seat `json:"seats"`
}

type Seat struct {
	ID     int64  `json:"id"`
	Number int32  `json:"number"`
	State  string `json:"state"` // available, held or sold
}

type Service struct {
	pool    *pgxpool.Pool
	queries *store.Queries
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{pool: pool, queries: store.New(pool)}
}

// List returns all events, soonest first.
func (s *Service) List(ctx context.Context) ([]Event, error) {
	rows, err := s.queries.ListEvents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list events: %w", err)
	}
	events := make([]Event, len(rows))
	for i, row := range rows {
		events[i] = FromRow(store.GetEventRow(row))
	}
	return events, nil
}

// Get returns one event, or ErrNotFound.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (Event, error) {
	row, err := s.queries.GetEvent(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Event{}, ErrNotFound
	}
	if err != nil {
		return Event{}, fmt.Errorf("read event: %w", err)
	}
	return FromRow(row), nil
}

// FromRow also takes the rows of ListEvents, which have the same fields. Package
// booking uses it for the event of a booking.
func FromRow(row store.GetEventRow) Event {
	e := row.Event
	return Event{
		ID:              e.ID,
		TitleID:         e.TitleID,
		Name:            row.Name,
		Category:        row.Category,
		Artwork:         row.Artwork,
		PosterURL:       title.PosterURL(e.TitleID, row.PosterKey),
		TMDBID:          row.TmdbID,
		Venue:           row.Venue,
		City:            row.City,
		TimeZone:        row.TimeZone,
		StartsAt:        e.StartsAt.UTC(),
		CancelUntil:     e.StartsAt.Add(-CancelNotice).UTC(),
		LobbyOpensAt:    e.LobbyOpensAt.UTC(),
		SaleStartsAt:    e.SaleStartsAt.UTC(),
		Currency:        e.Currency,
		AdmitPerMinute:  e.AdmitPerMinute,
		MaxSeatsPerHold: e.MaxSeatsPerHold,
		MaxSeatsPerUser: e.MaxSeatsPerUser,
	}
}

// SeatMap returns every seat of an event, grouped by section and row.
func (s *Service) SeatMap(ctx context.Context, eventID uuid.UUID) (SeatMap, error) {
	seats, err := s.queries.SeatMap(ctx, eventID)
	if err != nil {
		return SeatMap{}, fmt.Errorf("read seat map: %w", err)
	}
	if len(seats) == 0 {
		exists, err := s.queries.EventExists(ctx, eventID)
		if err != nil {
			return SeatMap{}, fmt.Errorf("check event exists: %w", err)
		}
		if !exists {
			return SeatMap{}, ErrNotFound
		}
	}
	return SeatMap{EventID: eventID, Sections: group(seats)}, nil
}

// group nests the flat query result. The query sorts by section and row, so a
// new section or row starts exactly where the value changes.
func group(seats []store.SeatMapRow) []Section {
	sections := []Section{} // not nil, because nil becomes null in JSON
	for _, seat := range seats {
		if len(sections) == 0 || sections[len(sections)-1].ID != seat.SectionID {
			sections = append(sections, Section{
				ID: seat.SectionID, Name: seat.SectionName, PriceCents: seat.PriceCents,
			})
		}
		section := &sections[len(sections)-1]
		if len(section.Rows) == 0 || section.Rows[len(section.Rows)-1].Label != seat.RowLabel {
			section.Rows = append(section.Rows, Row{Label: seat.RowLabel})
		}
		row := &section.Rows[len(section.Rows)-1]
		row.Seats = append(row.Seats, Seat{ID: seat.SeatID, Number: seat.SeatNumber, State: seat.State})
	}
	return sections
}
