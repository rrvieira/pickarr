package tvdb

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestClient(t *testing.T, body string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("imdbid"); got != "tt0903747" {
			t.Errorf("imdbid = %q, want %q", got, "tt0903747")
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	c := New(srv.Client())
	c.endpoint = srv.URL
	return c
}

func TestSeriesID(t *testing.T) {
	c := newTestClient(t, `<?xml version="1.0" encoding="UTF-8"?>
<Data><Series><seriesid>81189</seriesid><language>en</language><SeriesName>Breaking Bad</SeriesName></Series></Data>`)

	id, err := c.SeriesID(t.Context(), "tt0903747")
	if err != nil {
		t.Fatalf("SeriesID: %v", err)
	}
	if id != 81189 {
		t.Errorf("SeriesID = %d, want 81189", id)
	}
}

func TestSeriesIDNotFound(t *testing.T) {
	c := newTestClient(t, `<?xml version="1.0" encoding="UTF-8"?>
<Data></Data>`)

	if _, err := c.SeriesID(t.Context(), "tt0903747"); !errors.Is(err, ErrNotFound) {
		t.Errorf("SeriesID error = %v, want ErrNotFound", err)
	}
}
