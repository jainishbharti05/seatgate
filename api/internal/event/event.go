// Package event reads events and their seats.
package event

import (
	"context"
	"errors"
	"fmt"
	"uuid"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// ErrNotFound is returned when there is no event with the given id.
var ErrNotFound = errors.New("event not found")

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
	queries *store.Queries
}

func NewService(pool *pgxpool.Pool) *Service {
	return &Service{queries: store.New(pool)}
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
