// Package tracker periodically turns the popularity charts into
// recommendations: it picks the popular titles that meet the requirements and
// were never seen before, or whose delayed recommendation is due, enriches
// them and sends them.
package tracker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/tmdb"
)

// lookupConcurrency bounds how many titles are enriched at the same time.
const lookupConcurrency = 8

// PopularSource provides popularity charts.
type PopularSource interface {
	Popular(ctx context.Context, kind media.Kind) ([]media.Popular, error)
}

// DetailsSource provides the original language and cast of titles.
type DetailsSource interface {
	Details(ctx context.Context, imdbID string) (tmdb.Details, error)
}

// Library is a Radarr or Sonarr instance.
type Library interface {
	// Titles returns the titles in the library.
	Titles(ctx context.Context) ([]media.Title, error)
	// Lookup describes a title, whether it is in the library or not.
	Lookup(ctx context.Context, imdbID string) (media.Title, error)
}

// Store remembers titles that must not be recommended again, unless their
// recommendation was delayed.
type Store interface {
	Add(ctx context.Context, kind media.Kind, imdbIDs ...string) error
	Known(ctx context.Context, imdbIDs []string) (map[string]bool, error)
	Delayed(ctx context.Context, imdbIDs []string) (map[string]media.Delayed, error)
	SaveRecommendations(ctx context.Context, kind media.Kind, status media.Status, recs []media.Recommendation) error
	CountPending(ctx context.Context) (int, error)
}

// Notifier delivers recommendations and failures.
type Notifier interface {
	// NotifyRecommendations announces the new recommendations of each kind,
	// and how many recommendations, these included, await a decision.
	NotifyRecommendations(ctx context.Context, recs map[media.Kind][]media.Recommendation, pending int) error
	NotifyError(ctx context.Context, kind media.Kind, err error) error
}

// Category is a kind of media to track, along with the library it goes to
// and what makes a title worth recommending.
type Category struct {
	Kind         media.Kind
	Library      Library
	Requirements media.Requirements
}

// Schedule holds the times of day at which to run, as offsets from midnight,
// in increasing order.
type Schedule []time.Duration

// Next returns the first scheduled time after t, in t's location.
func (s Schedule) Next(t time.Time) time.Time {
	y, m, d := t.Date()
	// Two days ahead at most, as a day without one of the times may come
	// first when clocks change.
	for day := range 3 {
		for _, at := range s {
			// Built from the wall clock reading, rather than by adding to
			// midnight, so that it holds across clock changes.
			h, min := int(at/time.Hour), int(at%time.Hour/time.Minute)
			next := time.Date(y, m, d+day, h, min, 0, 0, t.Location())
			if next.After(t) {
				return next
			}
		}
	}
	return time.Time{}
}

// Tracker recommends popular titles. Its exported fields must be set before
// calling Run, and not changed afterwards.
type Tracker struct {
	Popular    PopularSource
	Details    DetailsSource
	Store      Store
	Notifier   Notifier
	Categories []Category

	// Schedule tells when to run, besides on start and when refreshed.
	Schedule Schedule
	// RetryInterval is how soon to run again after a run that failed, when
	// that comes before the next scheduled run.
	RetryInterval time.Duration

	Logger *slog.Logger

	// now returns the current time, which is time.Now when nil.
	now func() time.Time

	mu sync.Mutex
	// ctx is the context of Run, which every run gets.
	ctx     context.Context
	current *run
	last    *RunStatus
	next    time.Time
}

// RunStatus tells how a run went.
type RunStatus struct {
	StartedAt, EndedAt time.Time
	// New counts the recommendations sent.
	New int
	// Err tells what failed, if anything did.
	Err error
}

// Status tells what the tracker is up to.
type Status struct {
	Running bool
	// Last is the latest run that ended, if any.
	Last *RunStatus
	// Next is when the next scheduled run starts.
	Next time.Time
}

// ErrNotRunning is returned by Refresh when Run is not running.
var ErrNotRunning = errors.New("tracker: not running")

type run struct {
	done   chan struct{}
	status RunStatus
}

