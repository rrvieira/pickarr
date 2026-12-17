package tracker

import (
	"context"
	"errors"
	"log/slog"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/tmdb"
)

type fakePopular map[media.Kind][]media.Popular

func (f fakePopular) Popular(_ context.Context, kind media.Kind) ([]media.Popular, error) {
	return f[kind], nil
}

func (f fakePopular) Titles(context.Context, []string) ([]media.Popular, error) {
	return nil, errors.New("no titles out of the charts")
}

// fakeIMDb also knows titles out of the charts, and records the IDs it is
// asked for.
type fakeIMDb struct {
	fakePopular
	titles map[string]media.Popular
	asked  []string
}

func (f *fakeIMDb) Titles(_ context.Context, imdbIDs []string) ([]media.Popular, error) {
	f.asked = append(f.asked, imdbIDs...)
	var titles []media.Popular
	for _, id := range imdbIDs {
		titles = append(titles, f.titles[id])
	}
	return titles, nil
}

type fakeDetails map[string]tmdb.Details

func (f fakeDetails) Details(_ context.Context, imdbID string) (tmdb.Details, error) {
	d, ok := f[imdbID]
	if !ok {
		return tmdb.Details{}, tmdb.ErrNotFound
	}
	return d, nil
}

type fakeLibrary struct {
	titles  []media.Title
	catalog map[string]media.Title
	err     error
}

func (f *fakeLibrary) Titles(context.Context) ([]media.Title, error) {
	return f.titles, f.err
}

func (f *fakeLibrary) Lookup(_ context.Context, imdbID string) (media.Title, error) {
	t, ok := f.catalog[imdbID]
	if !ok {
		return media.Title{}, errors.New("not found")
	}
	return t, nil
}

type fakeStore struct {
	mu       sync.Mutex
	ids      map[string]media.Kind
	statuses map[string]media.Status
	delayed  map[string]media.Delayed
}

func newFakeStore() *fakeStore {
	return &fakeStore{ids: map[string]media.Kind{}, statuses: map[string]media.Status{}, delayed: map[string]media.Delayed{}}
}

func (f *fakeStore) Delayed(_ context.Context, kind media.Kind) (map[string]media.Delayed, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delayed := map[string]media.Delayed{}
	for id, d := range f.delayed {
		if f.ids[id] == kind {
			delayed[id] = d
		}
	}
	return delayed, nil
}

func (f *fakeStore) SaveRecommendations(_ context.Context, kind media.Kind, status media.Status, recs []media.Recommendation) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, r := range recs {
		f.ids[r.IMDbID] = kind
		f.statuses[r.IMDbID] = status
		delete(f.delayed, r.IMDbID)
	}
	return nil
}

// delay records a recommendation of a movie, delayed as d.
func (f *fakeStore) delay(id string, d media.Delayed) {
	f.delayKind(media.Movie, id, d)
}

// delayKind records a recommendation of a title of the given kind, delayed
// as d.
func (f *fakeStore) delayKind(kind media.Kind, id string, d media.Delayed) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids[id] = kind
	f.statuses[id] = media.StatusDelayed
	f.delayed[id] = d
}

func (f *fakeStore) CountPending(context.Context) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, s := range f.statuses {
		if s == media.StatusSent {
			n++
		}
	}
	return n, nil
}

func (f *fakeStore) status(id string) media.Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.statuses[id]
}

func (f *fakeStore) Add(_ context.Context, kind media.Kind, imdbIDs ...string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range imdbIDs {
		f.ids[id] = kind
	}
	return nil
}

func (f *fakeStore) Known(_ context.Context, imdbIDs []string) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	known := map[string]bool{}
	for _, id := range imdbIDs {
		if _, ok := f.ids[id]; ok {
			known[id] = true
		}
	}
	return known, nil
}

func (f *fakeStore) has(id string) bool {
	known, _ := f.Known(context.Background(), []string{id})
	return known[id]
}

