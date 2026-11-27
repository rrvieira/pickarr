package config

import (
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rrvieira/pickarr/internal/settings"
)

func getenv(vars map[string]string) func(string) string {
	return func(name string) string { return vars[name] }
}

func TestLoadDefaults(t *testing.T) {
	got, err := Load(getenv(nil))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Config{RetryInterval: 30 * time.Minute, DatabasePath: "pickarr.db", LogLevel: slog.LevelInfo}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLoad(t *testing.T) {
	got, err := Load(getenv(map[string]string{
		"DATABASE_PATH":    "/data/pickarr.db",
		"LOG_LEVEL":        "debug",
		"REFRESH_INTERVAL": "3600",
	}))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := Config{
		RetryInterval: 30 * time.Minute,
		DatabasePath:  "/data/pickarr.db",
		LogLevel:      slog.LevelDebug,
		Warnings:      []string{"REFRESH_INTERVAL is no longer used: the charts are checked on start and at the times set on the web page"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load =\n%+v\nwant\n%+v", got, want)
	}
}

func TestLoadReportsProblems(t *testing.T) {
	_, err := Load(getenv(map[string]string{"LOG_LEVEL": "loud"}))
	if err == nil || !strings.Contains(err.Error(), `LOG_LEVEL="loud"`) {
		t.Errorf("Load = %v, want it to report LOG_LEVEL", err)
	}
}

func TestImportSettings(t *testing.T) {
	got, names, err := ImportSettings(getenv(map[string]string{
		"RADARR_URL":                  "http://radarr:7878/",
		"RADARR_API_KEY":              "radarr-key",
		"RADARR_QUALITY_PROFILE_NAME": "Ultra-HD",
		"SONARR_URL":                  "http://sonarr:8989",
		"SONARR_API_KEY":              "sonarr-key",
		"SONARR_QUALITY_PROFILE_NAME": "HD-1080p",
		"TAG_NAME":                    "trending",
		"TMDB_API_KEY":                "tmdb-key",
		"WATCH_REGION":                "es",
		"TELEGRAM_USER_TOKEN":         "123:token",
		"TELEGRAM_CHAT_ID":            "-100123",
		"ACTION_ADDRESS":              "http://pickarr:7877",
		"REFRESH_TIMES":               "21:30, 9:00,07:15,21:30",
		"LANGUAGE_BLACKLIST":          "hi, TA,,te ",
		"MOVIE_MIN_YEAR":              "2023",
		"MOVIE_MIN_VOTES":             "100",
		"MOVIE_MIN_RATING":            "6",
		"MOVIE_DELAY_VOTES":           "500",
		"TV_SHOW_MIN_YEAR":            "2022",
		"TV_SHOW_MIN_VOTES":           "200",
		"TV_SHOW_MIN_RATING":          "8.1",
		"TV_SHOW_DELAY_VOTES":         "0",
		"LOG_LEVEL":                   "debug",
	}))
	if err != nil {
		t.Fatalf("ImportSettings: %v", err)
	}

	want := settings.Settings{
		Movies:            settings.Requirements{MinYear: 2023, MinVotes: 100, MinRating: 6, DelayVotes: 500},
		TVShows:           settings.Requirements{MinYear: 2022, MinVotes: 200, MinRating: 8.1, DelayVotes: 0},
		LanguageBlacklist: []string{"hi", "ta", "te"},
		RefreshTimes:      []string{"07:15", "09:00", "21:30"},
		Radarr:            settings.Library{URL: "http://radarr:7878", APIKey: "radarr-key", QualityProfile: "Ultra-HD"},
		Sonarr:            settings.Library{URL: "http://sonarr:8989", APIKey: "sonarr-key", QualityProfile: "HD-1080p"},
		Tag:               "trending",
		TMDb:              settings.TMDb{APIKey: "tmdb-key", WatchRegion: "ES"},
		Telegram:          settings.Telegram{Token: "123:token", ChatID: "-100123", PageURL: "http://pickarr:7877"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ImportSettings =\n%+v\nwant\n%+v", got, want)
	}
	if len(names) != 22 || names[0] != "ACTION_ADDRESS" {
		t.Errorf("names = %v, want the 22 settings variables, sorted, and not LOG_LEVEL", names)
	}
}

func TestImportSettingsDefaults(t *testing.T) {
	got, names, err := ImportSettings(getenv(map[string]string{"LOG_LEVEL": "debug", "TAG_NAME": " "}))
	if err != nil || len(names) != 0 {
		t.Errorf("ImportSettings = %v, %v, want no variables read and no error", names, err)
	}
	if want := settings.Defaults(); !reflect.DeepEqual(got, want) {
		t.Errorf("ImportSettings =\n%+v\nwant the defaults\n%+v", got, want)
	}
}

func TestImportSettingsKeepsDefaultsOfInvalidValues(t *testing.T) {
	got, _, err := ImportSettings(getenv(map[string]string{
		"MOVIE_MIN_RATING":    "good",
		"TV_SHOW_DELAY_VOTES": "many",
		"MOVIE_MIN_VOTES":     "10",
	}))
	if err == nil {
		t.Fatal("ImportSettings reported no problem")
	}
	for _, want := range []string{`MOVIE_MIN_RATING="good": not a number`, `TV_SHOW_DELAY_VOTES="many": not an integer`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error does not mention %q:\n%v", want, err)
		}
	}
	if got.Movies.MinRating != 5.7 || got.TVShows.DelayVotes != 3000 || got.Movies.MinVotes != 10 {
		t.Errorf("imported %+v and %+v, want the defaults kept for the invalid values only", got.Movies, got.TVShows)
	}
}
