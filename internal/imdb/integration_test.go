//go:build integration

package imdb

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
)

// TestPopularLive queries the real IMDb API. Run it with:
//
//	go test -tags integration ./internal/imdb
func TestPopularLive(t *testing.T) {
	c := New(&http.Client{Timeout: 30 * time.Second})

	for _, kind := range []media.Kind{media.Movie, media.TVShow} {
		t.Run(kind.String(), func(t *testing.T) {
			items, err := c.Popular(t.Context(), kind)
			if err != nil {
				t.Fatalf("Popular: %v", err)
			}
			if len(items) == 0 {
				t.Fatal("chart is empty")
			}
			for _, p := range items {
				if !strings.HasPrefix(p.IMDbID, "tt") {
					t.Errorf("IMDb ID %q does not start with tt", p.IMDbID)
				}
				if strings.TrimSpace(p.Title) == "" {
					t.Errorf("%s has no title", p.IMDbID)
				}
				if p.Rank <= 0 {
					t.Errorf("%s has rank %d", p.IMDbID, p.Rank)
				}
				if !strings.Contains(p.Link, p.IMDbID) {
					t.Errorf("link %q does not contain %s", p.Link, p.IMDbID)
				}
			}
		})
	}
}

// TestTitlesLive looks up titles on the real IMDb API.
func TestTitlesLive(t *testing.T) {
	c := New(&http.Client{Timeout: 30 * time.Second})

	// The Shawshank Redemption, and an ID IMDb does not know.
	items, err := c.Titles(t.Context(), []string{"tt0111161", "tt0000000"})
	if err != nil {
		t.Fatalf("Titles: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("Titles returned %d titles, want 2", len(items))
	}
	if p := items[0]; p.IMDbID != "tt0111161" || p.Title == "" || p.Year != 1994 || p.Votes < 1_000_000 || p.Rating == 0 || p.Rank != 0 {
		t.Errorf("Titles[0] = %+v, want The Shawshank Redemption, out of the chart", p)
	}
	if p := items[1]; p.Title != "" || p.Year != 0 || p.Votes != 0 {
		t.Errorf("Titles[1] = %+v, want an unknown title", p)
	}
}