type fakeNotifier struct {
	mu      sync.Mutex
	sent    map[media.Kind][]string
	calls   int
	pending int
	errors  map[media.Kind]error
	fail    error
}

func (f *fakeNotifier) NotifyRecommendations(_ context.Context, recs map[media.Kind][]media.Recommendation, pending int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return f.fail
	}
	f.calls++
	f.pending = pending
	if f.sent == nil {
		f.sent = map[media.Kind][]string{}
	}
	for kind, rs := range recs {
		for _, r := range rs {
			f.sent[kind] = append(f.sent[kind], r.IMDbID)
		}
	}
	return nil
}

func (f *fakeNotifier) NotifyError(_ context.Context, kind media.Kind, err error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errors == nil {
		f.errors = map[media.Kind]error{}
	}
	f.errors[kind] = err
	return nil
}

var requirements = media.Requirements{
	MinYear:           2021,
	MinVotes:          3000,
	MinRating:         6,
	LanguageBlacklist: []string{"hi"},
	DelayVotes:        3000,
	DelayPeriod:       7 * 24 * time.Hour,
}

func popular(id string, rank int) media.Popular {
	return media.Popular{IMDbID: id, Title: id, Year: 2024, Votes: 5000, Rating: 7.5, Rank: rank, Link: "https://imdb/" + id}
}

// newTracker returns a tracker of movies, and its Config, whose chart,
// library and catalog cover all the cases of the selection.
func newTracker(store *fakeStore, notifier Notifier) (*Tracker, Config) {
	old := popular("tt-old", 1)
	old.Year = 2001
	unpopular := popular("tt-few-votes", 2)
	unpopular.Votes = 10

	chart := []media.Popular{
		old,
		unpopular,
		popular("tt-in-library", 3),
		popular("tt-already-recommended", 4),
		popular("tt-hindi", 5),
		popular("tt-no-details", 6),
		popular("tt-good-1", 7),
		popular("tt-good-2", 8),
	}

	tr := &Tracker{
		Popular: fakePopular{media.Movie: chart},
		Store:   store,
		Logger:  slog.New(slog.DiscardHandler),
	}
	return tr, Config{
		Details: fakeDetails{
			"tt-hindi":  {Language: "hi"},
			"tt-good-1": {Language: "en", Cast: []string{"Lead"}, Streaming: &media.Streaming{Region: "PT", Services: []media.StreamingService{{Name: "Netflix"}}}},
			"tt-good-2": {Language: "ko"},
		},
		Notifier: notifier,
		Categories: []Category{{
			Kind: media.Movie,
			Library: &fakeLibrary{
				titles: []media.Title{{IMDbID: "tt-in-library"}},
				catalog: map[string]media.Title{
					"tt-hindi":      {Name: "Hindi"},
					"tt-no-details": {Name: "No details"},
					"tt-good-1":     {Name: "Good 1", Overview: "First."},
					"tt-good-2":     {Name: "Good 2"},
				},
			},
			Requirements: requirements,
		}},
		Schedule: Schedule{9 * time.Hour},
	}
}

