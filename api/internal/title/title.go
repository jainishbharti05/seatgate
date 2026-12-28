// Package title reads what is on: films, concerts and other titles, with the
// venues and times at which they can be seen.
package title

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const (
	// listingLifetime is how old the list of titles and their availability can be.
	listingLifetime = 10 * time.Second
	// retryAfter is the pause after a list could not be read, so that a database
	// in trouble isn't asked again by every visitor.
	retryAfter  = time.Second
	readTimeout = 4 * time.Second
)

// ErrNotFound is returned when there is no title with the given id.
var ErrNotFound = errors.New("title not found")

// Availability says roughly how many seats of a showtime are left.
type Availability string

const (
	Available   Availability = "available"
	FillingFast Availability = "filling_fast" // from 50% sold
	AlmostFull  Availability = "almost_full"  // from 85% sold
	SoldOut     Availability = "sold_out"
)

func availability(sold, seats int64) Availability {
	switch {
	case sold >= seats:
		return SoldOut
	case sold*100 >= seats*85:
		return AlmostFull
	case sold*100 >= seats*50:
		return FillingFast
	default:
		return Available
	}
}

// Title is the Title schema in docs/openapi.yaml.
type Title struct {
	ID              uuid.UUID `json:"id"`
	Name            string    `json:"name"`
	Category        string    `json:"category"`
	Artwork         string    `json:"artwork"`    // empty means the drawing of the category
	PosterURL       string    `json:"poster_url"` // empty means there is only the drawing
	TMDBID          *int32    `json:"tmdb_id"`    // nil means it isn't from TMDB
	Description     string    `json:"description"`
	Languages       []string  `json:"languages"`
	DurationMinutes *int32    `json:"duration_minutes"` // nil means not known
	MinAge          *int32    `json:"min_age"`          // 0 means everyone, nil not known
}

// Showtime is an event, seen from its title.
type Showtime struct {
	EventID      uuid.UUID    `json:"event_id"`
	StartsAt     time.Time    `json:"starts_at"`
	SaleStartsAt time.Time    `json:"sale_starts_at"`
	FromCents    int64        `json:"from_cents"` // the cheapest seat
	Availability Availability `json:"availability"`
}

// Listed is the ListedTitle schema in docs/openapi.yaml. Go puts the fields of
// the embedded Title directly into the JSON object.
type Listed struct {
	Title
	Showtimes []ListedShowtime `json:"showtimes"`
}

type ListedShowtime struct {
	Showtime
	Venue    string `json:"venue"`
	City     string `json:"city"`
	TimeZone string `json:"time_zone"`
}

// WithVenues is the TitleWithVenues schema in docs/openapi.yaml.
type WithVenues struct {
	Title
	Venues []Venue `json:"venues"`
}

type Venue struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	City      string     `json:"city"`
	Address   string     `json:"address"`
	TimeZone  string     `json:"time_zone"`
	Showtimes []Showtime `json:"showtimes"`
}

// Service keeps the list of titles in memory, because everyone who opens the
// home page needs it and it counts every seat. Postgres does the same work for
// 10 visitors as for 10,000.
type Service struct {
	queries *store.Queries

	mu      sync.Mutex // also held while reading, so only one request reads
	listing listing
	err     error
	next    time.Time // when to read again
}

// listing is never changed, only replaced. Requests can therefore share it.
type listing struct {
	titles       []Listed
	availability map[uuid.UUID]Availability // by event
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{queries: store.New(pool)} }

// List returns the titles that have a showtime to come, soonest first, as they
// were at most some seconds ago. The caller must not change the result.
func (s *Service) List(ctx context.Context) ([]Listed, error) {
	l, err := s.current(ctx)
	return l.titles, err
}

