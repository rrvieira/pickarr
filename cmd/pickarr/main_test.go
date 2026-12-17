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
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

// pageURL is the address of pickarr the Telegram summaries link to.
const pageURL = "http://pickarr.test:7877"

// firstSummary is the Telegram summary of the first run, with the language
// blacklist of legacyEnv.
const firstSummary = `<b>🍿 4 new recommendations</b>

<b>🎥 Movies</b>
• <a href="https://www.imdb.com/title/tt1000001">The Last Lighthouse (2026)</a> · 8.4 · by Northwind Pictures
• <a href="https://www.imdb.com/title/tt1000007">Second Wind (2025)</a> · 7.1 · by Han River Films · on Netflix

<b>📺 TV Shows</b>
• <a href="https://www.imdb.com/title/tt2000001">Harbor Lights (2025)</a> · 8.6 · by Atlântico TV · on Max, RTP Play
• <a href="https://www.imdb.com/title/tt2000002">Spirit Blade (2026)</a> · 8.0 · by Kumo Studio

<a href="` + pageURL + `">👉 Review 4 pending</a>`

// TestEndToEnd runs pickarr against fake services, configured by the
// variables it took before it had a settings page: it checks the summary sent
// on the first run, decides on the recommendations through the API, adding a
// movie and a TV show, changes the settings, then restarts pickarr to check
// nothing is sent twice and the settings changed are kept. Run it with -v to
// see the messages and logs.
func TestEndToEnd(t *testing.T) {
	fake := newFakeServices(t)
	env := legacyEnv(filepath.Join(t.TempDir(), "pickarr.db"))

	app := startApp(t, fake, env)
	app.waitForRun(t, 1)

	msgs := fake.sentMessages()
	for _, m := range msgs {
		t.Logf("Telegram message:\n%s\n", m)
	}
	if len(msgs) != 1 || msgs[0] != firstSummary {
		t.Errorf("sent %d messages, want a single one:\n%s", len(msgs), firstSummary)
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
		if resp["configured"] != true || resp["running"] != false || last["new"] != 0.0 || last["error"] != nil || resp["next"] == nil {
			t.Errorf("refresh = %v, want a run that found nothing new, and the next one scheduled", resp)
		}
		if got := len(fake.sentMessages()); got != len(msgs) {
			t.Errorf("refreshing sent %d more messages, with nothing new", got-len(msgs))
		}
	})

	t.Run("imported settings", func(t *testing.T) {
		got := app.settings(t)
		if len(got.Problems) != 0 {
			t.Errorf("problems = %v, want none", got.Problems)
		}
		if want := map[string]bool{"radarr.apiKey": true, "sonarr.apiKey": true, "tmdb.apiKey": true, "telegram.token": true}; !reflect.DeepEqual(got.Secrets, want) {
			t.Errorf("secrets = %v, want %v", got.Secrets, want)
		}
		checkFields(t, got.Settings, map[string]any{
			"languageBlacklist": []any{"hi"},
			"radarr":            map[string]any{"url": "http://radarr.test", "apiKey": "", "qualityProfile": "Ultra-HD"},
			"telegram":          map[string]any{"token": "", "chatId": "42", "pageUrl": pageURL},
			"tvShows":           map[string]any{"minYear": 2021.0, "minVotes": 3000.0, "minRating": 7.5, "delayVotes": 3000.0},
		})
	})

	t.Run("change settings", func(t *testing.T) {
		// The saved API key is never sent to another address.
		resp := app.request(t, http.MethodPost, "/api/settings/radarr/profiles", map[string]any{"url": "http://elsewhere.test"}, http.StatusUnprocessableEntity)
		if problems, _ := resp["problems"].(map[string]any); problems["radarr.apiKey"] == nil {
			t.Errorf("profiles elsewhere = %v, want the API key asked for", resp)
		}
		resp = app.request(t, http.MethodPost, "/api/settings/radarr/profiles", map[string]any{"url": "http://radarr.test"}, http.StatusOK)
		if want := []any{"HD-1080p", "Ultra-HD"}; !reflect.DeepEqual(resp["profiles"], want) {
			t.Errorf("profiles = %v, want %v", resp["profiles"], want)
		}
		app.request(t, http.MethodPut, "/api/settings", map[string]any{
			"radarr": map[string]any{"url": "http://elsewhere.test", "apiKey": "", "qualityProfile": "Ultra-HD"},
		}, http.StatusUnprocessableEntity)

		// Fewer votes make Niche Film a candidate, from the next check on.
		app.request(t, http.MethodPut, "/api/settings", map[string]any{
			"movies": map[string]any{"minYear": 2021, "minVotes": 100, "minRating": 5.7, "delayVotes": 3000},
		}, http.StatusOK)
		if got := len(fake.sentMessages()); got != len(msgs) {
			t.Errorf("changing the settings sent %d messages", got-len(msgs))
		}
		resp = app.post(t, "/api/refresh", http.StatusOK)
		if last, _ := resp["last"].(map[string]any); last["new"] != 1.0 || last["error"] != nil {
			t.Errorf("refresh = %v, want Niche Film found", resp)
		}
		want := `<b>🍿 1 new recommendation</b>

<b>🎥 Movies</b>
• <a href="https://www.imdb.com/title/tt1000004">Niche Film (2025)</a> · 7.9

<a href="` + pageURL + `">👉 Review 1 pending</a>`
		if sent := fake.sentMessages(); len(sent) != len(msgs)+1 || sent[len(sent)-1] != want {
			t.Errorf("sent %q, want a new message:\n%s", sent[len(msgs):], want)
		}
		// The recommendations made before are left as they were.
		checkStatuses(t, app.recommendations(t), map[string]string{
			"tt1000001": "added", "tt1000007": "delayed", "tt2000001": "dismissed", "tt2000002": "added",
			"tt1000005": "blocked", "tt1000004": "sent",
		})
	})

	if err := app.stop(); err != nil {
		t.Fatalf("pickarr stopped with: %v", err)
	}

	// After a restart on the same database, everything is already known, and
	// the delayed movie, now out of the chart, is looked up on its own but has
	// not gained votes. The settings come from the database, no longer from
	// the environment.
	if got := fake.lookedUp(); len(got) != 0 {
		t.Errorf("IMDb looked up %v, while every delayed title was in its chart", got)
	}
	fake.takeOffChart("tt1000007")
	restarted := startApp(t, fake, env)
	restarted.waitForRun(t, 1)
	if got := restarted.settings(t).Settings["movies"].(map[string]any)["minVotes"]; got != 100.0 {
		t.Errorf("after restarting, movies.minVotes = %v, want the 100 it was changed to", got)
	}
	if got, want := fake.lookedUp(), []string{"tt1000007"}; !slices.Equal(got, want) {
		t.Errorf("after restarting, IMDb looked up %v, want %v", got, want)
	}
	if got := restarted.recommendations(t)["tt1000007"]["status"]; got != "delayed" {
		t.Errorf("after restarting, tt1000007 is %v, want it still delayed", got)
	}
	if err := restarted.stop(); err != nil {
		t.Fatalf("pickarr stopped with: %v", err)
	}
	if got := len(fake.sentMessages()); got != len(msgs)+1 {
		t.Errorf("after restarting, %d more messages were sent", got-len(msgs)-1)
	}
	if !strings.Contains(restarted.logs.String(), `msg="these variables are ignored`) {
		t.Error("after restarting, the variables still set were not reported as ignored")
	}

	logs := app.logs.String() + restarted.logs.String()
	t.Logf("pickarr logs:\n%s", logs)
	for _, secret := range []string{radarrAPIKey, sonarrAPIKey, tmdbAPIKey, telegramToken} {
		if strings.Contains(logs, secret) {
			t.Errorf("logs leak %q", secret)
		}
	}
}

