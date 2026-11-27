package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

// TestEndToEnd runs pickarr against fake services: it checks the summary sent
// on the first run, decides on the recommendations through the API, adding a
// movie and a TV show, then restarts pickarr to check nothing is sent twice.
// Run it with -v to see the message and logs.
func TestEndToEnd(t *testing.T) {
	fake := newFakeServices(t)
	dbPath := filepath.Join(t.TempDir(), "pickarr.db")

	app := startApp(t, fake, dbPath)
	app.waitForRun(t, 1)

	msgs := fake.sentMessages()
	for _, m := range msgs {
		t.Logf("Telegram message:\n%s\n", m)
	}
	want := `<b>🍿 4 new recommendations</b>

<b>🎥 Movies</b>
• <a href="https://www.imdb.com/title/tt1000001">The Last Lighthouse (2026)</a> · 8.4 · by Northwind Pictures
• <a href="https://www.imdb.com/title/tt1000007">Second Wind (2025)</a> · 7.1 · by Han River Films · on Netflix

<b>📺 TV Shows</b>
• <a href="https://www.imdb.com/title/tt2000001">Harbor Lights (2025)</a> · 8.6 · by Atlântico TV · on Max, RTP Play
• <a href="https://www.imdb.com/title/tt2000002">Spirit Blade (2026)</a> · 8.0 · by Kumo Studio

<a href="` + app.url + `">👉 Review 4 pending</a>`
	if len(msgs) != 1 || msgs[0] != want {
		t.Errorf("sent %d messages, want a single one:\n%s", len(msgs), want)
	}
	if !strings.Contains(app.logs.String(), `msg="skipping title" imdb_id=tt1000006`) {
		t.Error("the title unknown to TMDb was not reported as skipped")
	}

	recs := app.recommendations(t)
	// Streaming services are checked at a time the test doesn't control.
	for id, r := range recs {
		if streaming, ok := r["streaming"].(map[string]any); ok {
			if streaming["checkedAt"] == nil {
				t.Errorf("%s: no time the streaming services were checked at", id)
			}
			delete(streaming, "checkedAt")
		}
	}
	checkStatuses(t, recs, map[string]string{
		"tt1000001": "sent", "tt1000007": "sent", "tt2000001": "sent", "tt2000002": "sent",
		"tt1000005": "blocked",
	})
	checkFields(t, recs["tt1000001"], map[string]any{
		"kind":      "movie",
		"title":     "The Last Lighthouse",
		"year":      2026.0,
		"overview":  "A keeper & her daughter guard the <last> light on a dying coast.",
		"posterUrl": "https://image.test/posters/501.jpg",
		"genres":    []any{"Drama", "Mystery"},
		"from":      "Northwind Pictures",
		"imdbUrl":   "https://www.imdb.com/title/tt1000001",
		"rating":    8.4,
		"votes":     251000.0,
		"rank":      1.0,
		"language":  "en",
		"cast":      []any{"Tom Hale", "Mia Chen", "Ana Ribeiro", "Leo Brandt", "Extra Person"},
		"streaming": map[string]any{"region": "PT", "services": []any{}, "link": ""},
	})
	checkFields(t, recs["tt2000001"], map[string]any{
		"streaming": map[string]any{
			"region": "PT",
			"services": []any{
				map[string]any{"name": "Max", "logoUrl": "https://image.tmdb.org/t/p/w92/Max.jpg"},
				map[string]any{"name": "RTP Play", "logoUrl": "https://image.tmdb.org/t/p/w92/RTP Play.jpg"},
			},
			"link": "https://www.themoviedb.org/tv/800/watch?locale=PT",
		},
	})

	if got := app.get(t, "/"); !strings.Contains(got, "<title>Pickarr</title>") {
		t.Errorf("GET / = %q, want the web UI", got)
	}

	t.Run("add movie", func(t *testing.T) {
		resp := app.post(t, "/api/recommendations/tt1000001/add", http.StatusOK)
		if want := "http://radarr.test/movie/501"; resp["libraryUrl"] != want {
			t.Errorf("libraryUrl = %v, want %q", resp["libraryUrl"], want)
		}

		fake.mu.Lock()
		defer fake.mu.Unlock()
		checkFields(t, fake.addedMovie, map[string]any{
			"imdbId":           "tt1000001",
			"title":            "The Last Lighthouse",
			"rootFolderPath":   "/media/radarr.test",
			"qualityProfileId": 4.0,
			"tags":             []any{7.0},
			"monitored":        true,
			"addOptions":       map[string]any{"searchForMovie": true},
		})
		if len(fake.tags) == 0 || fake.tags[0]["label"] != "pickarr" {
			t.Errorf("created tags = %v, want pickarr", fake.tags)
		}
	})

	t.Run("add TV show", func(t *testing.T) {
		resp := app.post(t, "/api/recommendations/tt2000002/add", http.StatusOK)
		if want := "http://sonarr.test/series/spirit-blade"; resp["libraryUrl"] != want {
			t.Errorf("libraryUrl = %v, want %q", resp["libraryUrl"], want)
		}

		fake.mu.Lock()
		defer fake.mu.Unlock()
		checkFields(t, fake.addedSeries, map[string]any{
			"imdbId":            "tt2000002",
			"seriesType":        "anime",
			"rootFolderPath":    "/media/sonarr.test",
			"qualityProfileId":  4.0,
			"languageProfileId": 1.0,
			"seasonFolder":      true,
			"tags":              []any{7.0},
			"monitored":         true,
			"seasons":           []any{map[string]any{"seasonNumber": 1.0, "monitored": true}},
		})
	})

	t.Run("delay and dismiss", func(t *testing.T) {
		app.post(t, "/api/recommendations/tt1000007/delay", http.StatusNoContent)
		app.post(t, "/api/recommendations/tt2000001/dismiss", http.StatusNoContent)
		app.post(t, "/api/recommendations/tt1000001/delay", http.StatusConflict)   // Added above.
		app.post(t, "/api/recommendations/tt1000005/dismiss", http.StatusConflict) // Never sent.
		app.post(t, "/api/recommendations/tt9999999/delay", http.StatusNotFound)

		recs := app.recommendations(t)
		checkStatuses(t, recs, map[string]string{
			"tt1000001": "added", "tt1000007": "delayed", "tt2000001": "dismissed", "tt2000002": "added",
			"tt1000005": "blocked",
		})
		if want := "http://radarr.test/movie/501"; recs["tt1000001"]["libraryUrl"] != want {
			t.Errorf("libraryUrl of the added movie = %v, want %q", recs["tt1000001"]["libraryUrl"], want)
		}
	})

	t.Run("update streaming services", func(t *testing.T) {
		// Second Wind has since reached Max.
		fake.mu.Lock()
		fake.streaming = map[string][]string{"tt1000007": {"Netflix", "Max"}}
		fake.mu.Unlock()

		resp := app.post(t, "/api/recommendations/tt1000007/streaming", http.StatusOK)
		streaming, _ := resp["streaming"].(map[string]any)
		services, _ := streaming["services"].([]any)
		if len(services) != 2 || streaming["checkedAt"] == nil || resp["status"] != "delayed" {
			t.Errorf("updated recommendation = %v, want it still delayed, on 2 services, with when they were checked", resp)
		}
	})

	t.Run("refresh", func(t *testing.T) {
		resp := app.post(t, "/api/refresh", http.StatusOK)
		last, _ := resp["last"].(map[string]any)
		if resp["running"] != false || last["new"] != 0.0 || last["error"] != nil || resp["next"] == nil {
			t.Errorf("refresh = %v, want a run that found nothing new, and the next one scheduled", resp)
		}
		if got := len(fake.sentMessages()); got != len(msgs) {
			t.Errorf("refreshing sent %d more messages, with nothing new", got-len(msgs))
		}
	})

	if err := app.stop(); err != nil {
		t.Fatalf("pickarr stopped with: %v", err)
	}

	// After a restart on the same database, everything is already known, and
	// the delayed movie has not gained votes.
	restarted := startApp(t, fake, dbPath)
	restarted.waitForRun(t, 1)
	if err := restarted.stop(); err != nil {
		t.Fatalf("pickarr stopped with: %v", err)
	}
	if got := len(fake.sentMessages()); got != len(msgs) {
		t.Errorf("after restarting, %d more messages were sent", got-len(msgs))
	}

	logs := app.logs.String() + restarted.logs.String()
	t.Logf("pickarr logs:\n%s", logs)
	for _, secret := range []string{radarrAPIKey, sonarrAPIKey, tmdbAPIKey, telegramToken} {
		if strings.Contains(logs, secret) {
			t.Errorf("logs leak %q", secret)
		}
	}
}

