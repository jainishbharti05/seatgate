package event

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the time zones, because the container has none
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const (
	maxNameLength  = 200
	maxTextLength  = 2_000
	maxLanguages   = 10
	maxMinutes     = 24 * 60
	maxMinAge      = 21
	maxAdmitRate   = 100_000
	maxSections    = 20
	maxRows        = 50
	maxSeatsPerRow = 50
	// maxSeats keeps the live seat map quick, which reads every seat 4 times a
	// second.
	maxSeats = 5_000
	// Stripe takes at least 50 cents and less than a million dollars at once.
	// The maximum leaves room for the seats of a whole hold.
	minPriceCents = 50
	maxPriceCents = 10_000_000

	defaultLobby    = 5 * time.Minute
	defaultTimeZone = "Asia/Kolkata"
	maxYears        = 5
)

// categories are the ones that the titles table allows.
var categories = []string{"movie", "concert", "comedy", "theatre", "sport"}

// errExists undoes what Create has added for an event that already exists.
var errExists = errors.New("event exists")

// InvalidError says in one sentence, meant for people, what is wrong with a
// request.
type InvalidError string

func (e InvalidError) Error() string { return string(e) }

func invalid(format string, args ...any) error { return InvalidError(fmt.Sprintf(format, args...)) }

// New is the NewEvent schema in docs/openapi.yaml.
type New struct {
	ID uuid.UUID `json:"id"`
	// Name and Category say which title this is a showtime of, and Venue and City
	// where. Create adds the ones that don't exist yet.
	Name     string `json:"name"`
	Category string `json:"category"`
	Venue    string `json:"venue"`
	City     string `json:"city"`
	// The next four describe a new title, and the two after them a new venue. If
	// the title or the venue exists, it stays as it is.
	Description     string   `json:"description"`
	Languages       []string `json:"languages"`
	DurationMinutes *int32   `json:"duration_minutes"` // nil means not known
	MinAge          int32    `json:"min_age"`          // 0 means everyone
	Address         string   `json:"address"`
	TimeZone        string   `json:"time_zone"` // empty means India's

	StartsAt     time.Time  `json:"starts_at"`
	SaleStartsAt time.Time  `json:"sale_starts_at"`
	LobbyOpensAt *time.Time `json:"lobby_opens_at"` // nil means some minutes before the sale
	// A pointer, so a missing rate is not taken for 0, which lets nobody in.
	AdmitPerMinute *int32       `json:"admit_per_minute"`
	Sections       []NewSection `json:"sections"`
}

type NewSection struct {
	Name        string `json:"name"`
	PriceCents  int64  `json:"price_cents"`
	Rows        int32  `json:"rows"`
	SeatsPerRow int32  `json:"seats_per_row"`
}

// checked returns n without spaces around names and with the default for the
// lobby, or an InvalidError.
func (n New) checked(now time.Time) (New, error) {
	n.Name, n.Venue, n.City = strings.TrimSpace(n.Name), strings.TrimSpace(n.Venue), strings.TrimSpace(n.City)
	n.Description, n.Address, n.TimeZone = strings.TrimSpace(n.Description), strings.TrimSpace(n.Address), cmp.Or(n.TimeZone, defaultTimeZone)
	languages := make([]string, len(n.Languages)) // never nil, which would be NULL
	for i, language := range n.Languages {
		languages[i] = strings.TrimSpace(language)
	}
	n.Languages = languages
	if n.LobbyOpensAt == nil {
		n.LobbyOpensAt = new(n.SaleStartsAt.Add(-defaultLobby))
	}
	switch {
	case n.ID == uuid.UUID{}:
		return New{}, invalid("The event needs an id.")
	case !validName(n.Name):
		return New{}, invalid("The event needs a name of at most %d characters.", maxNameLength)
	case !slices.Contains(categories, n.Category):
		return New{}, invalid("The category has to be one of %s.", strings.Join(categories, ", "))
	case !validName(n.Venue):
		return New{}, invalid("The event needs a venue of at most %d characters.", maxNameLength)
	case !validName(n.City):
		return New{}, invalid("The venue needs a city of at most %d characters.", maxNameLength)
	case utf8.RuneCountInString(n.Description) > maxTextLength:
		return New{}, invalid("The description can have at most %d characters.", maxTextLength)
	case len(n.Languages) > maxLanguages || slices.ContainsFunc(n.Languages, func(l string) bool { return !validName(l) }):
		return New{}, invalid("The event can have at most %d languages, each with a name.", maxLanguages)
	case n.DurationMinutes != nil && (*n.DurationMinutes < 1 || *n.DurationMinutes > maxMinutes):
		return New{}, invalid("The length has to be between 1 and %d minutes.", maxMinutes)
	case n.MinAge < 0 || n.MinAge > maxMinAge:
		return New{}, invalid("The age limit has to be between 0 and %d.", maxMinAge)
	case n.Address != "" && !validName(n.Address):
		return New{}, invalid("The address can have at most %d characters.", maxNameLength)
	case !validTimeZone(n.TimeZone):
		return New{}, invalid("The time zone has to be a name such as %s.", defaultTimeZone)
	case !n.StartsAt.After(now):
		return New{}, invalid("The event has to start in the future.")
	case n.StartsAt.After(now.AddDate(maxYears, 0, 0)) || n.LobbyOpensAt.Before(now.AddDate(-maxYears, 0, 0)):
		return New{}, invalid("The dates have to be within %d years from now.", maxYears)
	case !n.SaleStartsAt.Before(n.StartsAt):
		return New{}, invalid("The sale has to start before the event.")
	case n.LobbyOpensAt.After(n.SaleStartsAt):
		return New{}, invalid("The waiting room can't open after the sale starts.")
	case n.AdmitPerMinute == nil:
		return New{}, invalid("The event needs an admission rate.")
	case len(n.Sections) == 0 || len(n.Sections) > maxSections:
		return New{}, invalid("The event needs 1 to %d sections.", maxSections)
	}
	if err := checkRate(*n.AdmitPerMinute); err != nil {
		return New{}, err
	}

	sections, names, seats := make([]NewSection, len(n.Sections)), map[string]bool{}, int32(0)
	for i, s := range n.Sections {
		s.Name = strings.TrimSpace(s.Name)
		switch {
		case !validName(s.Name):
			return New{}, invalid("Each section needs a name of at most %d characters.", maxNameLength)
		case names[s.Name]:
			return New{}, invalid("There are two sections with the name %s.", s.Name)
		case s.PriceCents < minPriceCents || s.PriceCents > maxPriceCents:
			return New{}, invalid("A seat in %s has to cost between $0.50 and $100,000.", s.Name)
		case s.Rows < 1 || s.Rows > maxRows || s.SeatsPerRow < 1 || s.SeatsPerRow > maxSeatsPerRow:
			return New{}, invalid("%s needs 1 to %d rows with 1 to %d seats each.", s.Name, maxRows, maxSeatsPerRow)
		}
		names[s.Name] = true
		seats += s.Rows * s.SeatsPerRow
		sections[i] = s
	}
	if seats > maxSeats {
		return New{}, invalid("An event can have at most %d seats, and this one has %d.", maxSeats, seats)
	}
	n.Sections = sections
	return n, nil
}