// TestFirstStart runs pickarr for the first time, with no settings in the
// environment: it waits for them to be completed through the API, then checks
// the charts right away.
func TestFirstStart(t *testing.T) {
	fake := newFakeServices(t)
	app := startApp(t, fake, map[string]string{
		"DATABASE_PATH": filepath.Join(t.TempDir(), "pickarr.db"),
		"LOG_LEVEL":     "debug",
	})

	status := app.request(t, http.MethodGet, "/api/status", nil, http.StatusOK)
	if status["configured"] != false || status["next"] != nil {
		t.Errorf("status = %v, want pickarr not configured, and no check scheduled", status)
	}
	app.post(t, "/api/refresh", http.StatusConflict)

	got := app.settings(t)
	for _, field := range []string{"radarr.url", "radarr.apiKey", "radarr.qualityProfile", "sonarr.url", "tmdb.apiKey", "telegram.token", "telegram.chatId", "telegram.pageUrl"} {
		if got.Problems[field] != "Required" {
			t.Errorf("problem of %s = %q, want Required", field, got.Problems[field])
		}
	}
	checkFields(t, got.Settings, map[string]any{
		"movies":       map[string]any{"minYear": 2021.0, "minVotes": 3000.0, "minRating": 5.7, "delayVotes": 3000.0},
		"refreshTimes": []any{"09:00"},
		"tag":          "pickarr",
		"tmdb":         map[string]any{"apiKey": "", "watchRegion": "PT"},
	})

	settings := got.Settings
	settings["radarr"] = map[string]any{"url": "http://radarr.test", "apiKey": radarrAPIKey, "qualityProfile": "Ultra-HD"}
	settings["sonarr"] = map[string]any{"url": "http://sonarr.test", "apiKey": sonarrAPIKey, "qualityProfile": "Ultra-HD"}
	settings["tmdb"] = map[string]any{"apiKey": tmdbAPIKey, "watchRegion": "PT"}
	settings["telegram"] = map[string]any{"token": telegramToken, "chatId": "42", "pageUrl": pageURL}
	settings["languageBlacklist"] = []any{"hi"}
	resp := app.request(t, http.MethodPut, "/api/settings", settings, http.StatusOK)
	if problems, _ := resp["problems"].(map[string]any); len(problems) != 0 {
		t.Errorf("problems once set = %v, want none", problems)
	}

	app.waitForRun(t, 1)
	if msgs := fake.sentMessages(); len(msgs) != 1 || msgs[0] != firstSummary {
		t.Errorf("sent %q, want a single message:\n%s", msgs, firstSummary)
	}
	if status := app.request(t, http.MethodGet, "/api/status", nil, http.StatusOK); status["configured"] != true {
		t.Errorf("status = %v, want pickarr configured", status)
	}
	if !strings.Contains(app.logs.String(), `msg="the settings are incomplete`) {
		t.Error("the incomplete settings were not logged")
	}
}