// ui stands for the built web UI.
var ui = fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Pickarr</title>")}}

type app struct {
	url  string
	logs *syncBuffer
	stop func() error
}

// startApp runs pickarr on a free port, with every outgoing request going to
// fake.
func startApp(t *testing.T, fake *fakeServices, dbPath string) *app {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{url: "http://" + ln.Addr().String(), logs: &syncBuffer{}}

	env := map[string]string{
		"RADARR_URL":                  "http://radarr.test",
		"RADARR_API_KEY":              radarrAPIKey,
		"RADARR_QUALITY_PROFILE_NAME": "Ultra-HD",
		"SONARR_URL":                  "http://sonarr.test",
		"SONARR_API_KEY":              sonarrAPIKey,
		"SONARR_QUALITY_PROFILE_NAME": "Ultra-HD",
		"TMDB_API_KEY":                tmdbAPIKey,
		"ACTION_ADDRESS":              a.url,
		"TELEGRAM_USER_TOKEN":         telegramToken,
		"TELEGRAM_CHAT_ID":            "42",
		"LANGUAGE_BLACKLIST":          "hi",
		"DATABASE_PATH":               dbPath,
		"LOG_LEVEL":                   "debug",
	}

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, func(name string) string { return env[name] }, a.logs, ln, fake, ui)
	}()
	a.stop = sync.OnceValue(func() error {
		cancel()
		return <-done
	})
	t.Cleanup(func() { a.stop() })
	return a
}

