package movies

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// region decides which films count as now playing, and whose age limits apply.
	region = "IN"
	// posterSize is 342 pixels wide. That is sharp at the size of the title page.
	posterSize = "w342"

	requestTimeout = 15 * time.Second
	maxAnswerBytes = 5 << 20
)

// TMDB reads from The Movie Database, https://developer.themoviedb.org.
type TMDB struct {
	base  string
	token string
	http  *http.Client
}

func NewTMDB(base, token string) *TMDB {
	return &TMDB{base: strings.TrimSuffix(base, "/"), token: token, http: &http.Client{Timeout: requestTimeout}}
}

// film has the fields we use of TMDB's movie details.
type film struct {
	ID               int32  `json:"id"`
	Title            string `json:"title"`
	Overview         string `json:"overview"`
	Runtime          int32  `json:"runtime"` // 0 means not known
	Adult            bool   `json:"adult"`
	PosterPath       string `json:"poster_path"` // null, which Go reads as empty, means none
	OriginalLanguage string `json:"original_language"`
	SpokenLanguages  []struct {
		Code string `json:"iso_639_1"`
		Name string `json:"english_name"`
	} `json:"spoken_languages"`
	ReleaseDates struct {
		Results []struct {
			Country  string `json:"iso_3166_1"`
			Releases []struct {
				Certification string `json:"certification"`
			} `json:"release_dates"`
		} `json:"results"`
	} `json:"release_dates"`
}

// languages returns the language the film was made in. The spoken ones include
// every language in which someone says a word.
func (f film) languages() []string {
	for _, l := range f.SpokenLanguages {
		if l.Code == f.OriginalLanguage && l.Name != "" {
			return []string{l.Name}
		}
	}
	return []string{}
}

func (f film) minutes() *int32 {
	if f.Runtime <= 0 {
		return nil
	}
	return &f.Runtime
}

// minAge reads India's certificates: U, UA, UA 7+, UA 13+, UA 16+ and A. It
// returns nil for a film without one.
func (f film) minAge() *int32 {
	for _, country := range f.ReleaseDates.Results {
		if country.Country != region {
			continue
		}
		for _, release := range country.Releases {
			switch text := strings.ToUpper(strings.TrimSpace(release.Certification)); {
			case text == "U":
				return new(int32(0))
			case text == "UA":
				return new(int32(12)) // the one age it had before the others came
			case text == "A":
				return new(int32(18))
			case strings.HasPrefix(text, "UA"):
				age, err := strconv.ParseInt(strings.Trim(text, "UA +"), 10, 32)
				if err == nil && age > 0 && age < 18 {
					return new(int32(age))
				}
			}
		}
	}
	return nil
}

// nowPlaying returns the ids of the films in cinemas, most popular first.
func (t *TMDB) nowPlaying(ctx context.Context) ([]int32, error) {
	var page struct {
		Results []struct {
			ID    int32 `json:"id"`
			Adult bool  `json:"adult"`
		} `json:"results"`
	}
	if err := t.getJSON(ctx, "/3/movie/now_playing", url.Values{"region": {region}, "language": {"en-US"}}, &page); err != nil {
		return nil, err
	}
	var ids []int32
	for _, f := range page.Results {
		if !f.Adult {
			ids = append(ids, f.ID)
		}
	}
	return ids, nil
}

func (t *TMDB) film(ctx context.Context, id int32) (film, error) {
	var f film
	err := t.getJSON(ctx, fmt.Sprintf("/3/movie/%d", id), url.Values{"language": {"en-US"}, "append_to_response": {"release_dates"}}, &f)
	return f, err
}

// imageBase returns where the pictures are. TMDB asks clients not to assume it.
func (t *TMDB) imageBase(ctx context.Context) (string, error) {
	var answer struct {
		Images struct {
			BaseURL string `json:"secure_base_url"`
		} `json:"images"`
	}
	if err := t.getJSON(ctx, "/3/configuration", nil, &answer); err != nil {
		return "", err
	}
	if answer.Images.BaseURL == "" {
		return "", errors.New("TMDB didn't say where its pictures are")
	}
	return answer.Images.BaseURL, nil
}

func (t *TMDB) getJSON(ctx context.Context, path string, query url.Values, into any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.base+path+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+t.token)
	body, err := t.do(req)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, into); err != nil {
		return fmt.Errorf("read TMDB's answer to %s: %w", path, err)
	}
	return nil
}

// poster downloads a picture. The server with the pictures doesn't need the
// token and doesn't get it.
func (t *TMDB) poster(ctx context.Context, imageBase, path string) (image []byte, mediaType string, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(imageBase, "/")+"/"+posterSize+path, nil)
	if err != nil {
		return nil, "", err
	}
	image, err = t.do(req)
	if err != nil {
		return nil, "", err
	}
	// From the bytes themselves. We serve this under our own address, so nothing
	// but a picture may get through.
	switch mediaType = http.DetectContentType(image); mediaType {
	case "image/jpeg", "image/png", "image/webp":
		return image, mediaType, nil
	default:
		return nil, "", fmt.Errorf("TMDB's poster %s is %s and not a picture", path, mediaType)
	}
}

func (t *TMDB) do(req *http.Request) ([]byte, error) {
	res, err := t.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ask TMDB: %w", err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, errors.New("TMDB refused the token. Check TMDB_READ_TOKEN in .env")
	case http.StatusTooManyRequests:
		return nil, errors.New("TMDB got too many requests from here. Try again in a minute")
	default:
		return nil, fmt.Errorf("TMDB answered %s to %s", res.Status, req.URL.Path)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, maxAnswerBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read TMDB's answer: %w", err)
	}
	if len(body) > maxAnswerBytes {
		return nil, fmt.Errorf("TMDB's answer to %s is too large", req.URL.Path)
	}
	return body, nil
}
