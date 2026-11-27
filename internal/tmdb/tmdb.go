// Package tmdb looks up title details on The Movie Database.
package tmdb

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/rrvieira/pickarr/internal/httpjson"
	"github.com/rrvieira/pickarr/internal/media"
)

const (
	apiURL = "https://api.themoviedb.org/3"
	// logoURL prefixes the logo paths of streaming services, in the
	// smallest size TMDb offers.
	logoURL = "https://image.tmdb.org/t/p/w92"
)

// ErrNotFound is returned when TMDb knows no title with the given IMDb ID.
var ErrNotFound = errors.New("tmdb: title not found")

// Details are the facts TMDb contributes to a recommendation.
type Details struct {
	// Language is the ISO 639-1 code of the original language.
	Language string
	// Cast is ordered by popularity, most popular first.
	Cast []string
	// Streaming tells where the title can be streamed in the region of the
	// Client.
	Streaming *media.Streaming
}

// Client queries the TMDb v3 API.
type Client struct {
	apiKey  string
	region  string
	http    *http.Client
	baseURL string
	now     func() time.Time
}

// New returns a Client that authenticates with apiKey, tells where titles
// can be streamed in region, an ISO 3166-1 code, and sends its requests
// through hc.
func New(apiKey, region string, hc *http.Client) *Client {
	return &Client{apiKey: apiKey, region: region, http: hc, baseURL: apiURL, now: time.Now}
}

// Details returns the original language, cast and streaming services of the
// movie or TV show with the given IMDb ID.
func (c *Client) Details(ctx context.Context, imdbID string) (Details, error) {
	title, family, err := c.find(ctx, imdbID)
	if err != nil {
		return Details{}, err
	}

	var credits creditsResponse
	if err := c.get(ctx, "/"+family+"/"+strconv.Itoa(title.ID)+"/credits", nil, &credits); err != nil {
		return Details{}, fmt.Errorf("tmdb: fetching credits of %s: %w", imdbID, err)
	}

	slices.SortStableFunc(credits.Cast, func(a, b castMember) int {
		return cmp.Compare(b.Popularity, a.Popularity)
	})
	cast := make([]string, 0, len(credits.Cast))
	for _, m := range credits.Cast {
		// TMDb lists an actor once per role.
		if m.Name != "" && !slices.Contains(cast, m.Name) {
			cast = append(cast, m.Name)
		}
	}

	streaming, err := c.streaming(ctx, family, title.ID)
	if err != nil {
		return Details{}, fmt.Errorf("tmdb: fetching streaming services of %s: %w", imdbID, err)
	}

	return Details{Language: title.OriginalLanguage, Cast: cast, Streaming: streaming}, nil
}

// Streaming returns where the movie or TV show with the given IMDb ID can be
// streamed in the region of c.
func (c *Client) Streaming(ctx context.Context, imdbID string) (*media.Streaming, error) {
	title, family, err := c.find(ctx, imdbID)
	if err != nil {
		return nil, err
	}
	streaming, err := c.streaming(ctx, family, title.ID)
	if err != nil {
		return nil, fmt.Errorf("tmdb: fetching streaming services of %s: %w", imdbID, err)
	}
	return streaming, nil
}

// find returns the title with the given IMDb ID, and the family of TMDb
// endpoints it belongs to: movie or tv.
func (c *Client) find(ctx context.Context, imdbID string) (findResult, string, error) {
	var found findResponse
	if err := c.get(ctx, "/find/"+url.PathEscape(imdbID), url.Values{"external_source": {"imdb_id"}}, &found); err != nil {
		return findResult{}, "", fmt.Errorf("tmdb: finding %s: %w", imdbID, err)
	}
	switch {
	case len(found.MovieResults) > 0:
		return found.MovieResults[0], "movie", nil
	case len(found.TVResults) > 0:
		return found.TVResults[0], "tv", nil
	default:
		return findResult{}, "", fmt.Errorf("%w: %s", ErrNotFound, imdbID)
	}
}

// streaming returns where the title with the given TMDb ID can be streamed
// in the region of c. The data comes from JustWatch, which TMDb requires to
// be credited wherever it is shown.
func (c *Client) streaming(ctx context.Context, family string, id int) (*media.Streaming, error) {
	var resp struct {
		Results map[string]struct {
			Link string `json:"link"`
			// Renting and buying are left out: only services where the
			// title comes at no extra cost count.
			Flatrate []provider `json:"flatrate"`
			Free     []provider `json:"free"`
			Ads      []provider `json:"ads"`
		} `json:"results"`
	}
	if err := c.get(ctx, "/"+family+"/"+strconv.Itoa(id)+"/watch/providers", nil, &resp); err != nil {
		return nil, err
	}

	s := &media.Streaming{Region: c.region, Services: []media.StreamingService{}, CheckedAt: c.now().UTC()}
	r, ok := resp.Results[c.region]
	if !ok {
		return s, nil
	}
	s.Link = r.Link
	seen := map[string]bool{}
	for _, providers := range [][]provider{r.Flatrate, r.Free, r.Ads} {
		slices.SortStableFunc(providers, func(a, b provider) int { return cmp.Compare(a.DisplayPriority, b.DisplayPriority) })
		for _, p := range providers {
			if p.Name == "" || seen[p.Name] {
				continue
			}
			seen[p.Name] = true
			svc := media.StreamingService{Name: p.Name}
			if p.LogoPath != "" {
				svc.LogoURL = logoURL + p.LogoPath
			}
			s.Services = append(s.Services, svc)
		}
	}
	return s, nil
}

func (c *Client) get(ctx context.Context, path string, query url.Values, out any) error {
	q := url.Values{"api_key": {c.apiKey}}
	for k, v := range query {
		q[k] = v
	}
	req, err := httpjson.NewRequest(ctx, http.MethodGet, c.baseURL+path, q, nil)
	if err != nil {
		return err
	}
	return httpjson.Do(c.http, req, http.StatusOK, out)
}

type findResponse struct {
	MovieResults []findResult `json:"movie_results"`
	TVResults    []findResult `json:"tv_results"`
}

type findResult struct {
	ID               int    `json:"id"`
	OriginalLanguage string `json:"original_language"`
}

type creditsResponse struct {
	Cast []castMember `json:"cast"`
}

type provider struct {
	Name            string `json:"provider_name"`
	LogoPath        string `json:"logo_path"`
	DisplayPriority int    `json:"display_priority"`
}

type castMember struct {
	Name       string  `json:"name"`
	Popularity float64 `json:"popularity"`
}
