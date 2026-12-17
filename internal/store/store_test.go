package store

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/settings"
)

func TestStore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pickarr.db")

	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s.Add(t.Context(), media.Movie, "tt1", "tt2"); err != nil {
		t.Fatalf("Add: %v", err)
	}
	// Adding known IDs again must not fail.
	if err := s.Add(t.Context(), media.TVShow, "tt2", "tt3"); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	// What was added survives reopening the database.
	s, err = Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	got, err := s.Known(t.Context(), []string{"tt1", "tt3", "tt4"})
	if err != nil {
		t.Fatalf("Known: %v", err)
	}
	if want := map[string]bool{"tt1": true, "tt3": true}; !reflect.DeepEqual(got, want) {
		t.Errorf("Known = %v, want %v", got, want)
	}

	got, err = s.Known(t.Context(), nil)
	if err != nil || len(got) != 0 {
		t.Errorf("Known(nil) = %v, %v, want an empty set", got, err)
	}
}

func openStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.Context(), filepath.Join(t.TempDir(), "pickarr.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestRecommendations(t *testing.T) {
	s := openStore(t)
	firstTime := time.Date(2026, 11, 20, 10, 30, 0, 0, time.UTC)
	s.now = func() time.Time { return firstTime }

	rec := media.Recommendation{
		Title:    media.Title{IMDbID: "tt1", Name: "One", Year: 2026, Overview: "Things happen.", PosterURL: "https://img/1.jpg", Genres: []string{"Drama", "Mystery"}, From: "Studio"},
		Link:     "https://www.imdb.com/title/tt1",
		Rating:   7.4,
		Votes:    3200,
		Rank:     3,
		Language: "en",
		Streaming: &media.Streaming{
			Region:   "PT",
			Services: []media.StreamingService{{Name: "Netflix", LogoURL: "https://img/netflix.jpg"}},
			Link:     "https://tmdb/movie/1/watch?locale=PT",
		},
	}
	blocked := media.Recommendation{Title: media.Title{IMDbID: "tt2", Name: "Two"}, Language: "hi"}
	show := media.Recommendation{Title: media.Title{IMDbID: "tt3", Name: "Three"}, Cast: []string{"A", "B"}}
	save(t, s, media.Movie, media.StatusSent, rec)
	save(t, s, media.Movie, media.StatusBlocked, blocked)
	save(t, s, media.TVShow, media.StatusSent, show)

	known, err := s.Known(t.Context(), []string{"tt1", "tt2", "tt3"})
	if err != nil || len(known) != 3 {
		t.Errorf("Known = %v, %v, want every recommendation", known, err)
	}
	checkPending(t, s, 2)

	got, ok, err := s.Recommendation(t.Context(), "tt1")
	if err != nil || !ok {
		t.Fatalf("Recommendation(tt1) = %v, %v", ok, err)
	}
	want := media.SavedRecommendation{Recommendation: rec, Kind: media.Movie, Status: media.StatusSent, RecommendedAt: firstTime, UpdatedAt: firstTime}
	if !sameRecommendation(got, want) {
		t.Errorf("Recommendation(tt1) =\n%+v\nwant\n%+v", got, want)
	}
	if got, _, _ := s.Recommendation(t.Context(), "tt3"); got.Kind != media.TVShow || got.Genres == nil || len(got.Cast) != 2 {
		t.Errorf("Recommendation(tt3) = %+v, want a TV show with no genres and 2 cast members", got)
	}
	if got, _, _ := s.Recommendation(t.Context(), "tt2"); got.Streaming != nil {
		t.Errorf("Recommendation(tt2).Streaming = %+v, want unknown", got.Streaming)
	}
	if _, ok, err := s.Recommendation(t.Context(), "tt-unknown"); ok || err != nil {
		t.Errorf("Recommendation(tt-unknown) = %v, %v, want not found", ok, err)
	}

	// Only a recommendation awaiting a decision can be delayed.
	for _, tt := range []struct {
		id   string
		want bool
	}{
		{"tt2", false},
		{"tt-unknown", false},
		{"tt1", true},
		{"tt1", true},
	} {
		if got, err := s.Delay(t.Context(), tt.id); err != nil || got != tt.want {
			t.Errorf("Delay(%s) = %v, %v, want %v", tt.id, got, err, tt.want)
		}
	}
	checkDelayed(t, s, media.Movie, map[string]media.Delayed{"tt1": {Rating: 7.4, Votes: 3200, RecommendedAt: firstTime}})
	checkDelayed(t, s, media.TVShow, map[string]media.Delayed{})
	checkPending(t, s, 1)

	// Recommending a delayed title again replaces its recommendation, and
	// keeps how it stood before.
	secondTime := firstTime.Add(8 * 24 * time.Hour)
	s.now = func() time.Time { return secondTime }
	again := rec
	again.Votes = 6500
	again.Delayed = &media.Delayed{Rating: 7.4, Votes: 3200, RecommendedAt: firstTime}
	save(t, s, media.Movie, media.StatusSent, again)
	checkDelayed(t, s, media.Movie, map[string]media.Delayed{})
	got, _, _ = s.Recommendation(t.Context(), "tt1")
	want = media.SavedRecommendation{Recommendation: again, Kind: media.Movie, Status: media.StatusSent, RecommendedAt: secondTime, UpdatedAt: secondTime}
	if !sameRecommendation(got, want) {
		t.Errorf("recommended again =\n%+v\nwant\n%+v", got, want)
	}

	// Updating the streaming services changes nothing else.
	now := &media.Streaming{Region: "PT", Services: []media.StreamingService{{Name: "Max"}}, CheckedAt: secondTime.Add(time.Hour)}
	if ok, err := s.UpdateStreaming(t.Context(), "tt1", now); !ok || err != nil {
		t.Fatalf("UpdateStreaming = %v, %v, want true", ok, err)
	}
	again.Streaming = now
	got, _, _ = s.Recommendation(t.Context(), "tt1")
	if !sameRecommendation(got, media.SavedRecommendation{Recommendation: again, Kind: media.Movie, Status: media.StatusSent, RecommendedAt: secondTime, UpdatedAt: secondTime}) {
		t.Errorf("after UpdateStreaming =\n%+v", got)
	}
	if ok, err := s.UpdateStreaming(t.Context(), "tt-unknown", now); ok || err != nil {
		t.Errorf("UpdateStreaming of a title never recommended = %v, %v, want false", ok, err)
	}

	// The most recently recommended come first.
	all, err := s.Recommendations(t.Context())
	if err != nil {
		t.Fatalf("Recommendations: %v", err)
	}
	var ids []string
	for _, r := range all {
		ids = append(ids, r.IMDbID)
	}
	if !reflect.DeepEqual(ids, []string{"tt1", "tt2", "tt3"}) {
		t.Errorf("Recommendations = %v, want tt1 first", ids)
	}

	// A delayed or pending recommendation can be dismissed, but only once.
	if ok, err := s.Dismiss(t.Context(), "tt3"); !ok || err != nil {
		t.Errorf("Dismiss(tt3) = %v, %v, want true", ok, err)
	}
	if ok, err := s.Dismiss(t.Context(), "tt3"); ok || err != nil {
		t.Errorf("second Dismiss(tt3) = %v, %v, want false", ok, err)
	}

	// Once added, a title is no longer delayed, and cannot be.
	if _, err := s.Delay(t.Context(), "tt1"); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkAdded(t.Context(), "tt1", "http://radarr/movie/1"); err != nil {
		t.Fatalf("MarkAdded: %v", err)
	}
	checkDelayed(t, s, media.Movie, map[string]media.Delayed{})
	checkPending(t, s, 0)
	if got, _, _ := s.Recommendation(t.Context(), "tt1"); got.Status != media.StatusAdded || got.LibraryURL != "http://radarr/movie/1" {
		t.Errorf("added recommendation has status %q and library URL %q", got.Status, got.LibraryURL)
	}
	for _, f := range []func(context.Context, string) (bool, error){s.Delay, s.Dismiss} {
		if ok, err := f(t.Context(), "tt1"); ok || err != nil {
			t.Errorf("changing an added title = %v, %v, want false", ok, err)
		}
	}
	if err := s.MarkAdded(t.Context(), "tt-unknown", ""); err != nil {
		t.Errorf("MarkAdded of a title never recommended: %v", err)
	}
}

