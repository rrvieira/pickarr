// Package imdb fetches the IMDb popularity charts.
package imdb

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/rrvieira/pickarr/internal/httpjson"
	"github.com/rrvieira/pickarr/internal/media"
)

const (
	graphQLURL = "https://graphql.imdb.com/"
	titleURL   = "https://www.imdb.com/title/"

	// chartSize is how many entries are requested from a chart.
	chartSize = 100

	// graphql.imdb.com rejects requests without this header with a 403.
	clientNameHeader = "x-imdb-client-name"
	clientName       = "imdb-web-next-localized"
)

// Client queries the IMDb GraphQL API.
type Client struct {
	http     *http.Client
	endpoint string
}

// New returns a Client that sends its requests through hc.
func New(hc *http.Client) *Client {
	return &Client{http: hc, endpoint: graphQLURL}
}

// Popular returns the most popular movies or TV shows, most popular first.
func (c *Client) Popular(ctx context.Context, kind media.Kind) ([]media.Popular, error) {
	var chart string
	switch kind {
	case media.Movie:
		chart = "MOST_POPULAR_MOVIES"
	case media.TVShow:
		chart = "MOST_POPULAR_TV_SHOWS"
	default:
		return nil, fmt.Errorf("imdb: no chart for %v", kind)
	}

	items, err := c.chart(ctx, chart)
	if err != nil {
		return nil, fmt.Errorf("imdb: fetching %s: %w", chart, err)
	}
	return items, nil
}

func (c *Client) chart(ctx context.Context, chart string) ([]media.Popular, error) {
	query := fmt.Sprintf(`query {
  chartTitles(chart: {chartType: %s}, first: %d) {
    edges {
      currentRank
      node {
        id
        originalTitleText { text }
        releaseYear { year }
        ratingsSummary { aggregateRating voteCount }
      }
    }
  }
}`, chart, chartSize)

	req, err := httpjson.NewRequest(ctx, http.MethodPost, c.endpoint, nil, map[string]string{"query": query})
	if err != nil {
		return nil, err
	}
	req.Header.Set(clientNameHeader, clientName)

	var resp chartResponse
	if err := httpjson.Do(c.http, req, http.StatusOK, &resp); err != nil {
		return nil, err
	}
	if len(resp.Errors) > 0 {
		msgs := make([]string, len(resp.Errors))
		for i, e := range resp.Errors {
			msgs[i] = e.Message
		}
		return nil, fmt.Errorf("graphql: %s", strings.Join(msgs, "; "))
	}
	if resp.Data.ChartTitles == nil {
		return nil, errors.New("graphql: response has no chart")
	}

	edges := resp.Data.ChartTitles.Edges
	items := make([]media.Popular, 0, len(edges))
	for _, e := range edges {
		n := e.Node
		p := media.Popular{
			IMDbID: n.ID,
			Title:  n.OriginalTitleText.Text,
			Link:   titleURL + n.ID,
			Rank:   e.CurrentRank,
		}
		if n.ReleaseYear != nil {
			p.Year = n.ReleaseYear.Year
		}
		if r := n.RatingsSummary.AggregateRating; r != nil {
			p.Rating = *r
		}
		if v := n.RatingsSummary.VoteCount; v != nil {
			p.Votes = *v
		}
		items = append(items, p)
	}
	return items, nil
}

type chartResponse struct {
	Data struct {
		ChartTitles *struct {
			Edges []struct {
				CurrentRank int `json:"currentRank"`
				Node        struct {
					ID                string `json:"id"`
					OriginalTitleText struct {
						Text string `json:"text"`
					} `json:"originalTitleText"`
					ReleaseYear *struct {
						Year int `json:"year"`
					} `json:"releaseYear"`
					RatingsSummary struct {
						AggregateRating *float64 `json:"aggregateRating"`
						VoteCount       *int     `json:"voteCount"`
					} `json:"ratingsSummary"`
				} `json:"node"`
			} `json:"edges"`
		} `json:"chartTitles"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}
