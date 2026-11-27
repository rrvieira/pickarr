package servarr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/rrvieira/pickarr/internal/media"
)

// Radarr manages the movie library.
type Radarr struct {
	c              client
	qualityProfile string
	tag            string
}

// NewRadarr returns a Radarr client that sends its requests through hc.
func NewRadarr(cfg Config, hc *http.Client) *Radarr {
	return &Radarr{
		c:              newClient("radarr", cfg, hc),
		qualityProfile: cfg.QualityProfile,
		tag:            cfg.Tag,
	}
}

// Titles returns the movies in the library.
func (r *Radarr) Titles(ctx context.Context) ([]media.Title, error) {
	movies, err := r.movies(ctx)
	if err != nil {
		return nil, err
	}
	return toTitles(movies), nil
}

// Lookup returns the movie with the given IMDb ID, whether it is in the
// library or not.
func (r *Radarr) Lookup(ctx context.Context, imdbID string) (media.Title, error) {
	raw, err := r.c.lookup(ctx, "movie/lookup", "imdb:"+imdbID)
	if err != nil {
		return media.Title{}, err
	}
	var m movie
	if err := json.Unmarshal(raw, &m); err != nil {
		return media.Title{}, fmt.Errorf("radarr: decoding lookup result: %w", err)
	}
	return m.title(), nil
}

// Add adds the movie with the given IMDb ID to the library, unless it is
// already there, and returns the URL of its page in Radarr.
func (r *Radarr) Add(ctx context.Context, imdbID string) (string, error) {
	movies, err := r.movies(ctx)
	if err != nil {
		return "", err
	}
	for _, m := range movies {
		if m.IMDbID == imdbID {
			return r.pageURL(m), nil
		}
	}

	rootFolder, err := r.c.rootFolder(ctx)
	if err != nil {
		return "", err
	}
	profileID, err := r.c.qualityProfileID(ctx, r.qualityProfile)
	if err != nil {
		return "", err
	}
	raw, err := r.c.lookup(ctx, "movie/lookup", "imdb:"+imdbID)
	if err != nil {
		return "", err
	}
	tagID, err := r.c.tagID(ctx, r.tag)
	if err != nil {
		return "", err
	}

	// The lookup result is sent back whole, as the Radarr UI does, with the
	// settings for the new movie on top.
	m, err := object(raw)
	if err != nil {
		return "", fmt.Errorf("radarr: %w", err)
	}
	m["rootFolderPath"] = rootFolder
	m["qualityProfileId"] = profileID
	m["tags"] = []int{tagID}
	m["monitored"] = true
	m["addOptions"] = map[string]any{"searchForMovie": true}

	var added movie
	if err := r.c.post(ctx, "movie", m, &added); err != nil {
		return "", err
	}
	return r.pageURL(added), nil
}

func (r *Radarr) movies(ctx context.Context) ([]movie, error) {
	var movies []movie
	if err := r.c.get(ctx, "movie", nil, &movies); err != nil {
		return nil, err
	}
	return movies, nil
}

func (r *Radarr) pageURL(m movie) string {
	return r.c.baseURL + "/movie/" + strconv.Itoa(m.TMDbID)
}

type movie struct {
	IMDbID   string   `json:"imdbId"`
	TMDbID   int      `json:"tmdbId"`
	Title    string   `json:"title"`
	Overview string   `json:"overview"`
	Year     int      `json:"year"`
	Images   []image  `json:"images"`
	Genres   []string `json:"genres"`
	Studio   string   `json:"studio"`
}

func (m movie) title() media.Title {
	return media.Title{
		IMDbID:    m.IMDbID,
		Name:      m.Title,
		Overview:  m.Overview,
		Year:      m.Year,
		PosterURL: posterURL(m.Images),
		Genres:    m.Genres,
		From:      m.Studio,
	}
}
