// Package servarr talks to Radarr and Sonarr, the *arr services that manage
// the movie and TV show libraries.
package servarr

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/rrvieira/pickarr/internal/httpjson"
	"github.com/rrvieira/pickarr/internal/media"
)

// ErrNotFound is returned when a lookup matches no title.
var ErrNotFound = errors.New("title not found")

// Config holds what is needed to reach and add titles to a Radarr or Sonarr
// instance.
type Config struct {
	URL    string
	APIKey string
	// QualityProfile is the case sensitive name of the quality profile given
	// to added titles.
	QualityProfile string
	// Tag is the label of the tag given to added titles. It is created when
	// missing.
	Tag string
}

// client holds the API plumbing shared by Radarr and Sonarr, whose v3 APIs
// are largely the same.
type client struct {
	name    string
	baseURL string
	apiKey  string
	http    *http.Client
}

func newClient(name string, cfg Config, hc *http.Client) client {
	return client{
		name:    name,
		baseURL: strings.TrimRight(cfg.URL, "/"),
		apiKey:  cfg.APIKey,
		http:    hc,
	}
}

func (c *client) get(ctx context.Context, path string, query url.Values, out any) error {
	return c.do(ctx, http.MethodGet, path, query, nil, http.StatusOK, out)
}

func (c *client) post(ctx context.Context, path string, body, out any) error {
	return c.do(ctx, http.MethodPost, path, nil, body, http.StatusCreated, out)
}

func (c *client) do(ctx context.Context, method, path string, query url.Values, body any, want int, out any) error {
	req, err := httpjson.NewRequest(ctx, method, c.baseURL+"/api/v3/"+path, query, body)
	if err != nil {
		return fmt.Errorf("%s: %s %s: %w", c.name, method, path, err)
	}
	req.Header.Set("X-Api-Key", c.apiKey)
	if err := httpjson.Do(c.http, req, want, out); err != nil {
		return fmt.Errorf("%s: %s %s: %w", c.name, method, path, err)
	}
	return nil
}

// lookup returns the raw JSON objects matching term, so that the first one
// can be sent back as is when adding it.
func (c *client) lookup(ctx context.Context, path, term string) (json.RawMessage, error) {
	var found []json.RawMessage
	if err := c.get(ctx, path, url.Values{"term": {term}}, &found); err != nil {
		return nil, err
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("%s: %w: %s", c.name, ErrNotFound, term)
	}
	return found[0], nil
}

func (c *client) rootFolder(ctx context.Context) (string, error) {
	var folders []struct {
		Path string `json:"path"`
	}
	if err := c.get(ctx, "rootfolder", nil, &folders); err != nil {
		return "", err
	}
	if len(folders) == 0 {
		return "", fmt.Errorf("%s: no root folder configured", c.name)
	}
	return folders[0].Path, nil
}

type qualityProfile struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

func (c *client) qualityProfiles(ctx context.Context) ([]qualityProfile, error) {
	var profiles []qualityProfile
	if err := c.get(ctx, "qualityprofile", nil, &profiles); err != nil {
		return nil, err
	}
	return profiles, nil
}

func (c *client) qualityProfileID(ctx context.Context, name string) (int, error) {
	profiles, err := c.qualityProfiles(ctx)
	if err != nil {
		return 0, err
	}
	for _, p := range profiles {
		if p.Name == name {
			return p.ID, nil
		}
	}
	return 0, fmt.Errorf("%s: no quality profile named %q", c.name, name)
}

// QualityProfiles returns the names of the quality profiles of the Radarr or
// Sonarr instance cfg points to, which only needs its URL and API key. It
// tells whether pickarr can reach that instance.
func QualityProfiles(ctx context.Context, name string, cfg Config, hc *http.Client) ([]string, error) {
	c := newClient(name, cfg, hc)
	profiles, err := c.qualityProfiles(ctx)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(profiles))
	for i, p := range profiles {
		names[i] = p.Name
	}
	return names, nil
}

// tagID returns the ID of the tag with the given label, creating the tag if
// needed.
func (c *client) tagID(ctx context.Context, label string) (int, error) {
	var tags []tag
	if err := c.get(ctx, "tag", nil, &tags); err != nil {
		return 0, err
	}
	for _, t := range tags {
		if t.Label == label {
			return t.ID, nil
		}
	}

	var created tag
	if err := c.post(ctx, "tag", tag{Label: label}, &created); err != nil {
		return 0, err
	}
	return created.ID, nil
}

type tag struct {
	ID    int    `json:"id,omitzero"`
	Label string `json:"label"`
}

type image struct {
	CoverType string `json:"coverType"`
	RemoteURL string `json:"remoteUrl"`
}

// posterURL returns the URL of the first poster among images, or "" if there
// is none.
func posterURL(images []image) string {
	for _, img := range images {
		if img.CoverType == "poster" {
			return img.RemoteURL
		}
	}
	return ""
}

// object decodes a raw JSON object so that fields can be set on it while
// keeping the rest, numbers included, as they were.
func object(raw json.RawMessage) (map[string]any, error) {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var obj map[string]any
	if err := d.Decode(&obj); err != nil {
		return nil, fmt.Errorf("decoding lookup result: %w", err)
	}
	return obj, nil
}

func toTitles[T interface{ title() media.Title }](items []T) []media.Title {
	titles := make([]media.Title, 0, len(items))
	for _, it := range items {
		if t := it.title(); t.IMDbID != "" {
			titles = append(titles, t)
		}
	}
	return titles
}