// current returns the listing from memory, or reads it if that one is too old.
// If reading fails, an old listing is better than none.
func (s *Service) current(ctx context.Context) (listing, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.next) {
		return s.listing, s.err
	}
	// Others wait for this result, so it must not end with this visitor's request.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), readTimeout)
	defer cancel()
	rows, err := s.queries.ListShowtimes(ctx)
	switch {
	case err == nil:
		s.listing, s.err, s.next = list(rows), nil, time.Now().Add(listingLifetime)
	case s.listing.titles != nil:
		s.next = time.Now().Add(retryAfter)
	default:
		s.err, s.next = fmt.Errorf("list titles: %w", err), time.Now().Add(retryAfter)
	}
	return s.listing, s.err
}

// list nests the flat query result. The first showtime of each title decides its
// place, and the query puts the soonest first.
func list(rows []store.ListShowtimesRow) listing {
	l := listing{titles: []Listed{}, availability: make(map[uuid.UUID]Availability, len(rows))}
	index := map[uuid.UUID]int{}
	for _, row := range rows {
		i, known := index[row.Title.ID]
		if !known {
			i = len(l.titles)
			index[row.Title.ID] = i
			l.titles = append(l.titles, Listed{Title: fromRow(row.Title)})
		}
		left := availability(row.Sold, row.Seats)
		l.availability[row.EventID] = left
		l.titles[i].Showtimes = append(l.titles[i].Showtimes, ListedShowtime{
			Showtime: Showtime{
				EventID: row.EventID, StartsAt: row.StartsAt.UTC(), SaleStartsAt: row.SaleStartsAt.UTC(),
				FromCents: row.FromCents, Availability: left,
			},
			Venue: row.Venue, City: row.City, TimeZone: row.TimeZone,
		})
	}
	return l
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
	l, err := s.current(ctx)
	if err != nil {
		return WithVenues{}, err
	}
	return WithVenues{Title: fromRow(row), Venues: group(showtimes, l.availability)}, nil
}

// group nests the flat query result. The query sorts by venue, so a new venue
// starts exactly where the id changes.
func group(rows []store.UpcomingShowtimesRow, left map[uuid.UUID]Availability) []Venue {
	venues := []Venue{} // not nil, because nil becomes null in JSON
	for _, row := range rows {
		if len(venues) == 0 || venues[len(venues)-1].ID != row.VenueID {
			venues = append(venues, Venue{
				ID: row.VenueID, Name: row.VenueName, City: row.City, Address: row.Address, TimeZone: row.TimeZone,
			})
		}
		venue := &venues[len(venues)-1]
		venue.Showtimes = append(venue.Showtimes, Showtime{
			EventID: row.EventID, StartsAt: row.StartsAt.UTC(), SaleStartsAt: row.SaleStartsAt.UTC(), FromCents: row.FromCents,
			// A showtime that is newer than the listing has sold next to nothing.
			Availability: cmp.Or(left[row.EventID], Available),
		})
	}
	return venues
}

func fromRow(row store.Title) Title {
	return Title{
		ID:              row.ID,
		Name:            row.Name,
		Category:        row.Category,
		Artwork:         row.Artwork,
		PosterURL:       PosterURL(row.ID, row.PosterKey),
		TMDBID:          row.TmdbID,
		Description:     row.Description,
		Languages:       row.Languages,
		DurationMinutes: row.DurationMinutes,
		MinAge:          row.MinAge,
	}
}

// PosterURL has the key in it, so a new picture gets a new address and browsers
// can keep the old one. Without a key there is no poster.
func PosterURL(id uuid.UUID, key string) string {
	if key == "" {
		return ""
	}
	return "/api/titles/" + id.String() + "/poster?v=" + key
}

// Poster is a picture as TMDB delivered it.
type Poster struct {
	MediaType string
	Image     []byte
}

// Poster returns the poster of a title, or ErrNotFound if it has none.
func (s *Service) Poster(ctx context.Context, id uuid.UUID) (Poster, error) {
	row, err := s.queries.GetPoster(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Poster{}, ErrNotFound
	}
	if err != nil {
		return Poster{}, fmt.Errorf("read poster: %w", err)
	}
	return Poster{MediaType: row.MediaType, Image: row.Image}, nil
}
