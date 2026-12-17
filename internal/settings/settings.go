// Package settings holds what pickarr is set up with on its web page: the
// services it talks to, when it checks the charts and what makes a title
// worth recommending. They are saved in the database, and can change while
// pickarr runs.
package settings

import (
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/servarr"
	"github.com/rrvieira/pickarr/internal/tracker"
)

// delayPeriod is the least time a title whose recommendation was delayed
// waits before being recommended again.
const delayPeriod = 7 * 24 * time.Hour

// delayGrowth is the share by which a delayed title's votes may grow instead
// of by its DelayVotes, when that takes fewer.
const delayGrowth = 0.5

// Settings are the settings as saved and edited. They are stored as JSON:
// their field names must not change.
type Settings struct {
	Movies  Requirements `json:"movies"`
	TVShows Requirements `json:"tvShows"`
	// LanguageBlacklist holds the ISO 639-1 codes of the original languages
	// never to recommend.
	LanguageBlacklist []string `json:"languageBlacklist"`
	// RefreshTimes are the times of day, as HH:MM, at which the charts are
	// checked, besides on start.
	RefreshTimes []string `json:"refreshTimes"`

	Radarr Library `json:"radarr"`
	Sonarr Library `json:"sonarr"`
	// Tag is the label of the Radarr/Sonarr tag given to the titles added.
	// It is created when missing.
	Tag string `json:"tag"`

	TMDb     TMDb     `json:"tmdb"`
	Telegram Telegram `json:"telegram"`
}

// Requirements are what a popular movie or TV show must meet to be
// recommended.
type Requirements struct {
	MinYear   int     `json:"minYear"`
	MinVotes  int     `json:"minVotes"`
	MinRating float64 `json:"minRating"`
	// DelayVotes is how many votes a title left for later must gain to be
	// recommended again, unless half as many as it had are fewer.
	DelayVotes int `json:"delayVotes"`
}

// Library tells how to reach a Radarr or Sonarr instance, and how titles are
// added to it.
type Library struct {
	URL    string `json:"url"`
	APIKey string `json:"apiKey"`
	// QualityProfile is the case sensitive name of the quality profile given
	// to added titles.
	QualityProfile string `json:"qualityProfile"`
}

// TMDb tells how to query TMDb.
type TMDb struct {
	APIKey string `json:"apiKey"`
	// WatchRegion is the ISO 3166-1 code of the country whose streaming
	// services are looked up.
	WatchRegion string `json:"watchRegion"`
}

// Telegram tells where the summaries go.
type Telegram struct {
	// Token is the token of the bot that sends the summaries, and ChatID the
	// numeric ID of the chat they are sent to.
	Token  string `json:"token"`
	ChatID string `json:"chatId"`
	// PageURL is the address of the web page the summaries link to, as
	// reached from where they are read.
	PageURL string `json:"pageUrl"`
}

// Defaults returns the settings pickarr starts with. Those without a default
// are left empty.
func Defaults() Settings {
	return Settings{
		Movies:            Requirements{MinYear: 2021, MinVotes: 3000, MinRating: 5.7, DelayVotes: 3000},
		TVShows:           Requirements{MinYear: 2021, MinVotes: 3000, MinRating: 7.5, DelayVotes: 3000},
		LanguageBlacklist: []string{},
		RefreshTimes:      []string{"09:00"},
		Tag:               "pickarr",
		TMDb:              TMDb{WatchRegion: "PT"},
	}
}

// Config is what valid settings configure.
type Config struct {
	Radarr servarr.Config
	Sonarr servarr.Config

	TMDbAPIKey  string
	WatchRegion string

	Movies  media.Requirements
	TVShows media.Requirements
	// Schedule tells when to check the charts, besides on start.
	Schedule tracker.Schedule

	TelegramToken  string
	TelegramChatID int64
	PageURL        string
}

// Config returns what s configures, or Problems telling what is missing or
// invalid in it.
func (s Settings) Config() (Config, error) {
	s = s.Normalized()
	c := checker{problems: Problems{}}

	tag := c.required("tag", s.Tag)
	blacklist := c.languages("languageBlacklist", s.LanguageBlacklist)
	cfg := Config{
		Radarr:         c.library("radarr", s.Radarr, tag),
		Sonarr:         c.library("sonarr", s.Sonarr, tag),
		TMDbAPIKey:     c.required("tmdb.apiKey", s.TMDb.APIKey),
		WatchRegion:    c.region("tmdb.watchRegion", s.TMDb.WatchRegion),
		Movies:         c.requirements("movies", s.Movies, blacklist),
		TVShows:        c.requirements("tvShows", s.TVShows, blacklist),
		Schedule:       c.schedule("refreshTimes", s.RefreshTimes),
		TelegramToken:  c.required("telegram.token", s.Telegram.Token),
		TelegramChatID: c.chatID("telegram.chatId", s.Telegram.ChatID),
		PageURL:        c.url("telegram.pageUrl", s.Telegram.PageURL),
	}
	if len(c.problems) > 0 {
		return Config{}, c.problems
	}
	return cfg, nil
}

