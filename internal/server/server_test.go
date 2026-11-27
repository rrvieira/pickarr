package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/tracker"
)

type fakeAdder struct {
	pageURL string
	err     error
	added   []string
}

func (f *fakeAdder) Add(_ context.Context, imdbID string) (string, error) {
	f.added = append(f.added, imdbID)
	return f.pageURL, f.err
}

// fakeRecs keeps recommendations in memory, and fails with err when it is
// set.
type fakeRecs struct {
	recs map[string]media.SavedRecommendation
	err  error
}

func (f *fakeRecs) Recommendations(context.Context) ([]media.SavedRecommendation, error) {
	var recs []media.SavedRecommendation
	for _, id := range []string{"tt1", "tt2", "tt3"} {
		if r, ok := f.recs[id]; ok {
			recs = append(recs, r)
		}
	}
	return recs, f.err
}

func (f *fakeRecs) Recommendation(_ context.Context, imdbID string) (media.SavedRecommendation, bool, error) {
	r, ok := f.recs[imdbID]
	return r, ok, nil
}

func (f *fakeRecs) set(imdbID string, status media.Status, from ...media.Status) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	r := f.recs[imdbID]
	for _, s := range from {
		if r.Status == s {
			r.Status = status
			f.recs[imdbID] = r
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeRecs) Delay(_ context.Context, imdbID string) (bool, error) {
	return f.set(imdbID, media.StatusDelayed, media.StatusSent, media.StatusDelayed)
}

func (f *fakeRecs) Dismiss(_ context.Context, imdbID string) (bool, error) {
	return f.set(imdbID, media.StatusDismissed, media.StatusSent, media.StatusDelayed)
}

func (f *fakeRecs) UpdateStreaming(_ context.Context, imdbID string, streaming *media.Streaming) (bool, error) {
	if f.err != nil {
		return false, f.err
	}
	r, ok := f.recs[imdbID]
	r.Streaming = streaming
	f.recs[imdbID] = r
	return ok, nil
}

// fakeStreaming knows where titles can be streamed, and fails with err when
// it is set.
type fakeStreaming struct {
	services map[string][]string
	err      error
}

func (f *fakeStreaming) Streaming(_ context.Context, imdbID string) (*media.Streaming, error) {
	if f.err != nil {
		return nil, f.err
	}
	s := &media.Streaming{Region: "PT", Services: []media.StreamingService{}, CheckedAt: recommendedAt.Add(24 * time.Hour)}
	for _, name := range f.services[imdbID] {
		s.Services = append(s.Services, media.StreamingService{Name: name})
	}
	return s, nil
}

func (f *fakeRecs) MarkAdded(_ context.Context, imdbID, libraryURL string) error {
	if f.err != nil {
		return f.err
	}
	r := f.recs[imdbID]
	r.Status, r.LibraryURL = media.StatusAdded, libraryURL
	f.recs[imdbID] = r
	return nil
}

var (
	recommendedAt = time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	movie         = media.SavedRecommendation{
		Recommendation: media.Recommendation{
			Title:    media.Title{IMDbID: "tt1", Name: "The Last Lighthouse", Year: 2026, Overview: "A keeper.", PosterURL: "https://img/1.jpg", Genres: []string{"Drama"}, From: "Northwind"},
			Link:     "https://www.imdb.com/title/tt1",
			Rating:   8.4,
			Votes:    251000,
			Rank:     1,
			Language: "en",
			Cast:     []string{"Tom Hale"},
			Streaming: &media.Streaming{
				Region:   "PT",
				Services: []media.StreamingService{{Name: "Netflix", LogoURL: "https://img/netflix.jpg"}},
				Link:     "https://tmdb/movie/1/watch?locale=PT",
			},
			Delayed: &media.Delayed{Rating: 8.1, Votes: 3200, RecommendedAt: recommendedAt.Add(-8 * 24 * time.Hour)},
		},
		Kind:          media.Movie,
		Status:        media.StatusSent,
		RecommendedAt: recommendedAt,
		UpdatedAt:     recommendedAt,
	}
	show = media.SavedRecommendation{
		Recommendation: media.Recommendation{Title: media.Title{IMDbID: "tt2", Name: "Harbor Lights"}},
		Kind:           media.TVShow,
		Status:         media.StatusSent,
	}
	added = media.SavedRecommendation{
		Recommendation: media.Recommendation{Title: media.Title{IMDbID: "tt3", Name: "Owned"}},
		Kind:           media.Movie,
		Status:         media.StatusAdded,
	}
)

// fakeTracker refreshes by recording a run that found refreshNew titles, or
// fails with refreshErr.
type fakeTracker struct {
	status     tracker.Status
	refreshNew int
	refreshErr error
	refreshes  int
}

func (f *fakeTracker) Refresh(context.Context) (tracker.RunStatus, error) {
	if f.refreshErr != nil {
		return tracker.RunStatus{}, f.refreshErr
	}
	f.refreshes++
	run := tracker.RunStatus{StartedAt: recommendedAt, EndedAt: recommendedAt.Add(5 * time.Second), New: f.refreshNew}
	f.status.Last = &run
	return run, nil
}

func (f *fakeTracker) Status() tracker.Status {
	return f.status
}

var assets = fstest.MapFS{
	"index.html":    {Data: []byte("<!doctype html><title>Pickarr</title>")},
	"assets/app.js": {Data: []byte("console.log('pickarr')")},
	"favicon.svg":   {Data: []byte("<svg/>")},
}

type fixture struct {
	h         http.Handler
	recs      *fakeRecs
	tracker   *fakeTracker
	streaming *fakeStreaming
	movies    *fakeAdder
	tvShows   *fakeAdder
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{
		recs:      &fakeRecs{recs: map[string]media.SavedRecommendation{"tt1": movie, "tt2": show, "tt3": added}},
		movies:    &fakeAdder{pageURL: "http://radarr/movie/42"},
		tvShows:   &fakeAdder{pageURL: "http://sonarr/series/harbor-lights"},
		tracker:   &fakeTracker{status: tracker.Status{Next: recommendedAt.Add(12 * time.Hour)}},
		streaming: &fakeStreaming{services: map[string][]string{"tt2": {"Max"}}},
	}
	h, err := New(Services{
		Libraries:       map[media.Kind]Adder{media.Movie: f.movies, media.TVShow: f.tvShows},
		Recommendations: f.recs,
		Tracker:         f.tracker,
		Streaming:       f.streaming,
	}, assets, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	f.h = h
	return f
}

func (f *fixture) do(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, httptest.NewRequest(method, path, nil))
	return rec
}

func decodeJSON[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.NewDecoder(rec.Body).Decode(&v); err != nil {
		t.Fatalf("decoding response: %v", err)
	}
	return v
}

func TestList(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, http.MethodGet, "/api/recommendations")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	got := decodeJSON[struct{ Recommendations []map[string]any }](t, rec).Recommendations
	if len(got) != 3 {
		t.Fatalf("listed %d recommendations, want 3", len(got))
	}

	want := map[string]any{
		"imdbId":    "tt1",
		"kind":      "movie",
		"status":    "sent",
		"title":     "The Last Lighthouse",
		"year":      2026.0,
		"overview":  "A keeper.",
		"posterUrl": "https://img/1.jpg",
		"genres":    []any{"Drama"},
		"from":      "Northwind",
		"imdbUrl":   "https://www.imdb.com/title/tt1",
		"rating":    8.4,
		"votes":     251000.0,
		"rank":      1.0,
		"language":  "en",
		"cast":      []any{"Tom Hale"},
		"streaming": map[string]any{
			"region":   "PT",
			"services": []any{map[string]any{"name": "Netflix", "logoUrl": "https://img/netflix.jpg"}},
			"link":     "https://tmdb/movie/1/watch?locale=PT",
		},
		"previous":      map[string]any{"rating": 8.1, "votes": 3200.0, "recommendedAt": "2026-11-18T09:00:00Z"},
		"recommendedAt": "2026-11-26T09:00:00Z",
		"updatedAt":     "2026-11-26T09:00:00Z",
	}
	if !reflect.DeepEqual(got[0], want) {
		t.Errorf("first recommendation =\n%v\nwant\n%v", got[0], want)
	}
	if got[1]["kind"] != "tv" || !reflect.DeepEqual(got[1]["genres"], []any{}) || got[1]["previous"] != nil || got[1]["streaming"] != nil {
		t.Errorf("second recommendation = %v, want a TV show with empty lists, and no previous standing or streaming services", got[1])
	}
}

