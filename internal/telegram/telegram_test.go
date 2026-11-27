package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/rrvieira/pickarr/internal/media"
)

const token = "123:secret-token"

// fakeTelegram records the messages sent to it. Its fail function, when set,
// decides the response to each message.
type fakeTelegram struct {
	t        *testing.T
	messages []string
	fail     func(n int) (status int, body string)
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if want := "/bot" + token + "/sendMessage"; r.URL.Path != want {
		f.t.Errorf("path = %q, want %q", r.URL.Path, want)
	}
	var msg struct {
		ChatID             int64  `json:"chat_id"`
		Text               string `json:"text"`
		ParseMode          string `json:"parse_mode"`
		LinkPreviewOptions struct {
			IsDisabled bool `json:"is_disabled"`
		} `json:"link_preview_options"`
	}
	if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
		f.t.Errorf("decoding message: %v", err)
	}
	if msg.ChatID != 42 || msg.ParseMode != "HTML" || !msg.LinkPreviewOptions.IsDisabled {
		f.t.Errorf("chat_id = %d, parse_mode = %q, link previews disabled = %v, want 42, HTML and true", msg.ChatID, msg.ParseMode, msg.LinkPreviewOptions.IsDisabled)
	}

	n := len(f.messages)
	f.messages = append(f.messages, msg.Text)
	if f.fail != nil {
		if status, body := f.fail(n); status != 0 {
			w.WriteHeader(status)
			w.Write([]byte(body))
			return
		}
	}
	w.Write([]byte(`{"ok": true, "result": {}}`))
}

func newTestClient(t *testing.T) (*Client, *fakeTelegram) {
	t.Helper()
	f := &fakeTelegram{t: t}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)

	c := New(token, 42, "http://pickarr:7877/", srv.Client())
	c.baseURL = srv.URL
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c, f
}

func rec(id, name string, year int, rating float64) media.Recommendation {
	return media.Recommendation{
		Title:  media.Title{IMDbID: id, Name: name, Year: year},
		Link:   "https://www.imdb.com/title/" + id,
		Rating: rating,
	}
}

func TestNotifyRecommendations(t *testing.T) {
	c, f := newTestClient(t)

	again := rec("tt3", "Spirit Blade", 2026, 8)
	again.Delayed = &media.Delayed{Rating: 7.6, Votes: 3200}
	again.From = "Kumo Studio"
	harbor := rec("tt2", "Harbor Lights", 2025, 8.6)
	harbor.From = "HBO"
	harbor.Streaming = &media.Streaming{Region: "PT", Services: []media.StreamingService{{Name: "Max"}}}
	movie := rec("tt1", "Tom & Jerry", 2024, 7)
	movie.Streaming = &media.Streaming{Region: "PT", Services: []media.StreamingService{{Name: "Netflix"}, {Name: "Filmin"}, {Name: "RTP Play"}}}
	recs := map[media.Kind][]media.Recommendation{
		media.TVShow: {harbor, again},
		media.Movie:  {movie},
	}
	if err := c.NotifyRecommendations(t.Context(), recs, 5); err != nil {
		t.Fatalf("NotifyRecommendations: %v", err)
	}

	want := `<b>🍿 3 new recommendations</b>

<b>🎥 Movies</b>
• <a href="https://www.imdb.com/title/tt1">Tom &amp; Jerry (2024)</a> · 7.0 · on Netflix, Filmin and 1 more

<b>📺 TV Shows</b>
• <a href="https://www.imdb.com/title/tt2">Harbor Lights (2025)</a> · 8.6 · by HBO · on Max
• <a href="https://www.imdb.com/title/tt3">Spirit Blade (2026)</a> · 8.0 (was 7.6) 🔁 · by Kumo Studio

<a href="http://pickarr:7877/">👉 Review 5 pending</a>`
	if len(f.messages) != 1 || f.messages[0] != want {
		t.Errorf("messages =\n%s\nwant a single one:\n%s", strings.Join(f.messages, "\n---\n"), want)
	}
}

func TestNotifyRecommendationsSingle(t *testing.T) {
	c, f := newTestClient(t)

	recs := map[media.Kind][]media.Recommendation{media.TVShow: {rec("tt1", "Show", 2025, 8)}}
	if err := c.NotifyRecommendations(t.Context(), recs, 1); err != nil {
		t.Fatalf("NotifyRecommendations: %v", err)
	}
	if !strings.HasPrefix(f.messages[0], "<b>🍿 1 new recommendation</b>\n\n<b>📺 TV Shows</b>\n") {
		t.Errorf("message =\n%s", f.messages[0])
	}
}

