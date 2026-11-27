package main

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/rrvieira/pickarr/internal/config"
	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/servarr"
	"github.com/rrvieira/pickarr/internal/settings"
	"github.com/rrvieira/pickarr/internal/store"
	"github.com/rrvieira/pickarr/internal/telegram"
	"github.com/rrvieira/pickarr/internal/tmdb"
	"github.com/rrvieira/pickarr/internal/tracker"
	"github.com/rrvieira/pickarr/internal/tvdb"
)

var errNotSetUp = errors.New("pickarr isn't set up yet: finish its settings first")

// live keeps the settings, and the clients that depend on them, which it
// builds again, and gives the tracker, whenever the settings change.
type live struct {
	store   *store.Store
	tracker *tracker.Tracker
	http    *http.Client
	logger  *slog.Logger

	// mu serializes the changes of the settings.
	mu       sync.Mutex
	settings settings.Settings
	// clients is nil until the settings are complete.
	clients atomic.Pointer[clients]
}

// clients are what the API uses, built from the current settings.
type clients struct {
	libraries map[media.Kind]library
	tmdb      *tmdb.Client
}

type library interface {
	tracker.Library
	Add(ctx context.Context, imdbID string) (string, error)
}

// load puts the saved settings into effect. On the first start there are
// none: they are imported from the variables pickarr was configured with
// before it had a settings page, read with getenv, and saved.
func (l *live) load(ctx context.Context, getenv func(string) string) error {
	saved, found, err := l.store.Settings(ctx)
	if err != nil {
		return err
	}
	imported, names, importErr := config.ImportSettings(getenv)
	switch {
	case !found:
		if importErr != nil {
			l.logger.Warn("some variables could not be imported, their settings keep their defaults", "error", importErr)
		}
		if err := l.store.SaveSettings(ctx, imported); err != nil {
			return err
		}
		saved = imported
		l.logger.Info("settings saved, from now on they are changed on the web page", "imported", strings.Join(names, ","))
	case len(names) > 0:
		l.logger.Warn("these variables are ignored: the settings are changed on the web page", "variables", strings.Join(names, ","))
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	l.settings = saved
	if err := l.apply(saved); err != nil {
		problems, _ := errors.AsType[settings.Problems](err)
		l.logger.Warn("the settings are incomplete: finish them on the web page to start checking", "fields", strings.Join(slices.Sorted(maps.Keys(problems)), ","))
	}
	return nil
}

// apply builds the clients of s and gives them to the tracker, unless s
// cannot be used. l.mu must be held.
func (l *live) apply(s settings.Settings) error {
	cfg, err := s.Config()
	if err != nil {
		return err
	}
	radarr := servarr.NewRadarr(cfg.Radarr, l.http)
	sonarr := servarr.NewSonarr(cfg.Sonarr, tvdb.New(l.http), l.http)
	tmdbClient := tmdb.New(cfg.TMDbAPIKey, cfg.WatchRegion, l.http)

	l.clients.Store(&clients{
		libraries: map[media.Kind]library{media.Movie: radarr, media.TVShow: sonarr},
		tmdb:      tmdbClient,
	})
	l.tracker.Configure(tracker.Config{
		Details:  tmdbClient,
		Notifier: telegram.New(cfg.TelegramToken, cfg.TelegramChatID, cfg.PageURL, l.http),
		Categories: []tracker.Category{
			{Kind: media.Movie, Library: radarr, Requirements: cfg.Movies},
			{Kind: media.TVShow, Library: sonarr, Requirements: cfg.TVShows},
		},
		Schedule: cfg.Schedule,
	})
	return nil
}

// Settings returns the current settings.
func (l *live) Settings() settings.Settings {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.settings
}

// UpdateSettings saves the settings changed to next, and puts them into
// effect from the next check of the charts on.
func (l *live) UpdateSettings(ctx context.Context, next settings.Settings) (settings.Settings, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	updated, err := l.settings.Update(next)
	if err != nil {
		return settings.Settings{}, err
	}
	if err := l.store.SaveSettings(ctx, updated); err != nil {
		return settings.Settings{}, err
	}
	l.settings = updated
	if err := l.apply(updated); err != nil {
		// Update checked them already.
		return settings.Settings{}, err
	}
	l.logger.Info("settings changed")
	return updated, nil
}

// QualityProfiles returns the names of the quality profiles of the library
// of kind at lib.
func (l *live) QualityProfiles(ctx context.Context, kind media.Kind, lib settings.Library) ([]string, error) {
	cfg, err := l.Settings().Connection(kind, lib)
	if err != nil {
		return nil, err
	}
	name := "radarr"
	if kind == media.TVShow {
		name = "sonarr"
	}
	return servarr.QualityProfiles(ctx, name, cfg, l.http)
}

// Streaming tells where a title can be streamed, in the region of the
// current settings.
func (l *live) Streaming(ctx context.Context, imdbID string) (*media.Streaming, error) {
	c := l.clients.Load()
	if c == nil {
		return nil, errNotSetUp
	}
	return c.tmdb.Streaming(ctx, imdbID)
}

// adder adds titles of a kind to its library, as the current settings tell.
type adder struct {
	live *live
	kind media.Kind
}

func (a adder) Add(ctx context.Context, imdbID string) (string, error) {
	c := a.live.clients.Load()
	if c == nil {
		return "", errNotSetUp
	}
	return c.libraries[a.kind].Add(ctx, imdbID)
}