func TestAdd(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, http.MethodPost, "/api/recommendations/tt2/add")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	if got := decodeJSON[map[string]string](t, rec); got["libraryUrl"] != "http://sonarr/series/harbor-lights" {
		t.Errorf("response = %v, want the page in Sonarr", got)
	}
	if len(f.tvShows.added) != 1 || len(f.movies.added) != 0 {
		t.Errorf("added %v to Radarr and %v to Sonarr, want only tt2 to Sonarr", f.movies.added, f.tvShows.added)
	}
	if r := f.recs.recs["tt2"]; r.Status != media.StatusAdded || r.LibraryURL != "http://sonarr/series/harbor-lights" {
		t.Errorf("recorded status %q and library URL %q", r.Status, r.LibraryURL)
	}
}

func TestAddFailures(t *testing.T) {
	tests := []struct {
		name       string
		path       string
		setup      func(*fixture)
		wantStatus int
		wantStored media.Status
	}{
		{"library down", "/api/recommendations/tt1/add", func(f *fixture) { f.movies.err = errors.New("radarr is down") }, http.StatusBadGateway, media.StatusSent},
		{"recording fails", "/api/recommendations/tt1/add", func(f *fixture) { f.recs.err = errors.New("disk full") }, http.StatusOK, media.StatusSent},
		{"unknown title", "/api/recommendations/tt9/add", func(*fixture) {}, http.StatusNotFound, ""},
		{"invalid ID", "/api/recommendations/nope/add", func(*fixture) {}, http.StatusBadRequest, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			tt.setup(f)

			rec := f.do(t, http.MethodPost, tt.path)
			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := f.recs.recs["tt1"].Status; tt.wantStored != "" && got != tt.wantStored {
				t.Errorf("tt1 recorded as %q, want %q", got, tt.wantStored)
			}
			if tt.wantStatus >= 400 && decodeJSON[map[string]string](t, rec)["error"] == "" {
				t.Error("error response has no message")
			}
		})
	}
}