func TestNotifyRecommendationsEmpty(t *testing.T) {
	c, f := newTestClient(t)

	if err := c.NotifyRecommendations(t.Context(), map[media.Kind][]media.Recommendation{media.Movie: nil}, 3); err != nil {
		t.Fatalf("NotifyRecommendations: %v", err)
	}
	if len(f.messages) != 0 {
		t.Errorf("sent %d messages for no new recommendations", len(f.messages))
	}
}

func TestNotifyRecommendationsListsAFew(t *testing.T) {
	c, f := newTestClient(t)

	// Every title as long as can be, with a delay to mention, for both kinds.
	long := func(i int) media.Recommendation {
		r := rec(fmt.Sprintf("tt%d", i), strings.Repeat("Long Title ", 20), 2025, 7)
		r.Delayed = &media.Delayed{Rating: 6.5}
		r.From = strings.Repeat("Big Studio ", 10)
		r.Streaming = &media.Streaming{Services: []media.StreamingService{
			{Name: "Amazon Prime Video with Ads"}, {Name: "Netflix Standard with Ads"}, {Name: "Max"},
		}}
		return r
	}
	var movies, shows []media.Recommendation
	for i := range 100 {
		movies = append(movies, long(i))
		shows = append(shows, long(1000+i))
	}
	recs := map[media.Kind][]media.Recommendation{media.Movie: movies, media.TVShow: shows}
	if err := c.NotifyRecommendations(t.Context(), recs, 200); err != nil {
		t.Fatalf("NotifyRecommendations: %v", err)
	}

	msg := f.messages[0]
	if n := strings.Count(msg, "• "); n != 2*maxListed {
		t.Errorf("listed %d titles, want %d of each kind", n, maxListed)
	}
	if !strings.Contains(msg, "<i>…and 90 more</i>") {
		t.Errorf("message does not say how many titles are left out:\n%s", msg)
	}
	// Telegram's limit applies to the text, once its HTML is parsed.
	text := html.UnescapeString(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(msg, ""))
	if n := utf8.RuneCountInString(text); n > 4096 {
		t.Errorf("message has %d characters, more than Telegram accepts", n)
	}
	if !strings.Contains(msg, strings.TrimSpace(strings.Repeat("Long Title ", 8)[:maxName-1])+"… (2025)") {
		t.Errorf("long names are not shortened:\n%s", msg)
	}
}

func TestNotifyRecommendationsRetriesWhenRateLimited(t *testing.T) {
	c, f := newTestClient(t)
	f.fail = func(n int) (int, string) {
		if n == 0 {
			return http.StatusTooManyRequests, `{"ok": false, "error_code": 429, "description": "Too Many Requests: retry after 1", "parameters": {"retry_after": 1}}`
		}
		return 0, ""
	}

	recs := map[media.Kind][]media.Recommendation{media.Movie: {rec("tt1", "Movie", 2025, 7)}}
	if err := c.NotifyRecommendations(t.Context(), recs, 1); err != nil {
		t.Fatalf("NotifyRecommendations: %v", err)
	}
	if len(f.messages) != 2 || f.messages[0] != f.messages[1] {
		t.Errorf("sent %d messages, want the summary twice", len(f.messages))
	}
}

func TestNotifyRecommendationsReportsFailures(t *testing.T) {
	c, f := newTestClient(t)
	f.fail = func(int) (int, string) {
		return http.StatusBadRequest, `{"ok": false, "error_code": 400, "description": "Bad Request: can't parse entities"}`
	}

	recs := map[media.Kind][]media.Recommendation{media.Movie: {rec("tt1", "Movie", 2025, 7)}}
	err := c.NotifyRecommendations(t.Context(), recs, 1)
	if err == nil {
		t.Fatal("NotifyRecommendations succeeded although the summary was rejected")
	}
	if msg := err.Error(); !strings.Contains(msg, "can't parse entities") || strings.Contains(msg, token) {
		t.Errorf("error = %q, want Telegram's reason, without the token", msg)
	}
}

func TestNotifyError(t *testing.T) {
	c, f := newTestClient(t)

	if err := c.NotifyError(t.Context(), media.TVShow, errors.New(`sonarr: GET series: unexpected status 401: <html>`)); err != nil {
		t.Fatalf("NotifyError: %v", err)
	}
	want := `<b>Something went wrong</b>
<b>Tracking:</b> <code>TV Shows</code>
<b>Details:</b> <code>sonarr: GET series: unexpected status 401: &lt;html&gt;</code>`
	if f.messages[0] != want {
		t.Errorf("message =\n%s\nwant\n%s", f.messages[0], want)
	}
}
