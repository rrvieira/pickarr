// Package config loads how pickarr is deployed from environment variables:
// where its database is and how much it logs. Everything else is set on its
// web page. The variables that used to set it are imported on the first
// start.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rrvieira/pickarr/internal/settings"
)

// retryInterval is the time to wait before trying again after a failure.
const retryInterval = 30 * time.Minute

// Config is how pickarr is deployed.
type Config struct {
	// RetryInterval is how soon to check again after a failed check.
	RetryInterval time.Duration

	DatabasePath string
	LogLevel     slog.Level

	// Warnings tell about variables that are set but no longer used.
	Warnings []string
}

// Load reads the configuration with getenv, typically os.Getenv. It reports
// every invalid variable at once.
func Load(getenv func(string) string) (Config, error) {
	e := env{getenv: getenv}
	c := Config{
		RetryInterval: retryInterval,
		DatabasePath:  e.string("DATABASE_PATH", "pickarr.db"),
		LogLevel:      e.logLevel("LOG_LEVEL", slog.LevelInfo),
	}

	if err := errors.Join(e.errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	if _, ok := e.lookup("REFRESH_INTERVAL"); ok {
		c.Warnings = append(c.Warnings, "REFRESH_INTERVAL is no longer used: the charts are checked on start and at the times set on the web page")
	}
	return c, nil
}

// ImportSettings returns the settings that the environment variables read
// with getenv set, as pickarr was configured before it had a settings page:
// the defaults, changed by the variables set. It also returns the names of
// those variables, and what is wrong with the ones that cannot be read, which
// leave their settings as they were. The settings are checked once saved,
// not here.
func ImportSettings(getenv func(string) string) (settings.Settings, []string, error) {
	e := env{getenv: getenv}
	s := settings.Defaults()

	e.setString(&s.Radarr.URL, "RADARR_URL")
	e.setString(&s.Radarr.APIKey, "RADARR_API_KEY")
	e.setString(&s.Radarr.QualityProfile, "RADARR_QUALITY_PROFILE_NAME")
	e.setString(&s.Sonarr.URL, "SONARR_URL")
	e.setString(&s.Sonarr.APIKey, "SONARR_API_KEY")
	e.setString(&s.Sonarr.QualityProfile, "SONARR_QUALITY_PROFILE_NAME")
	e.setString(&s.Tag, "TAG_NAME")
	e.setString(&s.TMDb.APIKey, "TMDB_API_KEY")
	e.setString(&s.TMDb.WatchRegion, "WATCH_REGION")
	e.setString(&s.Telegram.Token, "TELEGRAM_USER_TOKEN")
	e.setString(&s.Telegram.ChatID, "TELEGRAM_CHAT_ID")
	e.setString(&s.Telegram.PageURL, "ACTION_ADDRESS")
	e.setList(&s.RefreshTimes, "REFRESH_TIMES")
	e.setList(&s.LanguageBlacklist, "LANGUAGE_BLACKLIST")
	for prefix, r := range map[string]*settings.Requirements{"MOVIE": &s.Movies, "TV_SHOW": &s.TVShows} {
		e.setInt(&r.MinYear, prefix+"_MIN_YEAR")
		e.setInt(&r.MinVotes, prefix+"_MIN_VOTES")
		e.setFloat(&r.MinRating, prefix+"_MIN_RATING")
		e.setInt(&r.DelayVotes, prefix+"_DELAY_VOTES")
	}

	slices.Sort(e.found)
	return s.Normalized(), e.found, errors.Join(e.errs...)
}

// env reads variables and collects what is wrong with them.
type env struct {
	getenv func(string) string
	errs   []error
	// found names the variables read that were set.
	found []string
}

func (e *env) lookup(name string) (string, bool) {
	v := strings.TrimSpace(e.getenv(name))
	if v == "" {
		return "", false
	}
	e.found = append(e.found, name)
	return v, true
}

func (e *env) fail(name, value string, err error) {
	e.errs = append(e.errs, fmt.Errorf("%s=%q: %w", name, value, err))
}

func (e *env) string(name, def string) string {
	if v, ok := e.lookup(name); ok {
		return v
	}
	return def
}

func (e *env) setString(dst *string, name string) {
	if v, ok := e.lookup(name); ok {
		*dst = v
	}
}

// setList reads a comma separated list.
func (e *env) setList(dst *[]string, name string) {
	if v, ok := e.lookup(name); ok {
		*dst = strings.Split(v, ",")
	}
}

func (e *env) setInt(dst *int, name string) {
	v, ok := e.lookup(name)
	if !ok {
		return
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		e.fail(name, v, errors.New("not an integer"))
		return
	}
	*dst = n
}

func (e *env) setFloat(dst *float64, name string) {
	v, ok := e.lookup(name)
	if !ok {
		return
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		e.fail(name, v, errors.New("not a number"))
		return
	}
	*dst = f
}

func (e *env) logLevel(name string, def slog.Level) slog.Level {
	v, ok := e.lookup(name)
	if !ok {
		return def
	}
	var l slog.Level
	if err := l.UnmarshalText([]byte(v)); err != nil {
		e.fail(name, v, errors.New("not one of debug, info, warn or error"))
	}
	return l
}