func TestDecide(t *testing.T) {
	tests := []struct {
		path       string
		wantStatus int
		wantError  string
	}{
		{"/api/recommendations/tt1/delay", http.StatusNoContent, ""},
		{"/api/recommendations/tt1/dismiss", http.StatusNoContent, ""},
		{"/api/recommendations/tt3/delay", http.StatusConflict, "Owned is added, so it cannot be delayed"},
		{"/api/recommendations/tt3/dismiss", http.StatusConflict, "Owned is added, so it cannot be dismissed"},
		{"/api/recommendations/tt9/delay", http.StatusNotFound, "no recommendation of tt9"},
	}
	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			f := newFixture(t)

			rec := f.do(t, http.MethodPost, tt.path)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if tt.wantError != "" {
				if got := decodeJSON[map[string]string](t, rec)["error"]; got != tt.wantError {
					t.Errorf("error = %q, want %q", got, tt.wantError)
				}
			}
		})
	}

	f := newFixture(t)
	f.recs.err = errors.New("disk full")
	if rec := f.do(t, http.MethodPost, "/api/recommendations/tt1/delay"); rec.Code != http.StatusInternalServerError {
		t.Errorf("delaying with a failing store: status = %d, want %d", rec.Code, http.StatusInternalServerError)
	}
}

