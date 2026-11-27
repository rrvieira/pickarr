// Package telegram announces recommendations, and failures, in a Telegram
// chat.
package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/rrvieira/pickarr/internal/httpjson"
	"github.com/rrvieira/pickarr/internal/media"
)

const (
	apiURL = "https://api.telegram.org"

	// maxAttempts bounds how many times a message is sent when Telegram
	// asks to retry later.
	maxAttempts = 3

	// maxListed bounds how many titles of each kind a summary lists, and the
	// other limits how long their lines get, so that it stays below
	// Telegram's limit of 4096 characters even on a first run.
	maxListed   = 10
	maxName     = 60
	maxFrom     = 30
	maxServices = 2
)

type label struct {
	title string
	icon  string
}

var labels = map[media.Kind]label{
	media.Movie:  {title: "Movie", icon: "🎥"},
	media.TVShow: {title: "TV Show", icon: "📺"},
}

// kinds is the order in which a summary lists kinds.
var kinds = []media.Kind{media.Movie, media.TVShow}

var summaryTmpl = template.Must(template.New("summary").Parse(
	`<b>🍿 {{.Heading}}</b>
{{- range .Sections}}

<b>{{.Icon}} {{.Title}}</b>
{{- range .Items}}
• <a href="{{.Link}}">{{.Name}} ({{.Year}})</a> · {{printf "%.1f" .Rating}}
{{- with .Delayed}} (was {{printf "%.1f" .Rating}}) 🔁{{end}}
{{- with .From}} · by {{.}}{{end}}
{{- with .Streaming}} · on {{.}}{{end}}
{{- end}}
{{- with .More}}
<i>…and {{.}} more</i>
{{- end}}
{{- end}}

<a href="{{.ReviewURL}}">👉 Review {{.Pending}} pending</a>`))

var errorTmpl = template.Must(template.New("error").Parse(
	`<b>Something went wrong</b>
<b>Tracking:</b> <code>{{.Tracking}}</code>
<b>Details:</b> <code>{{.Details}}</code>`))

// Client sends messages to a Telegram chat through a bot.
type Client struct {
	token     string
	chatID    int64
	reviewURL string
	http      *http.Client
	baseURL   string
	sleep     func(context.Context, time.Duration) error
}

// New returns a Client that sends messages as the bot with the given token
// to the chat with the given ID. Summaries link to reviewURL, where
// recommendations are decided upon.
func New(token string, chatID int64, reviewURL string, hc *http.Client) *Client {
	return &Client{
		token:     token,
		chatID:    chatID,
		reviewURL: reviewURL,
		http:      hc,
		baseURL:   apiURL,
		sleep:     sleep,
	}
}

// NotifyRecommendations sends a summary of recs, which links to where the
// pending recommendations are reviewed. It sends nothing when recs is empty.
func (c *Client) NotifyRecommendations(ctx context.Context, recs map[media.Kind][]media.Recommendation, pending int) error {
	type item struct {
		Link, Name, From, Streaming string
		Year                        int
		Rating                      float64
		Delayed                     *media.Delayed
	}
	type section struct {
		Icon, Title string
		Items       []item
		More        int
	}
	var (
		sections []section
		total    int
	)
	for _, kind := range kinds {
		items := recs[kind]
		if len(items) == 0 {
			continue
		}
		total += len(items)
		s := section{Icon: labels[kind].icon, Title: labels[kind].title + "s"}
		if len(items) > maxListed {
			items, s.More = items[:maxListed], len(items)-maxListed
		}
		for _, r := range items {
			s.Items = append(s.Items, item{
				Link:      r.Link,
				Name:      shorten(r.Name, maxName),
				From:      shorten(r.From, maxFrom),
				Streaming: services(r.Streaming),
				Year:      r.Year,
				Rating:    r.Rating,
				Delayed:   r.Delayed,
			})
		}
		sections = append(sections, s)
	}
	if total == 0 {
		return nil
	}

	heading := "1 new recommendation"
	if total > 1 {
		heading = fmt.Sprintf("%d new recommendations", total)
	}
	var b strings.Builder
	if err := summaryTmpl.Execute(&b, map[string]any{
		"Heading":   heading,
		"Sections":  sections,
		"ReviewURL": c.reviewURL,
		"Pending":   pending,
	}); err != nil {
		return fmt.Errorf("telegram: formatting summary: %w", err)
	}
	if err := c.send(ctx, b.String()); err != nil {
		return fmt.Errorf("telegram: sending summary: %w", err)
	}
	return nil
}

// NotifyError reports that tracking kind failed with err.
func (c *Client) NotifyError(ctx context.Context, kind media.Kind, err error) error {
	var b strings.Builder
	if err := errorTmpl.Execute(&b, map[string]string{
		"Tracking": labels[kind].title + "s",
		"Details":  err.Error(),
	}); err != nil {
		return fmt.Errorf("telegram: formatting error: %w", err)
	}
	return c.send(ctx, b.String())
}

// send sends an HTML message, waiting and trying again when Telegram reports
// that too many messages were sent.
func (c *Client) send(ctx context.Context, text string) error {
	for attempt := 1; ; attempt++ {
		retryAfter, err := c.sendMessage(ctx, text)
		if err == nil || retryAfter == 0 || attempt == maxAttempts {
			return err
		}
		if err := c.sleep(ctx, retryAfter); err != nil {
			return err
		}
	}
}

func (c *Client) sendMessage(ctx context.Context, text string) (retryAfter time.Duration, err error) {
	// The URL holds the bot token: errors must not include it, which
	// httpjson guarantees.
	req, err := httpjson.NewRequest(ctx, http.MethodPost, c.baseURL+"/bot"+c.token+"/sendMessage", nil, map[string]any{
		"chat_id":    c.chatID,
		"text":       text,
		"parse_mode": "HTML",
		// Messages link to several titles: a preview of the first one would
		// only get in the way.
		"link_preview_options": map[string]bool{"is_disabled": true},
	})
	if err != nil {
		return 0, fmt.Errorf("telegram: %w", err)
	}

	err = httpjson.Do(c.http, req, http.StatusOK, nil)
	if se, ok := errors.AsType[*httpjson.StatusError](err); ok {
		var resp struct {
			Description string `json:"description"`
			Parameters  struct {
				RetryAfter int `json:"retry_after"`
			} `json:"parameters"`
		}
		if json.Unmarshal([]byte(se.Body), &resp) == nil && resp.Description != "" {
			return time.Duration(resp.Parameters.RetryAfter) * time.Second, fmt.Errorf("telegram: sendMessage: %s", resp.Description)
		}
	}
	if err != nil {
		return 0, fmt.Errorf("telegram: sendMessage: %w", err)
	}
	return 0, nil
}

// services lists the first streaming services of s, saying how many more
// there are, if any.
func services(s *media.Streaming) string {
	if s == nil || len(s.Services) == 0 {
		return ""
	}
	var names []string
	for _, svc := range s.Services[:min(len(s.Services), maxServices)] {
		names = append(names, svc.Name)
	}
	list := strings.Join(names, ", ")
	if more := len(s.Services) - maxServices; more > 0 {
		list += fmt.Sprintf(" and %d more", more)
	}
	return list
}

// shorten returns s, cut to n characters with an ellipsis if it is longer.
func shorten(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return strings.TrimSpace(string(r[:n-1])) + "…"
	}
	return s
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