// Update returns next, as it replaces s. The credentials left empty in next
// are kept from s, but for a Radarr or Sonarr API key whose URL changed: since
// the web page has no authentication, anyone who can reach it could otherwise
// have the key sent to them. It returns Problems when next cannot be used, in
// which case nothing must change.
func (s Settings) Update(next Settings) (Settings, error) {
	cur, next := s.Normalized(), next.Normalized()
	problems := Problems{}
	for _, l := range []struct {
		field string
		cur   Library
		next  *Library
	}{
		{"radarr", cur.Radarr, &next.Radarr},
		{"sonarr", cur.Sonarr, &next.Sonarr},
	} {
		var ok bool
		if *l.next, ok = l.cur.withKey(*l.next); !ok {
			problems.add(l.field+".apiKey", "Enter the API key again, since the address changed")
		}
	}
	if next.TMDb.APIKey == "" {
		next.TMDb.APIKey = cur.TMDb.APIKey
	}
	if next.Telegram.Token == "" {
		next.Telegram.Token = cur.Telegram.Token
	}

	if _, err := next.Config(); err != nil {
		if invalid, ok := errors.AsType[Problems](err); ok {
			for field, msg := range invalid {
				problems.add(field, msg)
			}
		}
	}
	if len(problems) > 0 {
		return Settings{}, problems
	}
	return next, nil
}

// Connection returns how to reach the library of kind, Radarr for movies and
// Sonarr for TV shows, at lib, before s is changed to it. An API key left
// empty in lib is the one of s, as Update keeps it. It returns Problems when
// lib cannot be used.
func (s Settings) Connection(kind media.Kind, lib Library) (servarr.Config, error) {
	field, cur := "radarr", s.Radarr
	if kind == media.TVShow {
		field, cur = "sonarr", s.Sonarr
	}
	lib, ok := cur.Normalized().withKey(lib.Normalized())

	c := checker{problems: Problems{}}
	if !ok {
		c.problems.add(field+".apiKey", "Enter the API key again, since the address changed")
	}
	cfg := servarr.Config{
		URL:    c.url(field+".url", lib.URL),
		APIKey: c.required(field+".apiKey", lib.APIKey),
	}
	if len(c.problems) > 0 {
		return servarr.Config{}, c.problems
	}
	return cfg, nil
}

// withKey returns next with the API key of l when it has none and still
// points to the URL of l. It reports false when next points elsewhere, with
// no key, while l had one: that key must be given again.
func (l Library) withKey(next Library) (Library, bool) {
	switch {
	case next.APIKey != "":
		return next, true
	case next.URL != l.URL:
		return next, l.APIKey == ""
	default:
		next.APIKey = l.APIKey
		return next, true
	}
}

// Redacted returns a copy of s without its credentials, which never leave
// pickarr, and tells which of them are set, by field. The copy shares no list
// with s, so that changing it, as decoding a request into it does, leaves s
// as it is.
func (s Settings) Redacted() (Settings, map[string]bool) {
	s.LanguageBlacklist = slices.Clone(s.LanguageBlacklist)
	s.RefreshTimes = slices.Clone(s.RefreshTimes)
	set := map[string]bool{}
	for field, v := range s.secrets() {
		set[field] = *v != ""
		*v = ""
	}
	return s, set
}

// secrets returns the fields of s holding credentials, by name.
func (s *Settings) secrets() map[string]*string {
	return map[string]*string{
		"radarr.apiKey":  &s.Radarr.APIKey,
		"sonarr.apiKey":  &s.Sonarr.APIKey,
		"tmdb.apiKey":    &s.TMDb.APIKey,
		"telegram.token": &s.Telegram.Token,
	}
}

// Normalized returns s with surrounding spaces trimmed, codes in their usual
// case, URLs without a trailing slash, and times as HH:MM, in order. Lists
// lose empty and repeated items.
func (s Settings) Normalized() Settings {
	s.Radarr = s.Radarr.Normalized()
	s.Sonarr = s.Sonarr.Normalized()
	s.Tag = strings.TrimSpace(s.Tag)
	s.TMDb.APIKey = strings.TrimSpace(s.TMDb.APIKey)
	s.TMDb.WatchRegion = strings.ToUpper(strings.TrimSpace(s.TMDb.WatchRegion))
	s.Telegram.Token = strings.TrimSpace(s.Telegram.Token)
	s.Telegram.ChatID = strings.TrimSpace(s.Telegram.ChatID)
	s.Telegram.PageURL = strings.TrimSpace(s.Telegram.PageURL)
	s.LanguageBlacklist = normalizeList(s.LanguageBlacklist, strings.ToLower)
	s.RefreshTimes = normalizeList(s.RefreshTimes, func(v string) string {
		if at, err := time.Parse("15:04", v); err == nil {
			return at.Format("15:04")
		}
		return v
	})
	slices.Sort(s.RefreshTimes)
	return s
}

