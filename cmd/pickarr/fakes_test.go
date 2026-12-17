package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// The mock data. Charts are listed by rank; each title shows one way of being
// picked or left out.

type fakeTitle struct {
	imdbID   string
	name     string
	year     int
	rating   float64
	votes    int
	language string // Empty when TMDb does not know the title.
	cast     []fakeActor
	overview string
	from     string
	genres   []string
	tmdbID   int
	tvdbID   int
	slug     string
	// streaming names the services the title is on in Portugal.
	streaming []string
}

type fakeActor struct {
	name       string
	popularity float64
}

var movieChart = []fakeTitle{
	{
		imdbID: "tt1000001", name: "The Last Lighthouse", year: 2026, rating: 8.4, votes: 251000, language: "en",
		cast:     []fakeActor{{"Ana Ribeiro", 12.5}, {"Tom Hale", 48.1}, {"Mia Chen", 30.2}, {"Leo Brandt", 5}, {"Extra Person", 0.3}},
		overview: "A keeper & her daughter guard the <last> light on a dying coast.",
		from:     "Northwind Pictures", genres: []string{"Drama", "Mystery"}, tmdbID: 501,
	},
	{imdbID: "tt1000002", name: "Old Classic", year: 1999, rating: 8.9, votes: 900000, language: "en", tmdbID: 502},
	{imdbID: "tt1000003", name: "Already Owned", year: 2025, rating: 7.5, votes: 80000, language: "en", tmdbID: 503},
	{imdbID: "tt1000004", name: "Niche Film", year: 2025, rating: 7.9, votes: 120, language: "en", tmdbID: 504},
	{imdbID: "tt1000005", name: "Monsoon Song", year: 2025, rating: 7.2, votes: 15000, language: "hi", tmdbID: 505},
	{imdbID: "tt1000006", name: "Ghost Title", year: 2025, rating: 7, votes: 5000, tmdbID: 506},
	{
		imdbID: "tt1000007", name: "Second Wind", year: 2025, rating: 7.1, votes: 9000, language: "ko",
		cast:     []fakeActor{{"Kim Ji-woo", 9}},
		overview: "A retired runner trains her neighbour.", from: "Han River Films", genres: []string{"Comedy"}, tmdbID: 507,
		streaming: []string{"Netflix"},
	},
}

var tvChart = []fakeTitle{
	{
		imdbID: "tt2000001", name: "Harbor Lights", year: 2025, rating: 8.6, votes: 40100, language: "pt",
		cast:     []fakeActor{{"Rita Sousa", 7}, {"João Lima", 3}},
		overview: "A fishing town keeps a secret.", from: "Atlântico TV", genres: []string{"Drama"}, tvdbID: 900001, slug: "harbor-lights",
		streaming: []string{"Max", "RTP Play"},
	},
	{
		imdbID: "tt2000002", name: "Spirit Blade", year: 2026, rating: 8, votes: 12000, language: "ja",
		cast:     []fakeActor{{"Haruto Mori", 15}},
		overview: "A swordsmith forges blades for ghosts.", from: "Kumo Studio", genres: []string{"Animation", "Anime"}, tvdbID: 900002, slug: "spirit-blade",
	},
	{imdbID: "tt2000003", name: "Mediocre Show", year: 2025, rating: 6, votes: 50000, language: "en", tvdbID: 900003, slug: "mediocre-show"},
	{imdbID: "tt2000004", name: "Owned Series", year: 2025, rating: 8, votes: 30000, language: "en", tvdbID: 900004, slug: "owned-series"},
}

var (
	radarrLibrary = []string{"tt1000003"}
	sonarrLibrary = []string{"tt2000004"}
)

const (
	radarrAPIKey  = "radarr-secret"
	sonarrAPIKey  = "sonarr-secret"
	tmdbAPIKey    = "tmdb-secret"
	telegramToken = "123:telegram-secret"
	telegramChat  = 42
)

// fakeServices impersonates every service pickarr talks to.
type fakeServices struct {
	t   *testing.T
	srv *httptest.Server

	mu       sync.Mutex
	messages []string
	// offChart holds the IMDb IDs taken out of the charts, which IMDb still
	// knows, and looked those it was asked for.
	offChart map[string]bool
	looked   []string
	// streaming overrides, by IMDb ID, the streaming services of the charts.
	streaming   map[string][]string
	addedMovie  map[string]any
	addedSeries map[string]any
	tags        []map[string]any
}

