package settings

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/servarr"
	"github.com/rrvieira/pickarr/internal/tracker"
)

// complete returns the defaults with every setting without a default set.
func complete() Settings {
	s := Defaults()
	s.Radarr = Library{URL: "http://radarr:7878", APIKey: "radarr-key", QualityProfile: "Ultra-HD"}
	s.Sonarr = Library{URL: "http://sonarr:8989", APIKey: "sonarr-key", QualityProfile: "HD-1080p"}
	s.TMDb.APIKey = "tmdb-key"
	s.Telegram = Telegram{Token: "123:token", ChatID: "-100123", PageURL: "http://pickarr:7877"}
	return s
}

func problems(t *testing.T, err error) Problems {
	t.Helper()
	p, ok := errors.AsType[Problems](err)
	if !ok {
		t.Fatalf("error = %v, want Problems", err)
	}
	return p
}

func TestConfig(t *testing.T) {
	got, err := complete().Config()
	if err != nil {
		t.Fatalf("Config: %v", err)
	}

	week := 7 * 24 * time.Hour
	want := Config{
		Radarr:         servarr.Config{URL: "http://radarr:7878", APIKey: "radarr-key", QualityProfile: "Ultra-HD", Tag: "pickarr"},
		Sonarr:         servarr.Config{URL: "http://sonarr:8989", APIKey: "sonarr-key", QualityProfile: "HD-1080p", Tag: "pickarr"},
		TMDbAPIKey:     "tmdb-key",
		WatchRegion:    "PT",
		Movies:         media.Requirements{MinYear: 2021, MinVotes: 3000, MinRating: 5.7, LanguageBlacklist: []string{}, DelayVotes: 3000, DelayGrowth: 0.5, DelayPeriod: week},
		TVShows:        media.Requirements{MinYear: 2021, MinVotes: 3000, MinRating: 7.5, LanguageBlacklist: []string{}, DelayVotes: 3000, DelayGrowth: 0.5, DelayPeriod: week},
		Schedule:       tracker.Schedule{9 * time.Hour},
		TelegramToken:  "123:token",
		TelegramChatID: -100123,
		PageURL:        "http://pickarr:7877",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Config =\n%+v\nwant\n%+v", got, want)
	}
}

func TestConfigNormalizes(t *testing.T) {
	s := complete()
	s.Radarr.URL = " http://radarr:7878/ "
	s.RefreshTimes = []string{"21:30", " 9:00", "07:15", "21:30", ""}
	s.LanguageBlacklist = []string{"hi", " TA", "", "te ", "hi"}
	s.TMDb.WatchRegion = "es"

	got, err := s.Config()
	if err != nil {
		t.Fatalf("Config: %v", err)
	}
	checks := []struct {
		name      string
		got, want any
	}{
		{"Radarr.URL", got.Radarr.URL, "http://radarr:7878"},
		{"Schedule", got.Schedule, tracker.Schedule{7*time.Hour + 15*time.Minute, 9 * time.Hour, 21*time.Hour + 30*time.Minute}},
		{"LanguageBlacklist", got.TVShows.LanguageBlacklist, []string{"hi", "ta", "te"}},
		{"WatchRegion", got.WatchRegion, "ES"},
	}
	for _, c := range checks {
		if !reflect.DeepEqual(c.got, c.want) {
			t.Errorf("%s = %v, want %v", c.name, c.got, c.want)
		}
	}

	n := s.Normalized()
	if want := []string{"07:15", "09:00", "21:30"}; !reflect.DeepEqual(n.RefreshTimes, want) {
		t.Errorf("Normalized().RefreshTimes = %q, want %q", n.RefreshTimes, want)
	}
	if want := []string{"21:30", " 9:00", "07:15", "21:30", ""}; !reflect.DeepEqual(s.RefreshTimes, want) {
		t.Errorf("Normalized changed the settings it was called on: %q", s.RefreshTimes)
	}
}

func TestConfigReportsEveryProblem(t *testing.T) {
	s := Defaults()
	s.Radarr.URL = "radarr:7878"
	s.Tag = " "
	s.Movies.MinRating = 11
	s.TVShows.DelayVotes = -1
	s.RefreshTimes = []string{"9:00", "noon"}
	s.LanguageBlacklist = []string{"hindi"}
	s.TMDb.WatchRegion = "Portugal"
	s.Telegram.ChatID = "me"

	_, err := s.Config()
	got := problems(t, err)
	want := Problems{
		"radarr.url":            "Enter an address starting with http:// or https://",
		"radarr.apiKey":         "Required",
		"radarr.qualityProfile": "Required",
		"sonarr.url":            "Required",
		"sonarr.apiKey":         "Required",
		"sonarr.qualityProfile": "Required",
		"tag":                   "Required",
		"tmdb.apiKey":           "Required",
		"tmdb.watchRegion":      "Enter a two-letter country code, like PT",
		"movies.minRating":      "Enter a rating from 0 to 10",
		"tvShows.delayVotes":    "Enter 0 or more",
		"refreshTimes":          `"noon" is not a time of day as HH:MM`,
		"languageBlacklist":     "Enter two-letter language codes, like hi",
		"telegram.token":        "Required",
		"telegram.chatId":       "Enter the numeric ID of the chat",
		"telegram.pageUrl":      "Required",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Problems =\n%v\nwant\n%v", got, want)
	}

	s = complete()
	s.RefreshTimes = nil
	if _, err := s.Config(); problems(t, err)["refreshTimes"] != "Add at least one time" {
		t.Errorf("Config without refresh times = %v, want it to ask for one", err)
	}
}

