// Package movies fills the movie category with films that are in cinemas now,
// copied from TMDB. The cinemas and showtimes are invented.
package movies

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"
	_ "time/tzdata" // the time zones, because the container has none
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

const (
	// maxFilms keeps the showtimes few. The home page loads all of them, and the
	// worker visits every open sale several times a second.
	maxFilms       = 12
	timeZone       = "Asia/Kolkata"
	admitPerMinute = 1500
)

// slots are the weekly showtimes of each film. Which day and which of the times
// it gets depends on the film. The cinemas are those of db/seed.sql.
var slots = []struct {
	cinema, city, address string
	priceCents            int64
	times                 []string
}{
	{"Regent Cinema", "Mumbai", "14 Station Road", 900, []string{"13:10", "17:30", "21:00"}},
	{"Seaside Screens", "Mumbai", "3 Promenade", 1100, []string{"16:45", "20:20"}},
	{"Regent Cinema", "Mumbai", "14 Station Road", 900, []string{"11:00", "19:15", "22:10"}},
	{"Metro Screens", "Bengaluru", "60 Metro Road", 800, []string{"18:15", "21:30"}},
	{"Lantern Cinema", "Delhi", "31 Old Market", 800, []string{"15:30", "19:00"}},
	{"Metro Screens", "Bengaluru", "60 Metro Road", 800, []string{"12:20", "15:45", "20:00"}},
}

// Result says what an import has done.
type Result struct {
	Films        int
	NewShowtimes int
}

// Import copies the films that are in cinemas and gives them showtimes on the
// next 7 days. Running it again updates the films and adds only the showtimes
// that are missing.
func Import(ctx context.Context, pool *pgxpool.Pool, tmdb *TMDB) (Result, error) {
	var result Result
	imageBase, err := tmdb.imageBase(ctx)
	if err != nil {
		return result, err
	}
	ids, err := tmdb.nowPlaying(ctx)
	if err != nil {
		return result, err
	}
	if len(ids) == 0 {
		return result, errors.New("TMDB lists no films at the moment")
	}
	var errs []error // one broken film must not stop the others
	for _, id := range ids[:min(len(ids), maxFilms)] {
		added, err := importFilm(ctx, pool, tmdb, imageBase, id)
		if err != nil {
			errs = append(errs, fmt.Errorf("film %d: %w", id, err))
			continue
		}
		result.Films++
		result.NewShowtimes += added
	}
	return result, errors.Join(errs...)
}

func importFilm(ctx context.Context, pool *pgxpool.Pool, tmdb *TMDB, imageBase string, id int32) (newShowtimes int, err error) {
	f, err := tmdb.film(ctx, id)
	if err != nil {
		return 0, err
	}
	if f.ID != id || f.Title == "" {
		return 0, errors.New("TMDB's answer has no title")
	}
	var p poster
	if f.PosterPath != "" {
		if p.image, p.mediaType, err = tmdb.poster(ctx, imageBase, f.PosterPath); err != nil {
			return 0, err
		}
	}
	return save(ctx, pool, f, p, time.Now())
}

// poster is empty for a film without one.
type poster struct {
	image     []byte
	mediaType string
}

func (p poster) key() string {
	if p.image == nil {
		return ""
	}
	sum := sha256.Sum256(p.image)
	return hex.EncodeToString(sum[:6])
}

func save(ctx context.Context, pool *pgxpool.Pool, f film, p poster, now time.Time) (newShowtimes int, err error) {
	times, err := showtimes(f.ID, now)
	if err != nil {
		return 0, err
	}
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := store.New(tx)
		titleID, err := q.SaveFilm(ctx, store.SaveFilmParams{
			TmdbID: f.ID, Name: f.Title, Description: f.Overview, Languages: f.languages(),
			DurationMinutes: f.minutes(), MinAge: f.minAge(), PosterKey: p.key(),
		})
		if err != nil {
			return err
		}
		if p.image == nil {
			err = q.DeletePoster(ctx, titleID)
		} else {
			err = q.SavePoster(ctx, store.SavePosterParams{TitleID: titleID, MediaType: p.mediaType, Image: p.image})
		}
		if err != nil {
			return err
		}
		for i, slot := range slots {
			venueID, err := q.VenueByName(ctx, store.VenueByNameParams{
				Name: slot.cinema, City: slot.city, Address: slot.address, TimeZone: timeZone,
			})
			if err != nil {
				return err
			}
			// Nobody can add the same one in between, because SaveFilm locks the film.
			exists, err := q.ShowtimeExists(ctx, store.ShowtimeExistsParams{TitleID: titleID, VenueID: venueID, StartsAt: times[i]})
			if err != nil {
				return err
			}
			if exists {
				continue
			}
			if err := addShowtime(ctx, q, titleID, venueID, times[i], now, slot.priceCents); err != nil {
				return err
			}
			newShowtimes++
		}
		return nil
	})
	return newShowtimes, err
}

// addShowtime adds a showtime with 96 seats that is on sale at once.
func addShowtime(ctx context.Context, q *store.Queries, titleID, venueID uuid.UUID, startsAt, now time.Time, priceCents int64) error {
	eventID := uuid.New()
	if _, err := q.InsertEvent(ctx, store.InsertEventParams{
		ID: eventID, TitleID: titleID, VenueID: venueID, StartsAt: startsAt,
		LobbyOpensAt: now, SaleStartsAt: now, AdmitPerMinute: admitPerMinute,
	}); err != nil {
		return err
	}
	for _, section := range []store.InsertSectionParams{
		{EventID: eventID, Name: "Stalls", PriceCents: priceCents, Position: 1, RowCount: 6, SeatsPerRow: 12},
		{EventID: eventID, Name: "Balcony", PriceCents: priceCents * 60 / 100, Position: 2, RowCount: 2, SeatsPerRow: 12},
	} {
		if err := q.InsertSection(ctx, section); err != nil {
			return err
		}
	}
	return nil
}

// showtimes returns when a film plays in each slot. Each slot has a fixed day of
// the week for a film, so on another day the same showtimes come out, and only
// those of the day that has come into reach are new.
func showtimes(filmID int32, now time.Time) ([]time.Time, error) {
	zone, err := time.LoadLocation(timeZone)
	if err != nil {
		return nil, err
	}
	today := now.In(zone)
	times := make([]time.Time, len(slots))
	for i, slot := range slots {
		clock, err := time.Parse("15:04", slot.times[(int(filmID)/7+i)%len(slot.times)])
		if err != nil {
			return nil, err
		}
		weekday := (int(filmID) + 2*i) % 7
		// 1 to 7 days from now, never today, because that time can be over.
		ahead := (weekday-int(today.Weekday())+6)%7 + 1
		times[i] = time.Date(today.Year(), today.Month(), today.Day()+ahead, clock.Hour(), clock.Minute(), 0, 0, zone)
	}
	return times, nil
}

// ForgetOld deletes what came from TMDB and wasn't updated for almost six
// months, which is how long TMDB allows to keep it. It returns the number of films.
func ForgetOld(ctx context.Context, pool *pgxpool.Pool) (int64, error) {
	n, err := store.New(pool).ForgetOldFilms(ctx)
	if err != nil {
		return 0, fmt.Errorf("forget old films: %w", err)
	}
	return n, nil
}