func newFakeServices(t *testing.T) *fakeServices {
	f := &fakeServices{t: t}

	mux := http.NewServeMux()
	mux.HandleFunc("POST graphql.imdb.com/{$}", f.imdbGraphQL)
	mux.HandleFunc("GET api.themoviedb.org/3/find/{imdbID}", f.tmdbFind)
	mux.HandleFunc("GET api.themoviedb.org/3/{family}/{tmdbID}/credits", f.tmdbCredits)
	mux.HandleFunc("GET api.themoviedb.org/3/{family}/{tmdbID}/watch/providers", f.tmdbProviders)
	mux.HandleFunc("GET thetvdb.com/api/GetSeriesByRemoteID.php", f.tvdbSeries)
	mux.HandleFunc("POST api.telegram.org/{bot}/sendMessage", f.telegramSend)

	mux.HandleFunc("GET radarr.test/api/v3/movie", f.servarr(radarrAPIKey, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, f.library(movieChart, radarrLibrary, movieJSON))
	}))
	mux.HandleFunc("GET radarr.test/api/v3/movie/lookup", f.servarr(radarrAPIKey, func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimPrefix(r.URL.Query().Get("term"), "imdb:")
		writeJSON(w, http.StatusOK, lookup(movieChart, func(t fakeTitle) bool { return t.imdbID == id }, movieJSON))
	}))
	mux.HandleFunc("POST radarr.test/api/v3/movie", f.servarr(radarrAPIKey, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.addedMovie = decode(f.t, r)
		f.mu.Unlock()
		writeJSON(w, http.StatusCreated, f.addedMovie)
	}))

	mux.HandleFunc("GET sonarr.test/api/v3/series", f.servarr(sonarrAPIKey, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, f.library(tvChart, sonarrLibrary, seriesJSON))
	}))
	mux.HandleFunc("GET sonarr.test/api/v3/series/lookup", f.servarr(sonarrAPIKey, func(w http.ResponseWriter, r *http.Request) {
		id, _ := strconv.Atoi(strings.TrimPrefix(r.URL.Query().Get("term"), "tvdb:"))
		writeJSON(w, http.StatusOK, lookup(tvChart, func(t fakeTitle) bool { return t.tvdbID == id }, seriesJSON))
	}))
	mux.HandleFunc("POST sonarr.test/api/v3/series", f.servarr(sonarrAPIKey, func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.addedSeries = decode(f.t, r)
		f.mu.Unlock()
		writeJSON(w, http.StatusCreated, f.addedSeries)
	}))
	// Sonarr v4 and later list a single placeholder language profile.
	mux.HandleFunc("GET sonarr.test/api/v3/languageprofile", f.servarr(sonarrAPIKey, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, []any{map[string]any{"id": 1, "name": "Deprecated"}})
	}))

	for host, key := range map[string]string{"radarr.test": radarrAPIKey, "sonarr.test": sonarrAPIKey} {
		mux.HandleFunc("GET "+host+"/api/v3/rootfolder", f.servarr(key, func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, []any{map[string]any{"id": 1, "path": "/media/" + host}})
		}))
		mux.HandleFunc("GET "+host+"/api/v3/qualityprofile", f.servarr(key, func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, []any{map[string]any{"id": 3, "name": "HD-1080p"}, map[string]any{"id": 4, "name": "Ultra-HD"}})
		}))
		mux.HandleFunc("GET "+host+"/api/v3/tag", f.servarr(key, func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusOK, []any{})
		}))
		mux.HandleFunc("POST "+host+"/api/v3/tag", f.servarr(key, func(w http.ResponseWriter, r *http.Request) {
			tag := decode(f.t, r)
			tag["id"] = 7
			f.mu.Lock()
			f.tags = append(f.tags, tag)
			f.mu.Unlock()
			writeJSON(w, http.StatusCreated, tag)
		}))
	}

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request: %s %s%s", r.Method, r.Host, r.URL)
		http.NotFound(w, r)
	})

	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// RoundTrip sends requests for the impersonated hosts to the fake services
