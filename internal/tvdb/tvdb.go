// Package tvdb maps IMDb IDs to TheTVDB series IDs, which is how Sonarr
// identifies TV shows.
package tvdb

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/rrvieira/pickarr/internal/httpjson"
)

// remoteIDURL is the legacy XML API, which unlike the current one needs no
// API key.
const remoteIDURL = "https://thetvdb.com/api/GetSeriesByRemoteID.php"

// ErrNotFound is returned when TheTVDB knows no series with the given IMDb
// ID.
var ErrNotFound = errors.New("tvdb: series not found")

// Client queries TheTVDB.
type Client struct {
	http     *http.Client
	endpoint string
}

// New returns a Client that sends its requests through hc.
func New(hc *http.Client) *Client {
	return &Client{http: hc, endpoint: remoteIDURL}
}

// SeriesID returns the TheTVDB ID of the series with the given IMDb ID.
func (c *Client) SeriesID(ctx context.Context, imdbID string) (int, error) {
	id, err := c.seriesID(ctx, imdbID)
	if err != nil {
		return 0, fmt.Errorf("tvdb: looking up %s: %w", imdbID, err)
	}
	return id, nil
}

func (c *Client) seriesID(ctx context.Context, imdbID string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+"?"+url.Values{"imdbid": {imdbID}}.Encode(), nil)
	if err != nil {
		return 0, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, &httpjson.StatusError{StatusCode: resp.StatusCode}
	}

	var data struct {
		Series []struct {
			SeriesID string `xml:"seriesid"`
		} `xml:"Series"`
	}
	if err := xml.NewDecoder(resp.Body).Decode(&data); err != nil {
		return 0, fmt.Errorf("decoding response: %w", err)
	}
	if len(data.Series) == 0 {
		return 0, ErrNotFound
	}
	id, err := strconv.Atoi(data.Series[0].SeriesID)
	if err != nil {
		return 0, fmt.Errorf("invalid series id %q", data.Series[0].SeriesID)
	}
	return id, nil
}