// Run runs the tracker on start, then at the scheduled times, or sooner after
// a failure, until ctx is done. It returns ctx.Err().
func (t *Tracker) Run(ctx context.Context) error {
	t.mu.Lock()
	t.ctx = ctx
	t.mu.Unlock()

	for {
		r := t.start()
		<-r.done
		if ctx.Err() != nil {
			return ctx.Err()
		}

		now := t.clock()
		next := t.Schedule.Next(now)
		if r.status.Err != nil {
			if retry := now.Add(t.RetryInterval); retry.Before(next) {
				next = retry
			}
		}
		t.mu.Lock()
		t.next = next
		t.mu.Unlock()
		t.Logger.Info("next run scheduled", "at", next)

		timer := time.NewTimer(next.Sub(now))
		select {
		case <-ctx.Done():
			timer.Stop()
			// A refresh may be running: let it end before what it uses is
			// torn down.
			t.wait()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

// Refresh runs the tracker now, unless it is running already, and waits for
// that run to end. ctx bounds only the wait: the run goes on regardless.
func (t *Tracker) Refresh(ctx context.Context) (RunStatus, error) {
	t.mu.Lock()
	running := t.ctx != nil && t.ctx.Err() == nil
	t.mu.Unlock()
	if !running {
		return RunStatus{}, ErrNotRunning
	}

	r := t.start()
	select {
	case <-r.done:
		return r.status, nil
	case <-ctx.Done():
		return RunStatus{}, ctx.Err()
	}
}

// Status returns what the tracker is up to.
func (t *Tracker) Status() Status {
	t.mu.Lock()
	defer t.mu.Unlock()
	return Status{Running: t.current != nil, Last: t.last, Next: t.next}
}

// start returns the run in progress, starting one if there is none, so that
// runs never overlap.
func (t *Tracker) start() *run {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.current != nil {
		return t.current
	}

	r := &run{done: make(chan struct{})}
	t.current = r
	ctx := t.ctx
	go func() {
		r.status = t.runOnce(ctx)
		t.mu.Lock()
		t.current, t.last = nil, &r.status
		t.mu.Unlock()
		close(r.done)
	}()
	return r
}

// wait waits for the run in progress, if any, to end.
func (t *Tracker) wait() {
	t.mu.Lock()
	r := t.current
	t.mu.Unlock()
	if r != nil {
		<-r.done
	}
}

// runOnce tracks every category concurrently, then announces the new
// recommendations of all of them at once. Failures are logged and notified.
func (t *Tracker) runOnce(ctx context.Context) RunStatus {
	status := RunStatus{StartedAt: t.clock()}
	results := make([]struct {
		recs []media.Recommendation
		err  error
	}, len(t.Categories))
	var wg sync.WaitGroup
	for i, c := range t.Categories {
		wg.Go(func() { results[i].recs, results[i].err = t.track(ctx, c) })
	}
	wg.Wait()

	var errs []error
	recs := make(map[media.Kind][]media.Recommendation)
	var kinds []media.Kind
	for i, r := range results {
		kind := t.Categories[i].Kind
		if r.err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", kind, r.err))
			t.fail(ctx, kind, r.err)
			continue
		}
		if len(r.recs) > 0 {
			recs[kind] = r.recs
			kinds = append(kinds, kind)
		}
	}

	if len(recs) > 0 {
		if err := t.send(ctx, recs); err != nil {
			errs = append(errs, fmt.Errorf("sending recommendations: %w", err))
			for _, kind := range kinds {
				t.fail(ctx, kind, err)
			}
		} else {
			for _, rs := range recs {
				status.New += len(rs)
			}
		}
	}

	status.Err = errors.Join(errs...)
	status.EndedAt = t.clock()
	return status
}

// fail logs and notifies that tracking kind failed with err.
func (t *Tracker) fail(ctx context.Context, kind media.Kind, err error) {
	if ctx.Err() != nil {
		// Shutting down: the error is most likely the cancellation.
		return
	}
	t.Logger.Error("tracking failed", "kind", kind, "error", err)
	if err := t.Notifier.NotifyError(ctx, kind, err); err != nil {
		t.Logger.Error("notifying failure", "kind", kind, "error", err)
	}
}

// send announces recs, then records them as awaiting a decision. Recording
// only once sent means that when sending fails they are sent again next run,
// possibly twice, rather than never.
func (t *Tracker) send(ctx context.Context, recs map[media.Kind][]media.Recommendation) error {
	pending, err := t.Store.CountPending(ctx)
	if err != nil {
		return err
	}
	// The new recommendations are not recorded yet, nor pending if delayed.
	for _, rs := range recs {
		pending += len(rs)
	}

	if err := t.Notifier.NotifyRecommendations(ctx, recs, pending); err != nil {
		return err
	}
	for kind, rs := range recs {
		if err := t.Store.SaveRecommendations(ctx, kind, media.StatusSent, rs); err != nil {
			return err
		}
	}
	return nil
}

// track returns the recommendations of c to send. It records right away
// those in a blacklisted language, which are never sent.
func (t *Tracker) track(ctx context.Context, c Category) ([]media.Recommendation, error) {
	popular, err := t.Popular.Popular(ctx, c.Kind)
	if err != nil {
		return nil, err
	}

	// Titles in the library are recorded so that they are not recommended
	// even after being removed from it.
	library, err := c.Library.Titles(ctx)
	if err != nil {
		return nil, err
	}
	libraryIDs := imdbIDs(library, func(m media.Title) string { return m.IMDbID })
	if err := t.Store.Add(ctx, c.Kind, libraryIDs...); err != nil {
		return nil, err
	}
	inLibrary := make(map[string]bool, len(libraryIDs))
	for _, id := range libraryIDs {
		inLibrary[id] = true
	}

	popularIDs := imdbIDs(popular, func(p media.Popular) string { return p.IMDbID })
	known, err := t.Store.Known(ctx, popularIDs)
	if err != nil {
		return nil, err
	}
	delayed, err := t.Store.Delayed(ctx, popularIDs)
	if err != nil {
		return nil, err
	}

	now := t.clock()
	var candidates []media.Popular
	for _, p := range popular {
		d, isDelayed := delayed[p.IMDbID]
		switch {
		case !c.Requirements.Match(p), inLibrary[p.IMDbID]:
			continue
		case isDelayed:
			// Delayed titles are known, but come back once due.
			if !c.Requirements.Due(d, p, now) {
				continue
			}
		case known[p.IMDbID]:
			continue
		}
		t.Logger.Debug("candidate", "kind", c.Kind, "imdb_id", p.IMDbID, "title", p.Title, "rank", p.Rank, "delayed", isDelayed)
		candidates = append(candidates, p)
	}

	recs := t.enrich(ctx, c.Library, candidates)
	var wanted, blocked []media.Recommendation
	for _, r := range recs {
		if d, ok := delayed[r.IMDbID]; ok {
			r.Delayed = &d
		}
		if c.Requirements.Blocks(r.Language) {
			t.Logger.Debug("blacklisted language", "kind", c.Kind, "imdb_id", r.IMDbID, "language", r.Language)
			blocked = append(blocked, r)
			continue
		}
		wanted = append(wanted, r)
	}
	t.Logger.Info("tracked popular titles", "kind", c.Kind, "popular", len(popular), "candidates", len(candidates), "recommended", len(wanted))

	// Titles in a blacklisted language are recorded so that they are not
	// looked up again.
	if err := t.Store.SaveRecommendations(ctx, c.Kind, media.StatusBlocked, blocked); err != nil {
		return nil, err
	}
	return wanted, nil
}

func (t *Tracker) clock() time.Time {
	if t.now != nil {
		return t.now()
	}
	return time.Now()
}

// enrich turns candidates into recommendations, in the same order. Candidates
// that cannot be enriched are left out, to be tried again next run.
func (t *Tracker) enrich(ctx context.Context, lib Library, candidates []media.Popular) []media.Recommendation {
	results := make([]struct {
		rec media.Recommendation
		ok  bool
	}, len(candidates))

	sem := make(chan struct{}, lookupConcurrency)
	var wg sync.WaitGroup
	for i, p := range candidates {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			rec, err := t.recommendation(ctx, lib, p)
			if err != nil {
				t.Logger.Warn("skipping title", "imdb_id", p.IMDbID, "title", p.Title, "error", err)
				return
			}
			results[i].rec, results[i].ok = rec, true
		})
	}
	wg.Wait()

	recs := make([]media.Recommendation, 0, len(results))
	for _, r := range results {
		if r.ok {
			recs = append(recs, r.rec)
		}
	}
	return recs
}

func (t *Tracker) recommendation(ctx context.Context, lib Library, p media.Popular) (media.Recommendation, error) {
	details, err := t.Details.Details(ctx, p.IMDbID)
	if err != nil {
		return media.Recommendation{}, err
	}
	title, err := lib.Lookup(ctx, p.IMDbID)
	if err != nil {
		return media.Recommendation{}, err
	}
	title.IMDbID = p.IMDbID

	return media.Recommendation{
		Title:     title,
		Link:      p.Link,
		Rating:    p.Rating,
		Votes:     p.Votes,
		Rank:      p.Rank,
		Language:  details.Language,
		Cast:      details.Cast,
		Streaming: details.Streaming,
	}, nil
}

func imdbIDs[T any](items []T, id func(T) string) []string {
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = id(it)
	}
	return ids
}