// and fails any other, so that the test never reaches the real services.
func (f *fakeServices) RoundTrip(req *http.Request) (*http.Response, error) {
	switch req.URL.Host {
	case "graphql.imdb.com", "api.themoviedb.org", "thetvdb.com", "api.telegram.org", "radarr.test", "sonarr.test":
	default:
		return nil, fmt.Errorf("unexpected request to %s", req.URL.Host)
	}
	target, _ := url.Parse(f.srv.URL)
	r := req.Clone(req.Context())
	r.Host = req.URL.Host
	r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
	return http.DefaultTransport.RoundTrip(r)
}

func (f *fakeServices) sentMessages() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.messages)
}

// takeOffChart takes titles out of their charts.
func (f *fakeServices) takeOffChart(imdbIDs ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.offChart == nil {
		f.offChart = map[string]bool{}
	}
	for _, id := range imdbIDs {
		f.offChart[id] = true
	}
}

// lookedUp returns the IMDb IDs IMDb was asked to look up on their own.
func (f *fakeServices) lookedUp() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.looked)
}

func (f *fakeServices) imdbGraphQL(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("x-imdb-client-name") == "" {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	var body struct {
		Query     string
		Variables struct{ IDs []string }
	}
	json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	defer f.mu.Unlock()

	node := func(t fakeTitle) map[string]any {
		return map[string]any{
			"id":                t.imdbID,
			"originalTitleText": map[string]any{"text": t.name},
			"releaseYear":       map[string]any{"year": t.year},
			"ratingsSummary":    map[string]any{"aggregateRating": t.rating, "voteCount": t.votes},
		}
	}

	if strings.Contains(body.Query, "titles(ids:") {
		f.looked = append(f.looked, body.Variables.IDs...)
		all := slices.Concat(movieChart, tvChart)
		titles := make([]any, len(body.Variables.IDs))
		for i, id := range body.Variables.IDs {
			j := slices.IndexFunc(all, func(t fakeTitle) bool { return t.imdbID == id })
			if j < 0 {
				f.t.Errorf("IMDb asked for unknown title %s", id)
				continue
			}
			titles[i] = node(all[j])
		}
		writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"titles": titles}})
		return
	}

	chart := movieChart
	if strings.Contains(body.Query, "MOST_POPULAR_TV_SHOWS") {
		chart = tvChart
	}
	edges := []any{}
	for i, t := range chart {
		if f.offChart[t.imdbID] {
			continue
		}
		edges = append(edges, map[string]any{"currentRank": i + 1, "node": node(t)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{"chartTitles": map[string]any{"edges": edges}}})
}

func (f *fakeServices) tmdbFind(w http.ResponseWriter, r *http.Request) {
	if !f.checkTMDbKey(w, r) {
		return
	}
	id := r.PathValue("imdbID")
	movies, shows := []any{}, []any{}
	for _, t := range movieChart {
		if t.imdbID == id && t.language != "" {
			movies = append(movies, map[string]any{"id": t.tmdbID, "title": t.name, "original_language": t.language})
		}
	}
	for i, t := range tvChart {
		if t.imdbID == id && t.language != "" {
			shows = append(shows, map[string]any{"id": 800 + i, "name": t.name, "original_language": t.language})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"movie_results": movies, "tv_results": shows})
}

// tmdbTitle returns the title a TMDb request is about, or nil.
func tmdbTitle(r *http.Request) *fakeTitle {
	id, _ := strconv.Atoi(r.PathValue("tmdbID"))
	switch r.PathValue("family") {
	case "movie":
		if i := slices.IndexFunc(movieChart, func(t fakeTitle) bool { return t.tmdbID == id }); i >= 0 {
			return &movieChart[i]
		}
	case "tv":
		if i := id - 800; i >= 0 && i < len(tvChart) {
			return &tvChart[i]
		}
	}
	return nil
}

func (f *fakeServices) tmdbCredits(w http.ResponseWriter, r *http.Request) {
	if !f.checkTMDbKey(w, r) {
		return
	}
	title := tmdbTitle(r)
	if title == nil {
		http.NotFound(w, r)
		return
	}
	cast := make([]any, len(title.cast))
	for i, a := range title.cast {
		cast[i] = map[string]any{"name": a.name, "popularity": a.popularity}
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("tmdbID"), "cast": cast})
}