func validName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= maxNameLength && !strings.ContainsFunc(name, unicode.IsControl)
}

// validTimeZone leaves out Local, which Go accepts and browsers don't know.
func validTimeZone(name string) bool {
	_, err := time.LoadLocation(name)
	return err == nil && name != "Local"
}

func checkRate(perMinute int32) error {
	if perMinute < 0 || perMinute > maxAdmitRate {
		return invalid("The admission rate has to be between 0 and %d per minute.", maxAdmitRate)
	}
	return nil
}

// Create adds an event with all its seats. If there is one with this id, it
// returns that one as it is and created is false.
func (s *Service) Create(ctx context.Context, n New) (e Event, created bool, err error) {
	n, err = n.checked(time.Now())
	if err != nil {
		return Event{}, false, err
	}
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := s.queries.WithTx(tx)
		titleID, err := q.TitleByName(ctx, store.TitleByNameParams{
			Name: n.Name, Category: n.Category, Description: n.Description,
			Languages: n.Languages, DurationMinutes: n.DurationMinutes, MinAge: &n.MinAge,
		})
		if err != nil {
			return err
		}
		venueID, err := q.VenueByName(ctx, store.VenueByNameParams{Name: n.Venue, City: n.City, Address: n.Address, TimeZone: n.TimeZone})
		if err != nil {
			return err
		}
		// If the same event is being created right now, this waits for it.
		inserted, err := q.InsertEvent(ctx, store.InsertEventParams{
			ID: n.ID, TitleID: titleID, VenueID: venueID, StartsAt: n.StartsAt,
			LobbyOpensAt: *n.LobbyOpensAt, SaleStartsAt: n.SaleStartsAt, AdmitPerMinute: *n.AdmitPerMinute,
		})
		if err != nil {
			return err
		}
		if inserted == 0 {
			return errExists
		}
		for i, section := range n.Sections {
			if err := q.InsertSection(ctx, store.InsertSectionParams{
				EventID: n.ID, Name: section.Name, PriceCents: section.PriceCents, Position: int32(i + 1),
				RowCount: section.Rows, SeatsPerRow: section.SeatsPerRow,
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, errExists) {
		return Event{}, false, fmt.Errorf("create event: %w", err)
	}
	created = err == nil
	e, err = s.Get(ctx, n.ID)
	return e, created, err
}

// SetRate changes how many people per minute the waiting room lets in. 0 lets
// nobody in. The worker reads the rate every time, so it needs no message.
func (s *Service) SetRate(ctx context.Context, id uuid.UUID, perMinute int32) (Event, error) {
	if err := checkRate(perMinute); err != nil {
		return Event{}, err
	}
	changed, err := s.queries.SetAdmissionRate(ctx, store.SetAdmissionRateParams{EventID: id, AdmitPerMinute: perMinute})
	if err != nil {
		return Event{}, fmt.Errorf("set admission rate: %w", err)
	}
	if changed == 0 {
		return Event{}, ErrNotFound
	}
	return s.Get(ctx, id)
}

// Sales is what an event has sold by now.
type Sales struct {
	AdmitPerMinute int32
	Seats          SeatCounts
	RevenueCents   int64 // of confirmed bookings only
}

type SeatCounts struct {
	Available int `json:"available"`
	Held      int `json:"held"`
	Sold      int `json:"sold"`
}

func (s *Service) Sales(ctx context.Context, id uuid.UUID) (Sales, error) {
	row, err := s.queries.EventSales(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Sales{}, ErrNotFound
	}
	if err != nil {
		return Sales{}, fmt.Errorf("read sales: %w", err)
	}
	return Sales{
		AdmitPerMinute: row.AdmitPerMinute,
		Seats:          SeatCounts{Available: int(row.Seats - row.Sold - row.Held), Held: int(row.Held), Sold: int(row.Sold)},
		RevenueCents:   row.RevenueCents,
	}, nil
}
