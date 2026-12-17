package imdb

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/rrvieira/pickarr/internal/media"
)

const chartJSON = `{
  "data": {
    "chartTitles": {
      "edges": [
        {
          "currentRank": 1,
          "node": {
            "id": "tt0000001",
            "originalTitleText": {"text": "First"},
            "releaseYear": {"year": 2024},
            "ratingsSummary": {"aggregateRating": 7.8, "voteCount": 12345}
          }
        },
        {
          "currentRank": 2,
          "node": {
            "id": "tt0000002",
            "originalTitleText": {"text": "Unreleased"},
            "releaseYear": null,
            "ratingsSummary": {"aggregateRating": null, "voteCount": null}
          }
        }
      ]
    }
  }
}`

func TestPopular(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got := r.Header.Get(clientNameHeader); got != clientName {
			t.Errorf("%s = %q, want %q", clientNameHeader, got, clientName)
		}
		var body struct{ Query string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decoding request: %v", err)
		}
		if !strings.Contains(body.Query, "chartType: MOST_POPULAR_TV_SHOWS") {
			t.Errorf("query does not ask for the TV chart:\n%s", body.Query)
		}
		w.Write([]byte(chartJSON))
	}))
	defer srv.Close()

	c := New(srv.Client())
	c.endpoint = srv.URL

	got, err := c.Popular(t.Context(), media.TVShow)
	if err != nil {
		t.Fatalf("Popular: %v", err)
	}
	want := []media.Popular{
		{IMDbID: "tt0000001", Title: "First", Year: 2024, Link: "https://www.imdb.com/title/tt0000001", Rating: 7.8, Votes: 12345, Rank: 1},
		{IMDbID: "tt0000002", Title: "Unreleased", Link: "https://www.imdb.com/title/tt0000002", Rank: 2},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Popular =\n%+v\nwant\n%+v", got, want)
	}
}

func TestPopularGraphQLError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data": null, "errors": [{"message": "boom"}]}`))
	}))
	defer srv.Close()

	c := New(srv.Client())
	c.endpoint = srv.URL

	_, err := c.Popular(t.Context(), media.Movie)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("Popular error = %v, want it to mention the GraphQL error", err)
	}
}

func TestTitles(t *testing.T) {
	var asked [][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get(clientNameHeader); got != clientName {
			t.Errorf("%s = %q, want %q", clientNameHeader, got, clientName)
		}
		var body struct {
			Query     string
			Variables struct{ IDs []string }
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decoding request: %v", err)
		}
		if !strings.Contains(body.Query, "titles(ids: $ids)") {
			t.Errorf("query does not ask for titles by ID:\n%s", body.Query)
		}
		asked = append(asked, body.Variables.IDs)

		// IMDb answers an unknown ID with an empty title, null fields
		// included.
		titles := make([]any, len(body.Variables.IDs))
		for i, id := range body.Variables.IDs {
			titles[i] = map[string]any{
				"id":                id,
				"originalTitleText": map[string]any{"text": "Title " + id},
				"releaseYear":       map[string]any{"year": 2025},
				"ratingsSummary":    map[string]any{"aggregateRating": 7.5, "voteCount": 4200},
			}
			if id == "tt-unknown" {
				titles[i] = map[string]any{
					"id":                id,
					"originalTitleText": nil,
					"releaseYear":       nil,
					"ratingsSummary":    map[string]any{"aggregateRating": nil, "voteCount": 0},
				}
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"titles": titles}})
	}))
	defer srv.Close()

	c := New(srv.Client())
	c.endpoint = srv.URL

	got, err := c.Titles(t.Context(), []string{"tt1", "tt-unknown"})
	if err != nil {
		t.Fatalf("Titles: %v", err)
	}
	want := []media.Popular{
		{IMDbID: "tt1", Title: "Title tt1", Year: 2025, Link: "https://www.imdb.com/title/tt1", Rating: 7.5, Votes: 4200},
		{IMDbID: "tt-unknown", Link: "https://www.imdb.com/title/tt-unknown"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Titles =\n%+v\nwant\n%+v", got, want)
	}

	// IMDb takes at most maxTitleIDs IDs a query.
	asked = nil
	ids := make([]string, maxTitleIDs+1)
	for i := range ids {
		ids[i] = fmt.Sprintf("tt%d", i)
	}
	got, err = c.Titles(t.Context(), ids)
	if err != nil {
		t.Fatalf("Titles: %v", err)
	}
	if len(got) != len(ids) || len(asked) != 2 || len(asked[0]) != maxTitleIDs || len(asked[1]) != 1 {
		t.Errorf("Titles of %d IDs got %d titles in queries of %d IDs, want them all in queries of %d and 1", len(ids), len(got), lens(asked), maxTitleIDs)
	}
}

func TestTitlesGraphQLError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"data": null, "errors": [{"message": "Too many ids. Maximum: 250, was: 260."}]}`))
	}))
	defer srv.Close()

	c := New(srv.Client())
	c.endpoint = srv.URL

	_, err := c.Titles(t.Context(), []string{"tt1"})
	if err == nil || !strings.Contains(err.Error(), "Too many ids") {
		t.Fatalf("Titles error = %v, want it to mention the GraphQL error", err)
	}
}

func lens(s [][]string) []int {
	n := make([]int, len(s))
	for i := range s {
		n[i] = len(s[i])
	}
	return n
}
