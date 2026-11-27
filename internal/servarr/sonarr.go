package servarr

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/rrvieira/pickarr/internal/media"
)

// SeriesIDResolver maps IMDb IDs to the TheTVDB IDs Sonarr looks series up
// by.
type SeriesIDResolver interface {
	SeriesID(ctx context.Context, imdbID string) (int, error)
}

// Sonarr manages the TV show library.
type Sonarr struct {
	c              client
	tvdb           SeriesIDResolver
	qualityProfile string
	tag            string
}

// NewSonarr returns a Sonarr client that resolves IMDb IDs with tvdb and
// sends its requests through hc.
func NewSonarr(cfg Config, tvdb SeriesIDResolver, hc *http.Client) *Sonarr {
	return &Sonarr{
		c:              newClient("sonarr", cfg, hc),
		tvdb:           tvdb,
		qualityProfile: cfg.QualityProfile,
		tag:            cfg.Tag,
	}
}

// Titles returns the TV shows in the library.
func (s *Sonarr) Titles(ctx context.Context) ([]media.Title, error) {
	shows, err := s.series(ctx)
	if err != nil {
		return nil, err
	}
	return toTitles(shows), nil
}

// Lookup returns the TV show with the given IMDb ID, whether it is in the
// library or not.
func (s *Sonarr) Lookup(ctx context.Context, imdbID string) (media.Title, error) {
	raw, err := s.lookup(ctx, imdbID)
	if err != nil {
		return media.Title{}, err
	}
	var sr series
	if err := json.Unmarshal(raw, &sr); err != nil {
		return media.Title{}, fmt.Errorf("sonarr: decoding lookup result: %w", err)
	}
	return sr.title(), nil
}

// Add adds the TV show with the given IMDb ID to the library, unless it is
// already there, and returns the URL of its page in Sonarr.
func (s *Sonarr) Add(ctx context.Context, imdbID string) (string, error) {
	shows, err := s.series(ctx)
	if err != nil {
		return "", err
	}
	for _, sr := range shows {
		if sr.IMDbID == imdbID {
			return s.pageURL(sr), nil
		}
	}

	rootFolder, err := s.c.rootFolder(ctx)
	if err != nil {
		return "", err
	}
	profileID, err := s.c.qualityProfileID(ctx, s.qualityProfile)
	if err != nil {
		return "", err
	}
	languageProfileID, hasLanguageProfile := s.languageProfileID(ctx)
	raw, err := s.lookup(ctx, imdbID)
	if err != nil {
		return "", err
	}
	var found series
	if err := json.Unmarshal(raw, &found); err != nil {
		return "", fmt.Errorf("sonarr: decoding lookup result: %w", err)
	}
	tagID, err := s.c.tagID(ctx, s.tag)
	if err != nil {
		return "", err
	}

	// The lookup result is sent back whole, as the Sonarr UI does, with the
	// settings for the new show on top.
	sr, err := object(raw)
	if err != nil {
		return "", fmt.Errorf("sonarr: %w", err)
	}
	sr["seriesType"] = found.seriesType()
	sr["rootFolderPath"] = rootFolder
	sr["qualityProfileId"] = profileID
	if hasLanguageProfile {
		sr["languageProfileId"] = languageProfileID
	}
	sr["seasonFolder"] = true
	sr["tags"] = []int{tagID}
	sr["monitored"] = true
	sr["addOptions"] = map[string]any{
		"searchForMissingEpisodes":     true,
		"searchForCutoffUnmetEpisodes": false,
		"monitor":                      "all",
	}

	var added series
	if err := s.c.post(ctx, "series", sr, &added); err != nil {
		return "", err
	}
	return s.pageURL(added), nil
}

func (s *Sonarr) lookup(ctx context.Context, imdbID string) (json.RawMessage, error) {
	tvdbID, err := s.tvdb.SeriesID(ctx, imdbID)
	if err != nil {
		return nil, err
	}
	return s.c.lookup(ctx, "series/lookup", "tvdb:"+strconv.Itoa(tvdbID))
}

// languageProfileID returns the first language profile, which Sonarr v3
// requires on new series. Sonarr v4 and later ignore it and list a single
// placeholder profile; should the endpoint go away, it reports false instead
// of failing.
func (s *Sonarr) languageProfileID(ctx context.Context) (int, bool) {
	var profiles []struct {
		ID int `json:"id"`
	}
	if err := s.c.get(ctx, "languageprofile", nil, &profiles); err != nil || len(profiles) == 0 {
		return 0, false
	}
	return profiles[0].ID, true
}

func (s *Sonarr) series(ctx context.Context) ([]series, error) {
	var shows []series
	if err := s.c.get(ctx, "series", nil, &shows); err != nil {
		return nil, err
	}
	return shows, nil
}

func (s *Sonarr) pageURL(sr series) string {
	return s.c.baseURL + "/series/" + sr.TitleSlug
}

type series struct {
	IMDbID    string   `json:"imdbId"`
	TitleSlug string   `json:"titleSlug"`
	Title     string   `json:"title"`
	Overview  string   `json:"overview"`
	Year      int      `json:"year"`
	Images    []image  `json:"images"`
	Genres    []string `json:"genres"`
	Network   string   `json:"network"`
}

func (sr series) title() media.Title {
	return media.Title{
		IMDbID:    sr.IMDbID,
		Name:      sr.Title,
		Overview:  sr.Overview,
		Year:      sr.Year,
		PosterURL: posterURL(sr.Images),
		Genres:    sr.Genres,
		From:      sr.Network,
	}
}

func (sr series) seriesType() string {
	for _, g := range sr.Genres {
		if strings.EqualFold(g, "anime") {
			return "anime"
		}
	}
	return "standard"
}