func TestUpdateKeepsCredentials(t *testing.T) {
	cur := complete()
	next, _ := cur.Redacted()
	next.Movies.MinVotes = 100
	next.Radarr.URL = "http://radarr:7878/"

	got, err := cur.Update(next)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	want := complete()
	want.Movies.MinVotes = 100
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Update =\n%+v\nwant\n%+v", got, want)
	}

	next.TMDb.APIKey = "new-tmdb-key"
	next.Sonarr = Library{URL: "http://sonarr.lan:8989", APIKey: "new-sonarr-key", QualityProfile: "Any"}
	got, err = cur.Update(next)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if got.TMDb.APIKey != "new-tmdb-key" || got.Sonarr.APIKey != "new-sonarr-key" || got.Radarr.APIKey != "radarr-key" {
		t.Errorf("Update = %+v, want the new keys, and the Radarr one kept", got)
	}
}

func TestUpdateAsksForKeyAgainWhenURLChanges(t *testing.T) {
	cur := complete()
	next, _ := cur.Redacted()
	next.Radarr.URL = "http://elsewhere:7878"
	next.Movies.MinRating = 12

	_, err := cur.Update(next)
	want := Problems{
		"radarr.apiKey":    "Enter the API key again, since the address changed",
		"movies.minRating": "Enter a rating from 0 to 10",
	}
	if got := problems(t, err); !reflect.DeepEqual(got, want) {
		t.Errorf("Problems = %v, want %v", got, want)
	}

	// Without a key before, the key is simply missing.
	cur.Radarr.APIKey = ""
	_, err = cur.Update(next)
	if got := problems(t, err)["radarr.apiKey"]; got != "Required" {
		t.Errorf("radarr.apiKey problem = %q, want Required", got)
	}
}

func TestRedacted(t *testing.T) {
	s := complete()
	s.Sonarr.APIKey = ""

	got, set := s.Redacted()
	if got.Radarr.APIKey != "" || got.TMDb.APIKey != "" || got.Telegram.Token != "" {
		t.Errorf("Redacted kept credentials: %+v", got)
	}
	if got.Radarr.URL != s.Radarr.URL || got.Telegram.ChatID != s.Telegram.ChatID {
		t.Errorf("Redacted = %+v, want everything else kept", got)
	}
	want := map[string]bool{"radarr.apiKey": true, "sonarr.apiKey": false, "tmdb.apiKey": true, "telegram.token": true}
	if !reflect.DeepEqual(set, want) {
		t.Errorf("set = %v, want %v", set, want)
	}
	got.RefreshTimes[0] = "10:00"
	if s.Radarr.APIKey != "radarr-key" || s.RefreshTimes[0] != "09:00" {
		t.Error("changing what Redacted returned changed the settings it was called on")
	}
}

func TestConnection(t *testing.T) {
	s := complete()

	got, err := s.Connection(media.TVShow, Library{URL: "http://sonarr:8989/"})
	if want := (servarr.Config{URL: "http://sonarr:8989", APIKey: "sonarr-key"}); err != nil || got != want {
		t.Errorf("Connection with the saved URL = %+v, %v, want %+v", got, err, want)
	}
	got, err = s.Connection(media.Movie, Library{URL: "http://radarr.lan", APIKey: "other-key"})
	if want := (servarr.Config{URL: "http://radarr.lan", APIKey: "other-key"}); err != nil || got != want {
		t.Errorf("Connection with another URL and key = %+v, %v, want %+v", got, err, want)
	}

	_, err = s.Connection(media.Movie, Library{URL: "http://elsewhere"})
	if want := (Problems{"radarr.apiKey": "Enter the API key again, since the address changed"}); !reflect.DeepEqual(problems(t, err), want) {
		t.Errorf("Connection with another URL and no key = %v, want %v", err, want)
	}
	_, err = Defaults().Connection(media.TVShow, Library{})
	if want := (Problems{"sonarr.url": "Required", "sonarr.apiKey": "Required"}); !reflect.DeepEqual(problems(t, err), want) {
		t.Errorf("Connection with nothing = %v, want %v", err, want)
	}
}

func TestProblemsError(t *testing.T) {
	p := Problems{"tag": "Required", "radarr.url": "Required"}
	if got, want := p.Error(), "invalid settings: radarr.url: Required; tag: Required"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}