func (f *fakeServices) tmdbProviders(w http.ResponseWriter, r *http.Request) {
	if !f.checkTMDbKey(w, r) {
		return
	}
	title := tmdbTitle(r)
	if title == nil {
		http.NotFound(w, r)
		return
	}
	// Every title streams somewhere else, to check only Portugal counts.
	results := map[string]any{
		"US": map[string]any{"flatrate": []any{map[string]any{"provider_name": "Hulu", "logo_path": "/hulu.jpg"}}},
	}
	f.mu.Lock()
	names, ok := f.streaming[title.imdbID]
	f.mu.Unlock()
	if !ok {
		names = title.streaming
	}
	if len(names) > 0 {
		var providers []any
		for i, name := range names {
			providers = append(providers, map[string]any{"provider_name": name, "logo_path": "/" + name + ".jpg", "display_priority": i})
		}
		results["PT"] = map[string]any{
			"link":     "https://www.themoviedb.org/" + r.PathValue("family") + "/" + r.PathValue("tmdbID") + "/watch?locale=PT",
			"flatrate": providers,
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": r.PathValue("tmdbID"), "results": results})
}

func (f *fakeServices) checkTMDbKey(w http.ResponseWriter, r *http.Request) bool {
	if r.URL.Query().Get("api_key") != tmdbAPIKey {
		http.Error(w, `{"status_message": "Invalid API key"}`, http.StatusUnauthorized)
		return false
	}
	return true
}

func (f *fakeServices) tvdbSeries(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("imdbid")
	io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?>`+"\n<Data>")
	for _, t := range tvChart {
		if t.imdbID == id {
			fmt.Fprintf(w, "<Series><seriesid>%d</seriesid><SeriesName>%s</SeriesName></Series>", t.tvdbID, t.name)
		}
	}
	io.WriteString(w, "</Data>")
}

func (f *fakeServices) telegramSend(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("bot") != "bot"+telegramToken {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error_code": 401, "description": "Unauthorized"})
		return
	}
	msg := decode(f.t, r)
	if msg["chat_id"] != float64(telegramChat) || msg["parse_mode"] != "HTML" {
		f.t.Errorf("message sent with chat_id %v and parse_mode %v", msg["chat_id"], msg["parse_mode"])
	}
	f.mu.Lock()
	f.messages = append(f.messages, msg["text"].(string))
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "result": map[string]any{}})
}

func (f *fakeServices) servarr(apiKey string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != apiKey {
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		h(w, r)
	}
}

func (f *fakeServices) library(chart []fakeTitle, ids []string, toJSON func(fakeTitle) map[string]any) []any {
	items := []any{}
	for _, t := range chart {
		if slices.Contains(ids, t.imdbID) {
			items = append(items, toJSON(t))
		}
	}
	return items
}

func lookup(chart []fakeTitle, match func(fakeTitle) bool, toJSON func(fakeTitle) map[string]any) []any {
	items := []any{}
	for _, t := range chart {
		if match(t) {
			items = append(items, toJSON(t))
		}
	}
	return items
}

func movieJSON(t fakeTitle) map[string]any {
	return map[string]any{
		"title": t.name, "overview": t.overview, "year": t.year, "imdbId": t.imdbID, "tmdbId": t.tmdbID,
		"studio": t.from, "genres": t.genres, "titleSlug": strconv.Itoa(t.tmdbID),
		"images": []any{map[string]any{"coverType": "poster", "remoteUrl": fmt.Sprintf("https://image.test/posters/%d.jpg", t.tmdbID)}},
	}
}

func seriesJSON(t fakeTitle) map[string]any {
	return map[string]any{
		"title": t.name, "overview": t.overview, "year": t.year, "imdbId": t.imdbID, "tvdbId": t.tvdbID,
		"network": t.from, "genres": t.genres, "titleSlug": t.slug,
		"seasons": []any{map[string]any{"seasonNumber": 1, "monitored": true}},
		"images":  []any{map[string]any{"coverType": "poster", "remoteUrl": fmt.Sprintf("https://image.test/posters/tv-%d.jpg", t.tvdbID)}},
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func decode(t *testing.T, r *http.Request) map[string]any {
	var v map[string]any
	if err := json.NewDecoder(r.Body).Decode(&v); err != nil {
		t.Errorf("decoding %s %s%s: %v", r.Method, r.Host, r.URL.Path, err)
	}
	return v
}
