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
