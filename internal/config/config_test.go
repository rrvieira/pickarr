package config

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/servarr"
	"github.com/rrvieira/pickarr/internal/tracker"
)

var required = map[string]string{
	"RADARR_URL":                  "http://radarr:7878",
	"RADARR_API_KEY":              "radarr-key",
	"RADARR_QUALITY_PROFILE_NAME": "Ultra-HD",
	"SONARR_URL":                  "http://sonarr:8989",
	"SONARR_API_KEY":              "sonarr-key",
	"SONARR_QUALITY_PROFILE_NAME": "HD-1080p",
	"TMDB_API_KEY":                "tmdb-key",
	"ACTION_ADDRESS":              "http://pickarr:7877",
	"TELEGRAM_USER_TOKEN":         "123:token",
	"TELEGRAM_CHAT_ID":            "-100123",
}

func getenv(vars ...map[string]string) func(string) string {
	return func(name string) string {
		for _, m := range vars {
			if v, ok := m[name]; ok {
				return v
			}
		}
		return ""
	}
}

func TestLoadDefaults(t *testing.T) {
	got, err := Load(getenv(required))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	want := Config{
		RefreshTimes:   tracker.Schedule{9 * time.Hour},
		RetryInterval:  30 * time.Minute,
		Radarr:         servarr.Config{URL: "http://radarr:7878", APIKey: "radarr-key", QualityProfile: "Ultra-HD", Tag: "pickarr"},
		Sonarr:         servarr.Config{URL: "http://sonarr:8989", APIKey: "sonarr-key", QualityProfile: "HD-1080p", Tag: "pickarr"},
		TMDbAPIKey:     "tmdb-key",
		WatchRegion:    "PT",
		Movies:         media.Requirements{MinYear: 2021, MinVotes: 3000, MinRating: 5.7, DelayVotes: 3000, DelayPeriod: 7 * 24 * time.Hour},
		TVShows:        media.Requirements{MinYear: 2021, MinVotes: 3000, MinRating: 7.5, DelayVotes: 3000, DelayPeriod: 7 * 24 * time.Hour},
		ActionAddress:  "http://pickarr:7877",
		TelegramToken:  "123:token",
		TelegramChatID: -100123,
		DatabasePath:   "pickarr.db",
		LogLevel:       slog.LevelInfo,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLoadOptional(t *testing.T) {
	got, err := Load(getenv(map[string]string{
		"REFRESH_TIMES":       "21:30, 9:00,07:15,21:30",
		"REFRESH_INTERVAL":    "3600",
		"TAG_NAME":            "trending",
		"MOVIE_MIN_YEAR":      "2023",
		"MOVIE_MIN_VOTES":     "100",
		"MOVIE_MIN_RATING":    "6",
		"TV_SHOW_MIN_YEAR":    "2022",
		"TV_SHOW_MIN_VOTES":   "200",
		"TV_SHOW_MIN_RATING":  "8.1",
		"MOVIE_DELAY_VOTES":   "500",
		"TV_SHOW_DELAY_VOTES": "0",
		"LANGUAGE_BLACKLIST":  "hi, TA,,te ",
		"DATABASE_PATH":       "/data/pickarr.db",
		"LOG_LEVEL":           "debug",
		"WATCH_REGION":        "es",
	}, required))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	blacklist := []string{"hi", "ta", "te"}
	week := 7 * 24 * time.Hour
	checks := []struct {
		name      string
		got, want any
	}{
		{"RefreshTimes", got.RefreshTimes, tracker.Schedule{7*time.Hour + 15*time.Minute, 9 * time.Hour, 21*time.Hour + 30*time.Minute}},
		{"Warnings", got.Warnings, []string{"REFRESH_INTERVAL is no longer used: the charts are checked on start and at REFRESH_TIMES"}},
		{"Radarr.Tag", got.Radarr.Tag, "trending"},
		{"Sonarr.Tag", got.Sonarr.Tag, "trending"},
		{"Movies", got.Movies, media.Requirements{MinYear: 2023, MinVotes: 100, MinRating: 6, LanguageBlacklist: blacklist, DelayVotes: 500, DelayPeriod: week}},
		{"TVShows", got.TVShows, media.Requirements{MinYear: 2022, MinVotes: 200, MinRating: 8.1, LanguageBlacklist: blacklist, DelayVotes: 0, DelayPeriod: week}},
		{"DatabasePath", got.DatabasePath, "/data/pickarr.db"},
		{"LogLevel", got.LogLevel, slog.LevelDebug},
		{"WatchRegion", got.WatchRegion, "ES"},
	}
	for _, c := range checks {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}
}

func TestLoadReportsEveryProblem(t *testing.T) {
	_, err := Load(getenv(map[string]string{
		"RADARR_URL":          "radarr:7878",
		"TELEGRAM_CHAT_ID":    "me",
		"MOVIE_MIN_RATING":    "good",
		"TV_SHOW_DELAY_VOTES": "many",
		"REFRESH_TIMES":       "9:00,noon",
		"LOG_LEVEL":           "loud",
		"WATCH_REGION":        "Portugal",
	}))
	if err == nil {
		t.Fatal("Load succeeded with an invalid configuration")
	}

	msg := err.Error()
	for _, want := range []string{
		`RADARR_URL="radarr:7878": not an http(s) URL`,
		"RADARR_API_KEY is required",
		"SONARR_URL is required",
		"TMDB_API_KEY is required",
		"ACTION_ADDRESS is required",
		"TELEGRAM_USER_TOKEN is required",
		`TELEGRAM_CHAT_ID="me": not an integer`,
		`MOVIE_MIN_RATING="good": not a number`,
		`TV_SHOW_DELAY_VOTES="many": not an integer`,
		`REFRESH_TIMES="9:00,noon": not a list of times of day as HH:MM`,
		`LOG_LEVEL="loud"`,
		`WATCH_REGION="Portugal": not a two-letter country code`,
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error does not mention %q:\n%s", want, msg)
		}
	}
}
