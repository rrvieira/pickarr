// Package config loads the pickarr configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/servarr"
	"github.com/rrvieira/pickarr/internal/tracker"
)

const (
	// retryInterval is the time to wait before trying again after a failure.
	retryInterval = 30 * time.Minute
	// delayPeriod is the least time a title whose recommendation was delayed
	// waits before being recommended again.
	delayPeriod = 7 * 24 * time.Hour
)

// Config is the pickarr configuration.
type Config struct {
	// RefreshTimes are the times of day at which the charts are checked,
	// besides on start.
	RefreshTimes tracker.Schedule
	// RetryInterval is how soon to check again after a failed check.
	RetryInterval time.Duration

	Radarr servarr.Config
	Sonarr servarr.Config

	TMDbAPIKey string
	// WatchRegion is the ISO 3166-1 code of the country where streaming
	// services are looked up.
	WatchRegion string

	Movies  media.Requirements
	TVShows media.Requirements

	// ActionAddress is the address pickarr is reached at from the links
	// sent with recommendations.
	ActionAddress string

	TelegramToken  string
	TelegramChatID int64

	DatabasePath string
	LogLevel     slog.Level

	// Warnings tell about variables that are set but no longer used.
	Warnings []string
}

// Load reads the configuration with getenv, typically os.Getenv. It reports
// every missing or invalid variable at once.
func Load(getenv func(string) string) (Config, error) {
	e := env{getenv: getenv}

	tag := e.string("TAG_NAME", "pickarr")
	blacklist := e.list("LANGUAGE_BLACKLIST")

	c := Config{
		RefreshTimes:  e.schedule("REFRESH_TIMES", "09:00"),
		RetryInterval: retryInterval,
		Radarr: servarr.Config{
			URL:            e.url("RADARR_URL"),
			APIKey:         e.required("RADARR_API_KEY"),
			QualityProfile: e.required("RADARR_QUALITY_PROFILE_NAME"),
			Tag:            tag,
		},
		Sonarr: servarr.Config{
			URL:            e.url("SONARR_URL"),
			APIKey:         e.required("SONARR_API_KEY"),
			QualityProfile: e.required("SONARR_QUALITY_PROFILE_NAME"),
			Tag:            tag,
		},
		TMDbAPIKey:  e.required("TMDB_API_KEY"),
		WatchRegion: e.region("WATCH_REGION", "PT"),
		Movies: media.Requirements{
			MinYear:           e.int("MOVIE_MIN_YEAR", 2021),
			MinVotes:          e.int("MOVIE_MIN_VOTES", 3000),
			MinRating:         e.float("MOVIE_MIN_RATING", 5.7),
			LanguageBlacklist: blacklist,
			DelayVotes:        e.int("MOVIE_DELAY_VOTES", 3000),
			DelayPeriod:       delayPeriod,
		},
		TVShows: media.Requirements{
			MinYear:           e.int("TV_SHOW_MIN_YEAR", 2021),
			MinVotes:          e.int("TV_SHOW_MIN_VOTES", 3000),
			MinRating:         e.float("TV_SHOW_MIN_RATING", 7.5),
			LanguageBlacklist: blacklist,
			DelayVotes:        e.int("TV_SHOW_DELAY_VOTES", 3000),
			DelayPeriod:       delayPeriod,
		},
		ActionAddress:  e.url("ACTION_ADDRESS"),
		TelegramToken:  e.required("TELEGRAM_USER_TOKEN"),
		TelegramChatID: e.requiredInt64("TELEGRAM_CHAT_ID"),
		DatabasePath:   e.string("DATABASE_PATH", "pickarr.db"),
		LogLevel:       e.logLevel("LOG_LEVEL", slog.LevelInfo),
	}

	if err := errors.Join(e.errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration:\n%w", err)
	}
	if _, ok := e.lookup("REFRESH_INTERVAL"); ok {
		c.Warnings = append(c.Warnings, "REFRESH_INTERVAL is no longer used: the charts are checked on start and at REFRESH_TIMES")
	}
	return c, nil
}

// env reads variables and collects what is wrong with them.
type env struct {
	getenv func(string) string
	errs   []error
}

func (e *env) lookup(name string) (string, bool) {
	v := strings.TrimSpace(e.getenv(name))
	return v, v != ""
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

func (e *env) required(name string) string {
	v, ok := e.lookup(name)
	if !ok {
		e.errs = append(e.errs, fmt.Errorf("%s is required", name))
	}
	return v
}

func (e *env) url(name string) string {
	v := e.required(name)
	if v == "" {
		return ""
	}
	if u, err := url.Parse(v); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		e.fail(name, v, errors.New("not an http(s) URL"))
	}
	return v
}

func (e *env) int(name string, def int) int {
	v, ok := e.lookup(name)
	if !ok {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		e.fail(name, v, errors.New("not an integer"))
	}
	return n
}

// schedule reads a comma separated list of times of day, as HH:MM.
func (e *env) schedule(name, def string) tracker.Schedule {
	v, ok := e.lookup(name)
	if !ok {
		v = def
	}
	var s tracker.Schedule
	for item := range strings.SplitSeq(v, ",") {
		at, err := time.Parse("15:04", strings.TrimSpace(item))
		if err != nil {
			e.fail(name, v, errors.New("not a list of times of day as HH:MM"))
			return nil
		}
		s = append(s, time.Duration(at.Hour())*time.Hour+time.Duration(at.Minute())*time.Minute)
	}
	slices.Sort(s)
	return slices.Compact(s)
}

func (e *env) requiredInt64(name string) int64 {
	v := e.required(name)
	if v == "" {
		return 0
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		e.fail(name, v, errors.New("not an integer"))
	}
	return n
}

func (e *env) float(name string, def float64) float64 {
	v, ok := e.lookup(name)
	if !ok {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		e.fail(name, v, errors.New("not a number"))
	}
	return f
}

// region reads an ISO 3166-1 alpha-2 country code, in upper case.
func (e *env) region(name, def string) string {
	v, ok := e.lookup(name)
	if !ok {
		return def
	}
	code := strings.ToUpper(v)
	if len(code) != 2 || code[0] < 'A' || code[0] > 'Z' || code[1] < 'A' || code[1] > 'Z' {
		e.fail(name, v, errors.New("not a two-letter country code"))
	}
	return code
}

// list reads a comma separated list of lower case values.
func (e *env) list(name string) []string {
	v, _ := e.lookup(name)
	var items []string
	for item := range strings.SplitSeq(v, ",") {
		if item = strings.ToLower(strings.TrimSpace(item)); item != "" {
			items = append(items, item)
		}
	}
	return items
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