func TestRunOnce(t *testing.T) {
	store := newFakeStore()
	if err := store.Add(t.Context(), media.Movie, "tt-already-recommended"); err != nil {
		t.Fatal(err)
	}
	undecided := []media.Recommendation{{Title: media.Title{IMDbID: "tt-undecided"}}}
	if err := store.SaveRecommendations(t.Context(), media.Movie, media.StatusSent, undecided); err != nil {
		t.Fatal(err)
	}
	notifier := &fakeNotifier{}
	tr, cfg := newTracker(store, notifier)

	if s := tr.runOnce(t.Context(), cfg); s.Err != nil {
		t.Fatalf("runOnce failed: %v", s.Err)
	}

	if got, want := notifier.sent[media.Movie], []string{"tt-good-1", "tt-good-2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("sent %v, want %v", got, want)
	}
	if notifier.pending != 3 {
		t.Errorf("pending = %d, want the 2 new recommendations and the undecided one", notifier.pending)
	}

	for _, id := range []string{"tt-in-library", "tt-already-recommended", "tt-hindi", "tt-good-1", "tt-good-2"} {
		if !store.has(id) {
			t.Errorf("%s is not recorded", id)
		}
	}
	for _, id := range []string{"tt-old", "tt-few-votes", "tt-no-details"} {
		if store.has(id) {
			t.Errorf("%s is recorded, so it will never be recommended", id)
		}
	}
	for id, want := range map[string]media.Status{"tt-good-1": media.StatusSent, "tt-good-2": media.StatusSent, "tt-hindi": media.StatusBlocked} {
		if got := store.status(id); got != want {
			t.Errorf("%s recorded as %q, want %q", id, got, want)
		}
	}

	// A second run finds nothing new, and sends nothing.
	if s := tr.runOnce(t.Context(), cfg); s.Err != nil {
		t.Fatalf("second runOnce failed: %v", s.Err)
	}
	if notifier.calls != 1 {
		t.Errorf("notified %d times, want once", notifier.calls)
	}
}

func TestRunOnceSendsOneSummary(t *testing.T) {
	notifier := &fakeNotifier{}
	tr, cfg := newTracker(newFakeStore(), notifier)
	cfg.Categories = append(cfg.Categories, Category{
		Kind:         media.TVShow,
		Library:      &fakeLibrary{catalog: map[string]media.Title{"tt-show": {Name: "Show"}}},
		Requirements: requirements,
	})
	tr.Popular = fakePopular{
		media.Movie:  tr.Popular.(fakePopular)[media.Movie],
		media.TVShow: {popular("tt-show", 1)},
	}
	cfg.Details.(fakeDetails)["tt-show"] = tmdb.Details{Language: "en"}

	if s := tr.runOnce(t.Context(), cfg); s.Err != nil {
		t.Fatalf("runOnce failed: %v", s.Err)
	}
	if notifier.calls != 1 {
		t.Errorf("notified %d times, want once for both kinds", notifier.calls)
	}
	want := map[media.Kind][]string{media.Movie: {"tt-good-1", "tt-good-2"}, media.TVShow: {"tt-show"}}
	if !reflect.DeepEqual(notifier.sent, want) {
		t.Errorf("sent %v, want %v", notifier.sent, want)
	}
}

func TestRunOnceBuildsRecommendations(t *testing.T) {
	notifier := &recordingNotifier{}
	tr, cfg := newTracker(newFakeStore(), notifier)

	tr.runOnce(t.Context(), cfg)

	want := media.Recommendation{
		Title:     media.Title{IMDbID: "tt-good-1", Name: "Good 1", Overview: "First."},
		Link:      "https://imdb/tt-good-1",
		Rating:    7.5,
		Votes:     5000,
		Rank:      7,
		Language:  "en",
		Cast:      []string{"Lead"},
		Streaming: &media.Streaming{Region: "PT", Services: []media.StreamingService{{Name: "Netflix"}}},
	}
	if len(notifier.recs) == 0 || !reflect.DeepEqual(notifier.recs[0], want) {
		t.Errorf("first recommendation =\n%+v\nwant\n%+v", notifier.recs, want)
	}
}

type recordingNotifier struct {
	fakeNotifier
	recs []media.Recommendation
}

func (r *recordingNotifier) NotifyRecommendations(_ context.Context, recs map[media.Kind][]media.Recommendation, _ int) error {
	r.recs = recs[media.Movie]
	return nil
}

