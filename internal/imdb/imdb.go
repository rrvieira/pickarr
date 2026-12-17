// Package imdb fetches the IMDb popularity charts, and titles on their own.
package imdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/rrvieira/pickarr/internal/httpjson"
	"github.com/rrvieira/pickarr/internal/media"
)

const (
	graphQLURL = "https://graphql.imdb.com/"
	titleURL   = "https://www.imdb.com/title/"

	// chartSize is how many entries are requested from a chart.
	chartSize = 100
	// maxTitleIDs is how many titles IMDb looks up at most in one query.
	maxTitleIDs = 250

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

// Titles returns the titles with the given IMDb IDs, as they stand now,
// out of any chart: their Rank is 0. An ID unknown to IMDb gives a title
// with no name, year or votes.
func (c *Client) Titles(ctx context.Context, imdbIDs []string) ([]media.Popular, error) {
	items := make([]media.Popular, 0, len(imdbIDs))
	for ids := range slices.Chunk(imdbIDs, maxTitleIDs) {
		var data struct {
			Titles []*node `json:"titles"`
		}
		err := c.query(ctx, `query($ids: [ID!]!) {
  titles(ids: $ids) {`+nodeFields+`
  }
}`, map[string]any{"ids": ids}, &data)
		if err != nil {
			return nil, fmt.Errorf("imdb: fetching titles: %w", err)
		}
		for _, n := range data.Titles {
			if n != nil {
				items = append(items, n.popular(0))
			}
		}
	}
	return items, nil
}

func (c *Client) chart(ctx context.Context, chart string) ([]media.Popular, error) {
	var data struct {
		ChartTitles *struct {
			Edges []struct {
				CurrentRank int  `json:"currentRank"`
				Node        node `json:"node"`
			} `json:"edges"`
		} `json:"chartTitles"`
	}
	query := fmt.Sprintf(`query {
  chartTitles(chart: {chartType: %s}, first: %d) {
    edges {
      currentRank
      node {%s
      }
    }
  }
}`, chart, chartSize, nodeFields)
	if err := c.query(ctx, query, nil, &data); err != nil {
		return nil, err
	}
	if data.ChartTitles == nil {
		return nil, errors.New("graphql: response has no chart")
	}

	edges := data.ChartTitles.Edges
	items := make([]media.Popular, 0, len(edges))
	for _, e := range edges {
		items = append(items, e.Node.popular(e.CurrentRank))
	}
	return items, nil
}

// query sends a GraphQL query with its variables, if any, and decodes its
// data into out.
func (c *Client) query(ctx context.Context, query string, variables map[string]any, out any) error {
	body := map[string]any{"query": query}
	if variables != nil {
		body["variables"] = variables
	}
	req, err := httpjson.NewRequest(ctx, http.MethodPost, c.endpoint, nil, body)
	if err != nil {
		return err
	}
	req.Header.Set(clientNameHeader, clientName)

	var resp struct {
		Data   json.RawMessage `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := httpjson.Do(c.http, req, http.StatusOK, &resp); err != nil {
		return err
	}
	if len(resp.Errors) > 0 {
		msgs := make([]string, len(resp.Errors))
		for i, e := range resp.Errors {
			msgs[i] = e.Message
		}
		return fmt.Errorf("graphql: %s", strings.Join(msgs, "; "))
	}
	if len(resp.Data) == 0 {
		return errors.New("graphql: response has no data")
	}
	if err := json.Unmarshal(resp.Data, out); err != nil {
		return fmt.Errorf("graphql: decoding data: %w", err)
	}
	return nil
}

// nodeFields are the fields of a title that node decodes.
const nodeFields = `
        id
        originalTitleText { text }
        releaseYear { year }
        ratingsSummary { aggregateRating voteCount }`

// node is a title, as nodeFields asks for it.
type node struct {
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
}

func (n node) popular(rank int) media.Popular {
	p := media.Popular{IMDbID: n.ID, Title: n.OriginalTitleText.Text, Link: titleURL + n.ID, Rank: rank}
	if n.ReleaseYear != nil {
		p.Year = n.ReleaseYear.Year
	}
	if r := n.RatingsSummary.AggregateRating; r != nil {
		p.Rating = *r
	}
	if v := n.RatingsSummary.VoteCount; v != nil {
		p.Votes = *v
	}
	return p
}