// ui stands for the built web UI.
var ui = fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>Pickarr</title>")}}

// legacyEnv returns the environment of a pickarr whose database is at dbPath,
// with the variables that set it up before it had a settings page.
func legacyEnv(dbPath string) map[string]string {
	return map[string]string{
		"RADARR_URL":                  "http://radarr.test",
		"RADARR_API_KEY":              radarrAPIKey,
		"RADARR_QUALITY_PROFILE_NAME": "Ultra-HD",
		"SONARR_URL":                  "http://sonarr.test",
		"SONARR_API_KEY":              sonarrAPIKey,
		"SONARR_QUALITY_PROFILE_NAME": "Ultra-HD",
		"TMDB_API_KEY":                tmdbAPIKey,
		"ACTION_ADDRESS":              pageURL,
		"TELEGRAM_USER_TOKEN":         telegramToken,
		"TELEGRAM_CHAT_ID":            "42",
		"LANGUAGE_BLACKLIST":          "hi",
		"DATABASE_PATH":               dbPath,
		"LOG_LEVEL":                   "debug",
	}
}

type app struct {
	url  string
	logs *syncBuffer
	stop func() error
}

// startApp runs pickarr on a free port, configured by env, with every
// outgoing request going to fake.
func startApp(t *testing.T, fake *fakeServices, env map[string]string) *app {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{url: "http://" + ln.Addr().String(), logs: &syncBuffer{}}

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
	return a.request(t, http.MethodPost, path, nil, wantStatus)
}

// request sends body, unless nil, as JSON, checks the response status, and
// returns the decoded response, if any. Responses must not leak credentials.
func (a *app) request(t *testing.T, method, path string, body any, wantStatus int) map[string]any {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(t.Context(), method, a.url+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	got, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d, want %d (body: %s)", method, path, resp.StatusCode, wantStatus, got)
	}
	checkNoSecrets(t, string(got))
	var v map[string]any
	if len(got) > 0 {
		if err := json.Unmarshal(got, &v); err != nil {
			t.Fatalf("%s %s: decoding response: %v", method, path, err)
		}
	}
	return v
}

type settingsResponse struct {
	Settings map[string]any
	Secrets  map[string]bool
	Problems map[string]string
}

// settings returns the settings, as the API sends them.
func (a *app) settings(t *testing.T) settingsResponse {
	t.Helper()
	body := a.get(t, "/api/settings")
	checkNoSecrets(t, body)
	var s settingsResponse
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatalf("decoding settings: %v", err)
	}
	return s
}

func checkNoSecrets(t *testing.T, body string) {
	t.Helper()
	for _, secret := range []string{radarrAPIKey, sonarrAPIKey, tmdbAPIKey, telegramToken} {
		if strings.Contains(body, secret) {
			t.Errorf("response leaks %q: %s", secret, body)
		}
	}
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