func TestRunOnceKeepsUnsentRecommendations(t *testing.T) {
	store := newFakeStore()
	notifier := &fakeNotifier{fail: errors.New("telegram is down")}
	tr, cfg := newTracker(store, notifier)

	if tr.runOnce(t.Context(), cfg).Err == nil {
		t.Fatal("runOnce succeeded although sending failed")
	}
	if !errors.Is(notifier.errors[media.Movie], notifier.fail) {
		t.Errorf("notified error = %v, want %v", notifier.errors[media.Movie], notifier.fail)
	}
	for _, id := range []string{"tt-good-1", "tt-good-2"} {
		if store.has(id) {
			t.Errorf("%s is recorded although it was not sent", id)
		}
	}

	// Once sending works again, the recommendations are sent.
	notifier.fail = nil
	if s := tr.runOnce(t.Context(), cfg); s.Err != nil {
		t.Fatalf("runOnce failed: %v", s.Err)
	}
	if got := notifier.sent[media.Movie]; !slices.Equal(got, []string{"tt-good-1", "tt-good-2"}) {
		t.Errorf("sent %v after recovering", got)
	}
}

func TestRunOnceRecommendsDueDelayedTitles(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	lastWeek := now.Add(-8 * 24 * time.Hour)

	entry := func(id string, votes int, rating float64) media.Popular {
		p := popular(id, 1)
		p.Votes, p.Rating = votes, rating
		return p
	}
	chart := []media.Popular{
		entry("tt-due", 8000, 7.5),
		entry("tt-few-new-votes", 7999, 7.5),
		entry("tt-too-recent", 8000, 7.5),
		entry("tt-in-library", 8000, 7.5),
		entry("tt-rating-dropped", 8000, 5),
	}

	store := newFakeStore()
	for _, id := range []string{"tt-due", "tt-few-new-votes", "tt-in-library", "tt-rating-dropped"} {
		store.delay(id, media.Delayed{Rating: 7.8, Votes: 5000, RecommendedAt: lastWeek})
	}
	store.delay("tt-too-recent", media.Delayed{Rating: 7.8, Votes: 5000, RecommendedAt: now.Add(-6 * 24 * time.Hour)})

	catalog := map[string]media.Title{}
	details := fakeDetails{}
	for _, p := range chart {
		catalog[p.IMDbID] = media.Title{Name: p.IMDbID}
		details[p.IMDbID] = tmdb.Details{Language: "en"}
	}
	notifier := &recordingNotifier{}
	tr := &Tracker{
		Popular: fakePopular{media.Movie: chart},
		Store:   store,
		Logger:  slog.New(slog.DiscardHandler),
		now:     func() time.Time { return now },
	}
	cfg := Config{
		Details:  details,
		Notifier: notifier,
		Categories: []Category{{
			Kind:         media.Movie,
			Library:      &fakeLibrary{titles: []media.Title{{IMDbID: "tt-in-library"}}, catalog: catalog},
			Requirements: requirements,
		}},
	}

	if s := tr.runOnce(t.Context(), cfg); s.Err != nil {
		t.Fatalf("runOnce failed: %v", s.Err)
	}

	if len(notifier.recs) != 1 || notifier.recs[0].IMDbID != "tt-due" {
		t.Fatalf("recommended %+v, want only tt-due", notifier.recs)
	}
	want := &media.Delayed{Rating: 7.8, Votes: 5000, RecommendedAt: lastWeek}
	if got := notifier.recs[0].Delayed; !reflect.DeepEqual(got, want) {
		t.Errorf("Delayed = %+v, want %+v", got, want)
	}
	if got := store.status("tt-due"); got != media.StatusSent {
		t.Errorf("tt-due recorded as %q, want %q", got, media.StatusSent)
	}
	for _, id := range []string{"tt-few-new-votes", "tt-too-recent", "tt-in-library", "tt-rating-dropped"} {
		if got := store.status(id); got != media.StatusDelayed {
			t.Errorf("%s recorded as %q, want it still delayed", id, got)
		}
	}
}