// waitForRun waits until the tracker has completed n runs.
func (a *app) waitForRun(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for strings.Count(a.logs.String(), `msg="next run scheduled"`) < n {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for run %d; logs:\n%s", n, a.logs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// get returns the body of a GET of path.
func (a *app) get(t *testing.T, path string) string {
	t.Helper()
	resp, err := http.Get(a.url + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: status %d (body: %s)", path, resp.StatusCode, body)
	}
	return string(body)
}

// post posts to path, checks the response status, and returns the decoded
// response, if any.
func (a *app) post(t *testing.T, path string, wantStatus int) map[string]any {
	t.Helper()
	resp, err := http.Post(a.url+path, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("POST %s: status %d, want %d (body: %s)", path, resp.StatusCode, wantStatus, body)
	}
	var v map[string]any
	if len(body) > 0 {
		if err := json.Unmarshal(body, &v); err != nil {
			t.Fatalf("POST %s: decoding response: %v", path, err)
		}
	}
	return v
}

// recommendations returns the recommendations listed by the API, by IMDb ID.
func (a *app) recommendations(t *testing.T) map[string]map[string]any {
	t.Helper()
	var resp struct{ Recommendations []map[string]any }
	if err := json.Unmarshal([]byte(a.get(t, "/api/recommendations")), &resp); err != nil {
		t.Fatalf("decoding recommendations: %v", err)
	}
	recs := map[string]map[string]any{}
	for _, r := range resp.Recommendations {
		recs[r["imdbId"].(string)] = r
	}
	return recs
}

func checkStatuses(t *testing.T, recs map[string]map[string]any, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	for id, r := range recs {
		got[id] = r["status"].(string)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("statuses = %v, want %v", got, want)
	}
}

func checkFields(t *testing.T, got, want map[string]any) {
	t.Helper()
	if got == nil {
		t.Fatal("nothing to check")
	}
	for k, w := range want {
		if !reflect.DeepEqual(got[k], w) {
			t.Errorf("%s = %#v, want %#v", k, got[k], w)
		}
	}
}

// syncBuffer is a bytes.Buffer that pickarr can log to while the test reads
// it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}
