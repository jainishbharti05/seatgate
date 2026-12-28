// Package title reads what is on: films, concerts and other titles, with the
// venues and times at which they can be seen.
package title

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// ErrNotFound is returned when there is no title with the given id.
var ErrNotFound = errors.New("title not found")

// Title is the Title schema in docs/openapi.yaml.
type Title struct {
	ID              uuid.UUID `json:"id"`
	Name            string    `json:"name"`
	Category        string    `json:"category"`
	Description     string    `json:"description"`
	Languages       []string  `json:"languages"`
	DurationMinutes *int32    `json:"duration_minutes"` // nil means not known
	MinAge          int32     `json:"min_age"`          // 0 means everyone
}

// WithVenues is the TitleWithVenues schema in docs/openapi.yaml. Go puts the
// fields of the embedded Title directly into the JSON object.
type WithVenues struct {
	Title
	Venues []Venue `json:"venues"`
}

type Venue struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	City      string     `json:"city"`
	Address   string     `json:"address"`
	Showtimes []Showtime `json:"showtimes"`
}

// Showtime is an event, seen from its title.
type Showtime struct {
	EventID      uuid.UUID `json:"event_id"`
	StartsAt     time.Time `json:"starts_at"`
	SaleStartsAt time.Time `json:"sale_starts_at"`
}

type Service struct{ queries *store.Queries }

func NewService(pool *pgxpool.Pool) *Service { return &Service{queries: store.New(pool)} }

// List returns the titles that have a showtime to come, soonest first.
func (s *Service) List(ctx context.Context) ([]Title, error) {
	rows, err := s.queries.ListTitles(ctx)
	if err != nil {
		return nil, fmt.Errorf("list titles: %w", err)
	}
	titles := make([]Title, len(rows))
	for i, row := range rows {
		titles[i] = fromRow(row)
	}
	return titles, nil
}

// Get returns a title with the showtimes to come, grouped by venue, or
// ErrNotFound. The venues are sorted by city and name.
func (s *Service) Get(ctx context.Context, id uuid.UUID) (WithVenues, error) {
	row, err := s.queries.GetTitle(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return WithVenues{}, ErrNotFound
	}
	if err != nil {
		return WithVenues{}, fmt.Errorf("read title: %w", err)
	}
	showtimes, err := s.queries.UpcomingShowtimes(ctx, id)
	if err != nil {
		return WithVenues{}, fmt.Errorf("read showtimes: %w", err)
	}
	return WithVenues{Title: fromRow(row), Venues: group(showtimes)}, nil
}

// group nests the flat query result. The query sorts by venue, so a new venue
// starts exactly where the id changes.
func group(rows []store.UpcomingShowtimesRow) []Venue {
	venues := []Venue{} // not nil, because nil becomes null in JSON
	for _, row := range rows {
		if len(venues) == 0 || venues[len(venues)-1].ID != row.VenueID {
			venues = append(venues, Venue{ID: row.VenueID, Name: row.VenueName, City: row.City, Address: row.Address})
		}
		venue := &venues[len(venues)-1]
		venue.Showtimes = append(venue.Showtimes, Showtime{
			EventID: row.EventID, StartsAt: row.StartsAt.UTC(), SaleStartsAt: row.SaleStartsAt.UTC(),
		})
	}
	return venues
}

func fromRow(row store.Title) Title {
	return Title{
		ID:              row.ID,
		Name:            row.Name,
		Category:        row.Category,
		Description:     row.Description,
		Languages:       row.Languages,
		DurationMinutes: row.DurationMinutes,
		MinAge:          row.MinAge,
	}
}