func TestOpenMigratesOlderDatabases(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pickarr.db")

	// A database of an earlier build, with known titles and a recommendations
	// table lacking columns.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`CREATE TABLE known_titles (imdb_id TEXT PRIMARY KEY, kind TEXT NOT NULL, created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP)`,
		`INSERT INTO known_titles (imdb_id, kind) VALUES ('tt1', 'movie')`,
		`CREATE TABLE recommendations (imdb_id TEXT PRIMARY KEY, status TEXT NOT NULL)`,
	} {
		if _, err := db.ExecContext(t.Context(), stmt); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if known, err := s.Known(t.Context(), []string{"tt1"}); err != nil || !known["tt1"] {
		t.Errorf("Known = %v, %v, want the titles known before kept", known, err)
	}
	save(t, s, media.Movie, media.StatusSent, media.Recommendation{Title: media.Title{IMDbID: "tt2"}})
	var version int
	if err := s.db.QueryRowContext(t.Context(), `PRAGMA user_version`).Scan(&version); err != nil || version != len(migrations) {
		t.Errorf("user_version = %d, %v, want %d", version, err, len(migrations))
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// Once up to date, reopening migrates nothing again.
	s, err = Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	checkPending(t, s, 1)
}

func save(t *testing.T, s *Store, kind media.Kind, status media.Status, recs ...media.Recommendation) {
	t.Helper()
	if err := s.SaveRecommendations(t.Context(), kind, status, recs); err != nil {
		t.Fatalf("SaveRecommendations: %v", err)
	}
}

func checkPending(t *testing.T, s *Store, want int) {
	t.Helper()
	if got, err := s.CountPending(t.Context()); err != nil || got != want {
		t.Errorf("CountPending = %d, %v, want %d", got, err, want)
	}
}

// sameRecommendation compares recommendations, with times compared as
// instants.
func sameRecommendation(a, b media.SavedRecommendation) bool {
	if !a.RecommendedAt.Equal(b.RecommendedAt) || !a.UpdatedAt.Equal(b.UpdatedAt) {
		return false
	}
	if (a.Delayed == nil) != (b.Delayed == nil) {
		return false
	}
	if a.Delayed != nil {
		if !a.Delayed.RecommendedAt.Equal(b.Delayed.RecommendedAt) || a.Delayed.Rating != b.Delayed.Rating || a.Delayed.Votes != b.Delayed.Votes {
			return false
		}
		a.Delayed, b.Delayed = nil, nil
	}
	a.RecommendedAt, a.UpdatedAt, b.RecommendedAt, b.UpdatedAt = time.Time{}, time.Time{}, time.Time{}, time.Time{}
	// Recorded lists are never nil.
	for _, r := range []*media.SavedRecommendation{&a, &b} {
		if r.Genres == nil {
			r.Genres = []string{}
		}
		if r.Cast == nil {
			r.Cast = []string{}
		}
	}
	return reflect.DeepEqual(a, b)
}

func checkDelayed(t *testing.T, s *Store, kind media.Kind, want map[string]media.Delayed) {
	t.Helper()
	got, err := s.Delayed(t.Context(), kind)
	if err != nil {
		t.Fatalf("Delayed: %v", err)
	}
	if len(got) != len(want) {
		t.Fatalf("Delayed = %v, want %v", got, want)
	}
	for id, w := range want {
		g := got[id]
		if g.Rating != w.Rating || g.Votes != w.Votes || !g.RecommendedAt.Equal(w.RecommendedAt) {
			t.Errorf("Delayed[%s] = %+v, want %+v", id, g, w)
		}
	}
}

func TestSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pickarr.db")
	s, err := Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if _, found, err := s.Settings(t.Context()); err != nil || found {
		t.Fatalf("Settings of a new database = found %v, %v, want none", found, err)
	}

	want := settings.Defaults()
	want.Radarr = settings.Library{URL: "http://radarr:7878", APIKey: "radarr-key", QualityProfile: "Ultra-HD"}
	if err := s.SaveSettings(t.Context(), want); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}
	want.Movies.MinVotes = 100
	want.RefreshTimes = []string{"07:00", "21:00"}
	if err := s.SaveSettings(t.Context(), want); err != nil {
		t.Fatalf("SaveSettings again: %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	// The settings survive reopening the database.
	s, err = Open(t.Context(), path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	got, found, err := s.Settings(t.Context())
	if err != nil || !found || !reflect.DeepEqual(got, want) {
		t.Errorf("Settings = %+v, %v, %v, want %+v", got, found, err, want)
	}

	// The database holds credentials.
	if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0o077 != 0 {
		t.Errorf("database mode = %v, %v, want it readable by its owner only", info.Mode(), err)
	}
}

func TestSettingsMissingFieldsTakeDefaults(t *testing.T) {
	s := openStore(t)
	// Settings saved by a version that had no TV show requirements nor tag.
	if _, err := s.db.ExecContext(t.Context(),
		`INSERT INTO settings (id, value, updated_at) VALUES (1, ?, ?)`,
		`{"movies":{"minYear":2024,"minVotes":10,"minRating":6,"delayVotes":5},"radarr":{"url":"http://radarr"}}`, time.Now(),
	); err != nil {
		t.Fatal(err)
	}

	got, _, err := s.Settings(t.Context())
	if err != nil {
		t.Fatalf("Settings: %v", err)
	}
	want := settings.Defaults()
	want.Movies = settings.Requirements{MinYear: 2024, MinVotes: 10, MinRating: 6, DelayVotes: 5}
	want.Radarr.URL = "http://radarr"
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Settings =\n%+v\nwant\n%+v", got, want)
	}
}