func TestRunOnceRecommendsDueDelayedTitlesOutOfTheChart(t *testing.T) {
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	lastWeek := media.Delayed{Rating: 7.8, Votes: 5000, RecommendedAt: now.Add(-8 * 24 * time.Hour)}

	out := func(id string, votes int) media.Popular {
		p := popular(id, 0)
		p.Votes = votes
		return p
	}
	imdb := &fakeIMDb{
		fakePopular: fakePopular{media.Movie: {popular("tt-in-chart", 1)}},
		titles: map[string]media.Popular{
			"tt-gone-due":       out("tt-gone-due", 8000),
			"tt-gone-few-votes": out("tt-gone-few-votes", 7999),
		},
	}
	store := newFakeStore()
	for _, id := range []string{"tt-in-chart", "tt-gone-due", "tt-gone-few-votes"} {
		store.delay(id, lastWeek)
	}
	store.delayKind(media.TVShow, "tt-gone-show", lastWeek)

	notifier := &recordingNotifier{}
	tr := &Tracker{
		Popular: imdb,
		Store:   store,
		Logger:  slog.New(slog.DiscardHandler),
		now:     func() time.Time { return now },
	}
	cfg := Config{
		Details:  fakeDetails{"tt-gone-due": {Language: "en"}},
		Notifier: notifier,
		Categories: []Category{{
			Kind:         media.Movie,
			Library:      &fakeLibrary{catalog: map[string]media.Title{"tt-gone-due": {Name: "Gone"}}},
			Requirements: requirements,
		}},
	}

	if s := tr.runOnce(t.Context(), cfg); s.Err != nil {
		t.Fatalf("runOnce failed: %v", s.Err)
	}

	// Only the delayed movies out of the chart are looked up.
	if want := []string{"tt-gone-due", "tt-gone-few-votes"}; !slices.Equal(imdb.asked, want) {
		t.Errorf("looked up %v, want %v", imdb.asked, want)
	}
	if len(notifier.recs) != 1 || notifier.recs[0].IMDbID != "tt-gone-due" {
		t.Fatalf("recommended %+v, want only tt-gone-due", notifier.recs)
	}
	if r := notifier.recs[0]; r.Rank != 0 || r.Votes != 8000 || !reflect.DeepEqual(r.Delayed, &lastWeek) {
		t.Errorf("recommended %+v, want it out of the chart, with 8000 votes, delayed as %+v", r, lastWeek)
	}
	if got := store.status("tt-gone-few-votes"); got != media.StatusDelayed {
		t.Errorf("tt-gone-few-votes recorded as %q, want it still delayed", got)
	}

	// A failed lookup fails the run, to be retried.
	tr.Popular = imdb.fakePopular
	store.delay("tt-gone-again", lastWeek)
	if s := tr.runOnce(t.Context(), cfg); s.Err == nil {
		t.Error("runOnce succeeded, want the lookup's failure")
	}
}

func TestRunOnceCategoriesAreIndependent(t *testing.T) {
	store := newFakeStore()
	notifier := &fakeNotifier{}
	tr, cfg := newTracker(store, notifier)

	sonarrErr := errors.New("sonarr is down")
	cfg.Categories = append(cfg.Categories, Category{
		Kind:         media.TVShow,
		Library:      &fakeLibrary{err: sonarrErr},
		Requirements: requirements,
	})
	tr.Popular = fakePopular{
		media.Movie:  tr.Popular.(fakePopular)[media.Movie],
		media.TVShow: {popular("tt-show", 1)},
	}

	if tr.runOnce(t.Context(), cfg).Err == nil {
		t.Fatal("runOnce succeeded although a category failed")
	}
	if !errors.Is(notifier.errors[media.TVShow], sonarrErr) {
		t.Errorf("notified TV error = %v, want %v", notifier.errors[media.TVShow], sonarrErr)
	}
	if _, ok := notifier.errors[media.Movie]; ok {
		t.Errorf("notified a movie error: %v", notifier.errors[media.Movie])
	}
	if len(notifier.sent[media.Movie]) != 2 {
		t.Errorf("movies sent = %v, want them sent despite the TV failure", notifier.sent[media.Movie])
	}
}

// countingPopular counts the runs of a tracker with a single category.
type countingPopular struct {
	PopularSource
	mu sync.Mutex
	n  int
}

