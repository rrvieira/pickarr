package imdb

import (
	"encoding/json"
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