// Normalized returns l with surrounding spaces trimmed, and its URL without a
// trailing slash.
func (l Library) Normalized() Library {
	l.URL = strings.TrimRight(strings.TrimSpace(l.URL), "/")
	l.APIKey = strings.TrimSpace(l.APIKey)
	l.QualityProfile = strings.TrimSpace(l.QualityProfile)
	return l
}

// normalizeList returns a new list of the items, trimmed and changed by f,
// that are neither empty nor repeated. It is never nil.
func normalizeList(items []string, f func(string) string) []string {
	list := []string{}
	for _, item := range items {
		if item = f(strings.TrimSpace(item)); item != "" && !slices.Contains(list, item) {
			list = append(list, item)
		}
	}
	return list
}

// Problems tells what is missing or invalid in settings, by field. Fields are
// named by their JSON path, e.g. "radarr.url", and the messages are shown on
// the web page as they are.
type Problems map[string]string

func (p Problems) Error() string {
	var b strings.Builder
	b.WriteString("invalid settings")
	for i, field := range slices.Sorted(maps.Keys(p)) {
		sep := "; "
		if i == 0 {
			sep = ": "
		}
		fmt.Fprintf(&b, "%s%s: %s", sep, field, p[field])
	}
	return b.String()
}

// add records a problem of field, unless it has one already.
func (p Problems) add(field, msg string) {
	if _, ok := p[field]; !ok {
		p[field] = msg
	}
}

// checker checks values and collects what is wrong with them.
type checker struct {
	problems Problems
}

func (c *checker) required(field, v string) string {
	if v == "" {
		c.problems.add(field, "Required")
	}
	return v
}

func (c *checker) url(field, v string) string {
	if c.required(field, v) == "" {
		return ""
	}
	if u, err := url.Parse(v); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		c.problems.add(field, "Enter an address starting with http:// or https://")
	}
	return v
}

func (c *checker) library(field string, l Library, tag string) servarr.Config {
	return servarr.Config{
		URL:            c.url(field+".url", l.URL),
		APIKey:         c.required(field+".apiKey", l.APIKey),
		QualityProfile: c.required(field+".qualityProfile", l.QualityProfile),
		Tag:            tag,
	}
}

func (c *checker) requirements(field string, r Requirements, blacklist []string) media.Requirements {
	for name, n := range map[string]int{"minYear": r.MinYear, "minVotes": r.MinVotes, "delayVotes": r.DelayVotes} {
		if n < 0 {
			c.problems.add(field+"."+name, "Enter 0 or more")
		}
	}
	if r.MinRating < 0 || r.MinRating > 10 {
		c.problems.add(field+".minRating", "Enter a rating from 0 to 10")
	}
	return media.Requirements{
		MinYear:           r.MinYear,
		MinVotes:          r.MinVotes,
		MinRating:         r.MinRating,
		LanguageBlacklist: blacklist,
		DelayVotes:        r.DelayVotes,
		DelayGrowth:       delayGrowth,
		DelayPeriod:       delayPeriod,
	}
}

func (c *checker) schedule(field string, times []string) tracker.Schedule {
	if len(times) == 0 {
		c.problems.add(field, "Add at least one time")
		return nil
	}
	var s tracker.Schedule
	for _, v := range times {
		at, err := time.Parse("15:04", v)
		if err != nil {
			c.problems.add(field, fmt.Sprintf("%q is not a time of day as HH:MM", v))
			return nil
		}
		s = append(s, time.Duration(at.Hour())*time.Hour+time.Duration(at.Minute())*time.Minute)
	}
	slices.Sort(s)
	return slices.Compact(s)
}

func (c *checker) chatID(field, v string) int64 {
	if c.required(field, v) == "" {
		return 0
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		c.problems.add(field, "Enter the numeric ID of the chat")
	}
	return n
}

// region checks an ISO 3166-1 alpha-2 country code, in upper case.
func (c *checker) region(field, v string) string {
	if !isLetters(v, 2, 'A', 'Z') {
		c.problems.add(field, "Enter a two-letter country code, like PT")
	}
	return v
}

// languages checks ISO 639-1 codes, in lower case.
func (c *checker) languages(field string, codes []string) []string {
	for _, code := range codes {
		if !isLetters(code, 2, 'a', 'z') {
			c.problems.add(field, "Enter two-letter language codes, like hi")
		}
	}
	return codes
}

// isLetters reports whether s is n letters between from and to.
func isLetters(s string, n int, from, to byte) bool {
	if len(s) != n {
		return false
	}
	for i := range len(s) {
		if s[i] < from || s[i] > to {
			return false
		}
	}
	return true
}
