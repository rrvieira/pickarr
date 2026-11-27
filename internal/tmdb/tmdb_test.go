package tmdb

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
)

var checkedAt = time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

func newTestClient(t *testing.T, routes map[string]string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("api_key"); got != "key" {
			t.Errorf("%s: api_key = %q, want %q", r.URL.Path, got, "key")
		}
		body, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	c := New("key", "PT", srv.Client())
	c.baseURL = srv.URL
	c.now = func() time.Time { return checkedAt }
	return c
}

func TestDetailsMovie(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"/find/tt0000001": `{"movie_results": [{"id": 42, "title": "A Movie", "original_language": "en"}], "tv_results": []}`,
		"/movie/42/credits": `{"id": 42, "cast": [
			{"name": "Supporting", "popularity": 3.5},
			{"name": "Lead", "popularity": 20.1},
			{"name": "", "popularity": 50},
			{"name": "Lead", "popularity": 20.1},
			{"name": "Extra", "popularity": 0.2}
		]}`,
		"/movie/42/watch/providers": `{"id": 42, "results": {}}`,
	})

	got, err := c.Details(t.Context(), "tt0000001")
	if err != nil {
		t.Fatalf("Details: %v", err)
	}
	want := Details{
		Language:  "en",
		Cast:      []string{"Lead", "Supporting", "Extra"},
		Streaming: &media.Streaming{Region: "PT", Services: []media.StreamingService{}, CheckedAt: checkedAt},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Details = %+v, want %+v", got, want)
	}
}

func TestDetailsTVShow(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"/find/tt0000002": `{"movie_results": [], "tv_results": [{"id": 7, "name": "A Show", "original_language": "ko"}]}`,
		"/tv/7/credits":   `{"id": 7, "cast": [{"name": "Star", "popularity": 1}]}`,
		"/tv/7/watch/providers": `{"id": 7, "results": {
			"US": {"link": "https://tmdb/tv/7/watch?locale=US", "flatrate": [{"provider_name": "Hulu", "logo_path": "/hulu.jpg", "display_priority": 1}]},
			"PT": {
				"link": "https://tmdb/tv/7/watch?locale=PT",
				"flatrate": [
					{"provider_name": "Max", "logo_path": "/max.jpg", "display_priority": 9},
					{"provider_name": "Netflix", "logo_path": "/netflix.jpg", "display_priority": 2}
				],
				"ads": [{"provider_name": "Netflix", "logo_path": "/netflix.jpg", "display_priority": 2}],
				"free": [{"provider_name": "RTP Play", "display_priority": 30}],
				"rent": [{"provider_name": "Apple TV", "logo_path": "/apple.jpg", "display_priority": 3}]
			}
		}}`,
	})

	got, err := c.Details(t.Context(), "tt0000002")
	if err != nil {
		t.Fatalf("Details: %v", err)
	}
	want := Details{
		Language: "ko",
		Cast:     []string{"Star"},
		Streaming: &media.Streaming{
			Region: "PT",
			// By subscription first, then for free or with ads, each in TMDb's
			// order and only once; never to rent or buy.
			Services: []media.StreamingService{
				{Name: "Netflix", LogoURL: "https://image.tmdb.org/t/p/w92/netflix.jpg"},
				{Name: "Max", LogoURL: "https://image.tmdb.org/t/p/w92/max.jpg"},
				{Name: "RTP Play"},
			},
			Link:      "https://tmdb/tv/7/watch?locale=PT",
			CheckedAt: checkedAt,
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Details = %+v, want %+v", got, want)
	}
}

func TestDetailsNotFound(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"/find/tt0000003": `{"movie_results": [], "tv_results": []}`,
	})

	if _, err := c.Details(t.Context(), "tt0000003"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Details error = %v, want ErrNotFound", err)
	}
}

func TestDetailsStreamingFails(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"/find/tt0000004":          `{"movie_results": [{"id": 9, "original_language": "en"}], "tv_results": []}`,
		"/movie/9/credits":         `{"id": 9, "cast": []}`,
		"/movie/9/watch/providers": `not json`,
	})

	if _, err := c.Details(t.Context(), "tt0000004"); err == nil || !strings.Contains(err.Error(), "streaming services of tt0000004") {
		t.Errorf("Details error = %v, want the streaming services failure", err)
	}
}

func TestStreaming(t *testing.T) {
	c := newTestClient(t, map[string]string{
		"/find/tt0000005":           `{"movie_results": [{"id": 11, "original_language": "en"}], "tv_results": []}`,
		"/movie/11/watch/providers": `{"id": 11, "results": {"PT": {"link": "https://tmdb/movie/11/watch?locale=PT", "flatrate": [{"provider_name": "Filmin", "logo_path": "/filmin.jpg"}]}}}`,
	})

	got, err := c.Streaming(t.Context(), "tt0000005")
	if err != nil {
		t.Fatalf("Streaming: %v", err)
	}
	want := &media.Streaming{
		Region:    "PT",
		Services:  []media.StreamingService{{Name: "Filmin", LogoURL: "https://image.tmdb.org/t/p/w92/filmin.jpg"}},
		Link:      "https://tmdb/movie/11/watch?locale=PT",
		CheckedAt: checkedAt,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Streaming = %+v, want %+v", got, want)
	}

	if _, err := c.Streaming(t.Context(), "tt9999999"); err == nil {
		t.Error("Streaming of a title TMDb does not know succeeded")
	}
}