func TestUI(t *testing.T) {
	f := newFixture(t)

	tests := []struct {
		method, path string
		wantStatus   int
		wantBody     string
		wantCache    string
	}{
		{http.MethodGet, "/", http.StatusOK, "<title>Pickarr</title>", "no-cache"},
		{http.MethodGet, "/history", http.StatusOK, "<title>Pickarr</title>", "no-cache"},
		{http.MethodGet, "/assets/app.js", http.StatusOK, "console.log", "public, max-age=31536000, immutable"},
		{http.MethodGet, "/favicon.svg", http.StatusOK, "<svg/>", ""},
		{http.MethodGet, "/api/health", http.StatusOK, "ok", ""},
		{http.MethodGet, "/api/elsewhere", http.StatusNotFound, `"error"`, "no-store"},
		{http.MethodPost, "/api/elsewhere", http.StatusNotFound, `"error"`, "no-store"},
		// Actions are never taken from a GET, which prefetches may send.
		{http.MethodGet, "/api/recommendations/tt1/add", http.StatusNotFound, `"error"`, "no-store"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			rec := f.do(t, tt.method, tt.path)
			body, _ := io.ReadAll(rec.Body)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body: %s)", rec.Code, tt.wantStatus, body)
			}
			if !strings.Contains(string(body), tt.wantBody) {
				t.Errorf("body = %q, want it to contain %q", body, tt.wantBody)
			}
			if got := rec.Header().Get("Cache-Control"); got != tt.wantCache {
				t.Errorf("Cache-Control = %q, want %q", got, tt.wantCache)
			}
			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
		})
	}
}

func TestUpdateStreaming(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, http.MethodPost, "/api/recommendations/tt2/streaming")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	got := decodeJSON[map[string]any](t, rec)
	want := map[string]any{"region": "PT", "services": []any{map[string]any{"name": "Max", "logoUrl": ""}}, "link": "", "checkedAt": "2026-11-27T09:00:00Z"}
	if got["imdbId"] != "tt2" || !reflect.DeepEqual(got["streaming"], want) {
		t.Errorf("response = %v, want tt2 with streaming %v", got, want)
	}
	if r := f.recs.recs["tt2"]; r.Streaming == nil || r.Streaming.Services[0].Name != "Max" || r.Status != media.StatusSent {
		t.Errorf("recorded %+v, want the new streaming services and the status kept", r)
	}

	f.streaming.err = errors.New("tmdb is down")
	if rec := f.do(t, http.MethodPost, "/api/recommendations/tt2/streaming"); rec.Code != http.StatusBadGateway {
		t.Errorf("with TMDb down: status = %d, want %d", rec.Code, http.StatusBadGateway)
	}
	if rec := f.do(t, http.MethodPost, "/api/recommendations/tt9/streaming"); rec.Code != http.StatusNotFound {
		t.Errorf("for an unknown title: status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestStatus(t *testing.T) {
	f := newFixture(t)

	rec := f.do(t, http.MethodGet, "/api/status")
	if got, want := decodeJSON[map[string]any](t, rec), map[string]any{"running": false, "next": "2026-11-26T21:00:00Z"}; !reflect.DeepEqual(got, want) {
		t.Errorf("status before any run = %v, want %v", got, want)
	}

	f.tracker.status = tracker.Status{
		Running: true,
		Last:    &tracker.RunStatus{StartedAt: recommendedAt, EndedAt: recommendedAt.Add(time.Second), Err: errors.New("tracking movies: radarr is down")},
	}
	rec = f.do(t, http.MethodGet, "/api/status")
	want := map[string]any{
		"running": true,
		"last":    map[string]any{"startedAt": "2026-11-26T09:00:00Z", "endedAt": "2026-11-26T09:00:01Z", "new": 0.0, "error": "tracking movies: radarr is down"},
	}
	if got := decodeJSON[map[string]any](t, rec); !reflect.DeepEqual(got, want) {
		t.Errorf("status during a run after a failure =\n%v\nwant\n%v", got, want)
	}
}

func TestRefresh(t *testing.T) {
	f := newFixture(t)
	f.tracker.refreshNew = 3

	rec := f.do(t, http.MethodPost, "/api/refresh")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusOK)
	}
	got := decodeJSON[map[string]any](t, rec)
	if last, _ := got["last"].(map[string]any); f.tracker.refreshes != 1 || last["new"] != 3.0 {
		t.Errorf("refreshed %d times, replying %v, want once, with the 3 new recommendations", f.tracker.refreshes, got)
	}

	f.tracker.refreshErr = tracker.ErrNotRunning
	if rec := f.do(t, http.MethodPost, "/api/refresh"); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("refreshing a stopped tracker: status = %d, want %d", rec.Code, http.StatusServiceUnavailable)
	}
}

func TestNewWithoutUI(t *testing.T) {
	if _, err := New(Services{}, fstest.MapFS{}, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("New succeeded without index.html")
	}
}