func (c *countingPopular) Popular(ctx context.Context, kind media.Kind) ([]media.Popular, error) {
	c.mu.Lock()
	c.n++
	c.mu.Unlock()
	return c.PopularSource.Popular(ctx, kind)
}

func (c *countingPopular) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// startRun runs tr in the background, counting its runs. The returned
// function stops it and returns what Run returned.
func startRun(t *testing.T, tr *Tracker) (*countingPopular, func() error) {
	t.Helper()
	runs := &countingPopular{PopularSource: tr.Popular}
	tr.Popular = runs

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- tr.Run(ctx) }()
	return runs, func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(5 * time.Second):
			t.Fatal("Run did not return after its context was canceled")
			return nil
		}
	}
}

func waitForRuns(t *testing.T, runs *countingPopular, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for runs.count() < n {
		if time.Now().After(deadline) {
			t.Fatalf("got %d runs, want %d", runs.count(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

// eight is when the tests that run the tracker take it to be: an hour
// before the nine o'clock newTracker schedules.
var eight = time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)

// atEight makes tr take it to be eight o'clock, and retry right away.
func atEight(tr *Tracker) {
	tr.RetryInterval = time.Millisecond
	tr.now = func() time.Time { return eight }
}

func TestRunWaitsForSchedule(t *testing.T) {
	tr, cfg := newTracker(newFakeStore(), &fakeNotifier{})
	atEight(tr)
	tr.Configure(cfg)
	runs, stop := startRun(t, tr)

	waitForRuns(t, runs, 1)
	time.Sleep(50 * time.Millisecond)
	if n := runs.count(); n != 1 {
		t.Errorf("ran %d times before the scheduled time, want once", n)
	}
	if want := eight.Add(time.Hour); !tr.Status().Next.Equal(want) {
		t.Errorf("Status().Next = %v, want %v", tr.Status().Next, want)
	}
	if err := stop(); !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v, want context.Canceled", err)
	}
}

func TestRunRetriesSoonerAfterFailure(t *testing.T) {
	tr, cfg := newTracker(newFakeStore(), &fakeNotifier{fail: errors.New("telegram is down")})
	atEight(tr)
	tr.Configure(cfg)
	runs, stop := startRun(t, tr)

	waitForRuns(t, runs, 3)
	if err := stop(); !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v, want context.Canceled", err)
	}
}

func TestRunWaitsForConfig(t *testing.T) {
	tr, cfg := newTracker(newFakeStore(), &fakeNotifier{})
	atEight(tr)
	runs, stop := startRun(t, tr)
	defer stop()

	time.Sleep(50 * time.Millisecond)
	if n := runs.count(); n != 0 {
		t.Errorf("ran %d times before being configured", n)
	}
	if s := tr.Status(); s.Configured || !s.Next.IsZero() {
		t.Errorf("Status() = %+v before being configured, want it unconfigured, with no next run", s)
	}
	if _, err := tr.Refresh(t.Context()); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("Refresh before being configured = %v, want ErrNotConfigured", err)
	}

	// The first Config starts a run right away.
	tr.Configure(cfg)
	waitForRuns(t, runs, 1)
	if !tr.Status().Configured {
		t.Error("Status().Configured = false once configured")
	}
}

func TestConfigureReschedules(t *testing.T) {
	tr, cfg := newTracker(newFakeStore(), &fakeNotifier{})
	atEight(tr)
	tr.Configure(cfg)
	runs, stop := startRun(t, tr)
	defer stop()
	waitForRuns(t, runs, 1)

	cfg.Schedule = Schedule{8*time.Hour + 30*time.Minute, 9 * time.Hour}
	tr.Configure(cfg)
	want := eight.Add(30 * time.Minute)
	deadline := time.Now().Add(5 * time.Second)
	for !tr.Status().Next.Equal(want) {
		if time.Now().After(deadline) {
			t.Fatalf("Status().Next = %v after the schedule changed, want %v", tr.Status().Next, want)
		}
		time.Sleep(time.Millisecond)
	}
	if n := runs.count(); n != 1 {
		t.Errorf("ran %d times, want changing the schedule not to run", n)
	}
}

// gatedPopular holds every chart request until gate is closed.
type gatedPopular struct {
	PopularSource
	gate  chan struct{}
	mu    sync.Mutex
	calls int
}

func (g *gatedPopular) Popular(ctx context.Context, kind media.Kind) ([]media.Popular, error) {
	g.mu.Lock()
	g.calls++
	g.mu.Unlock()
	<-g.gate
	return g.PopularSource.Popular(ctx, kind)
}

func (g *gatedPopular) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.calls
}

