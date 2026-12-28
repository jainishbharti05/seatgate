package movies

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Importing every day must keep a film at its weekly showtimes and not pile up
// new ones.
func TestShowtimesStayTheSameFromDayToDay(t *testing.T) {
	zone, err := time.LoadLocation(timeZone)
	require.NoError(t, err)
	for film := int32(1); film <= 30; film++ {
		all := map[int64]bool{}
		for day := range 14 {
			now := time.Date(2026, 12, 28+day, 23, 59, 0, 0, zone)
			times, err := showtimes(film, now)
			require.NoError(t, err)
			for _, at := range times {
				require.True(t, at.After(now))
				require.LessOrEqual(t, at.Sub(now), 7*24*time.Hour)
				all[at.Unix()] = true
			}
		}
		// The 14 days reach 20 days ahead. A slot plays 2 or 3 times in them.
		require.LessOrEqual(t, len(all), 3*len(slots))
	}
}

func TestIndianCertificatesBecomeAges(t *testing.T) {
	age := func(certificate string) *int32 {
		var f film
		f.ReleaseDates.Results = append(f.ReleaseDates.Results, struct {
			Country  string `json:"iso_3166_1"`
			Releases []struct {
				Certification string `json:"certification"`
			} `json:"release_dates"`
		}{Country: "IN", Releases: []struct {
			Certification string `json:"certification"`
		}{{certificate}}})
		return f.minAge()
	}
	for certificate, want := range map[string]int32{"U": 0, "UA": 12, "UA 7+": 7, "UA 13+": 13, "UA16+": 16, "A": 18} {
		got := age(certificate)
		require.NotNil(t, got, certificate)
		require.Equal(t, want, *got, certificate)
	}
	for _, certificate := range []string{"", "S", "UA+", "UA 99+", "PG-13"} {
		require.Nil(t, age(certificate), certificate)
	}
}