func TestRefresh(t *testing.T) {
	tr, cfg := newTracker(newFakeStore(), &fakeNotifier{})
	atEight(tr)
	tr.Configure(cfg)
	if _, err := tr.Refresh(t.Context()); !errors.Is(err, ErrNotRunning) {
		t.Errorf("Refresh before Run = %v, want ErrNotRunning", err)
	}

	charts := &gatedPopular{PopularSource: tr.Popular, gate: make(chan struct{})}
	tr.Popular = charts
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- tr.Run(ctx) }()

	deadline := time.Now().Add(5 * time.Second)
	for charts.count() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the first run did not start")
		}
		time.Sleep(time.Millisecond)
	}
	if !tr.Status().Running {
		t.Error("Status().Running = false during the first run")
	}

	// Refreshes during a run wait for it, rather than starting another.
	results := make(chan RunStatus, 2)
	for range 2 {
		go func() {
			s, err := tr.Refresh(t.Context())
			if err != nil {
				t.Errorf("Refresh: %v", err)
			}
			results <- s
		}()
	}
	time.Sleep(50 * time.Millisecond)
	close(charts.gate)
	for range 2 {
		if s := <-results; s.New != 2 || s.Err != nil {
			t.Errorf("Refresh during the first run = %+v, want its 2 recommendations", s)
		}
	}
	if n := charts.count(); n != 1 {
		t.Errorf("ran %d times, want the refreshes to share the first run", n)
	}

	// Once idle, a refresh runs again.
	s, err := tr.Refresh(t.Context())
	if err != nil || s.New != 0 || s.Err != nil {
		t.Errorf("Refresh = %+v, %v, want a run that finds nothing new", s, err)
	}
	if n := charts.count(); n != 2 {
		t.Errorf("ran %d times, want twice", n)
	}
	status := tr.Status()
	if status.Running || status.Last == nil || status.Last.New != 0 || !status.Next.Equal(eight.Add(time.Hour)) {
		t.Errorf("Status() = %+v, want idle after a run that found nothing new, with the next run at nine", status)
	}

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Run = %v, want context.Canceled", err)
	}
	if _, err := tr.Refresh(t.Context()); !errors.Is(err, ErrNotRunning) {
		t.Errorf("Refresh after Run = %v, want ErrNotRunning", err)
	}
}

func TestScheduleNext(t *testing.T) {
	lisbon, err := time.LoadLocation("Europe/Lisbon")
	if err != nil {
		t.Skipf("no time zone database: %v", err)
	}
	s := Schedule{9 * time.Hour, 21*time.Hour + 30*time.Minute}
	at := func(day, hour, min int) time.Time { return time.Date(2026, 3, day, hour, min, 0, 0, lisbon) }

	tests := []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{"before the first", at(10, 7, 0), at(10, 9, 0)},
		{"between", at(10, 9, 0), at(10, 21, 30)},
		{"after the last", at(10, 22, 0), at(11, 9, 0)},
		// Clocks go forward on 29 March: 9:00 is 23 hours after 10:00.
		{"across a clock change", at(28, 22, 0), at(29, 9, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := s.Next(tt.now); !got.Equal(tt.want) {
				t.Errorf("Next(%v) = %v, want %v", tt.now, got, tt.want)
			}
		})
	}
}
