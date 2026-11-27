package servarr

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/rrvieira/pickarr/internal/media"
)

// fakeArr serves canned responses keyed by "METHOD /path" and keeps the
// bodies of the requests it receives.
type fakeArr struct {
	t         *testing.T
	responses map[string]response
	received  map[string][]byte
}

type response struct {
	status int
	body   string
}

func newFakeArr(t *testing.T, responses map[string]response) (*fakeArr, Config, *http.Client) {
	t.Helper()
	f := &fakeArr{t: t, responses: responses, received: map[string][]byte{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	cfg := Config{URL: srv.URL + "/", APIKey: "key", QualityProfile: "Ultra-HD", Tag: "pickarr"}
	return f, cfg, srv.Client()
}

func (f *fakeArr) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if got := r.Header.Get("X-Api-Key"); got != "key" {
		f.t.Errorf("%s %s: X-Api-Key = %q, want %q", r.Method, r.URL.Path, got, "key")
	}
	route := r.Method + " " + r.URL.Path
	if term := r.URL.Query().Get("term"); term != "" {
		route += "?term=" + term
	}
	body, _ := io.ReadAll(r.Body)
	f.received[route] = body

	resp, ok := f.responses[route]
	if !ok {
		f.t.Logf("unexpected request %s", route)
		http.NotFound(w, r)
		return
	}
	if resp.status == 0 {
		resp.status = http.StatusOK
	}
	w.WriteHeader(resp.status)
	w.Write([]byte(resp.body))
}

// sent decodes the body received for route.
func (f *fakeArr) sent(route string) map[string]any {
	f.t.Helper()
	var obj map[string]any
	if err := json.Unmarshal(f.received[route], &obj); err != nil {
		f.t.Fatalf("decoding body sent to %s: %v", route, err)
	}
	return obj
}

const radarrLookup = `[{
	"title": "A Movie", "overview": "Things happen.", "year": 2024, "imdbId": "tt0000001", "tmdbId": 42,
	"studio": "Studio", "genres": ["Drama"],
	"images": [{"coverType": "fanart", "remoteUrl": "https://img/fanart.jpg"}, {"coverType": "poster", "remoteUrl": "https://img/poster.jpg"}],
	"alternateTitles": [{"title": "Un Film"}]
}]`

func TestRadarrLookup(t *testing.T) {
	_, cfg, hc := newFakeArr(t, map[string]response{
		"GET /api/v3/movie/lookup?term=imdb:tt0000001": {body: radarrLookup},
	})

	got, err := NewRadarr(cfg, hc).Lookup(t.Context(), "tt0000001")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	want := media.Title{
		IMDbID: "tt0000001", Name: "A Movie", Overview: "Things happen.", Year: 2024,
		PosterURL: "https://img/poster.jpg", Genres: []string{"Drama"}, From: "Studio",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Lookup = %+v, want %+v", got, want)
	}
}

func TestRadarrLookupNotFound(t *testing.T) {
	_, cfg, hc := newFakeArr(t, map[string]response{
		"GET /api/v3/movie/lookup?term=imdb:tt0000001": {body: `[]`},
	})

	if _, err := NewRadarr(cfg, hc).Lookup(t.Context(), "tt0000001"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Lookup error = %v, want ErrNotFound", err)
	}
}

func TestRadarrTitlesSkipsMissingIMDbID(t *testing.T) {
	_, cfg, hc := newFakeArr(t, map[string]response{
		"GET /api/v3/movie": {body: `[{"title": "Known", "imdbId": "tt1"}, {"title": "Unknown"}]`},
	})

	titles, err := NewRadarr(cfg, hc).Titles(t.Context())
	if err != nil {
		t.Fatalf("Titles: %v", err)
	}
	if len(titles) != 1 || titles[0].IMDbID != "tt1" || titles[0].PosterURL != "" {
		t.Errorf("Titles = %+v, want only tt1, without poster", titles)
	}
}

func TestSonarrTitlesSkipsMissingIMDbID(t *testing.T) {
	_, cfg, hc := newFakeArr(t, map[string]response{
		"GET /api/v3/series": {body: `[{"title": "Known", "imdbId": "tt2", "network": "HBO"}, {"title": "Unknown"}]`},
	})

	titles, err := NewSonarr(cfg, fakeTVDB{}, hc).Titles(t.Context())
	if err != nil {
		t.Fatalf("Titles: %v", err)
	}
	want := []media.Title{{IMDbID: "tt2", Name: "Known", From: "HBO"}}
	if !reflect.DeepEqual(titles, want) {
		t.Errorf("Titles = %+v, want %+v", titles, want)
	}
}

func TestRadarrAddExisting(t *testing.T) {
	f, cfg, hc := newFakeArr(t, map[string]response{
		"GET /api/v3/movie": {body: `[{"imdbId": "tt0000001", "tmdbId": 42}]`},
	})

	got, err := NewRadarr(cfg, hc).Add(t.Context(), "tt0000001")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if want := cfg.URL + "movie/42"; got != want {
		t.Errorf("Add = %q, want %q", got, want)
	}
	if _, ok := f.received["POST /api/v3/movie"]; ok {
		t.Error("Add posted a movie that was already in the library")
	}
}

func TestRadarrAdd(t *testing.T) {
	f, cfg, hc := newFakeArr(t, map[string]response{
		"GET /api/v3/movie":                            {body: `[]`},
		"GET /api/v3/rootfolder":                       {body: `[{"id": 1, "path": "/movies"}]`},
		"GET /api/v3/qualityprofile":                   {body: `[{"id": 3, "name": "HD"}, {"id": 4, "name": "Ultra-HD"}]`},
		"GET /api/v3/movie/lookup?term=imdb:tt0000001": {body: radarrLookup},
		"GET /api/v3/tag":                              {body: `[{"id": 1, "label": "other"}]`},
		"POST /api/v3/tag":                             {status: http.StatusCreated, body: `{"id": 9, "label": "pickarr"}`},
		"POST /api/v3/movie":                           {status: http.StatusCreated, body: `{"imdbId": "tt0000001", "tmdbId": 42}`},
	})

	got, err := NewRadarr(cfg, hc).Add(t.Context(), "tt0000001")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	if want := cfg.URL + "movie/42"; got != want {
		t.Errorf("Add = %q, want %q", got, want)
	}

	if tag := f.sent("POST /api/v3/tag"); tag["label"] != "pickarr" {
		t.Errorf("created tag = %v, want label pickarr", tag)
	}

	m := f.sent("POST /api/v3/movie")
	checks := map[string]any{
		"rootFolderPath":   "/movies",
		"qualityProfileId": 4.0,
		"tags":             []any{9.0},
		"monitored":        true,
		"addOptions":       map[string]any{"searchForMovie": true},
		"tmdbId":           42.0,
		"alternateTitles":  []any{map[string]any{"title": "Un Film"}},
	}
	for k, want := range checks {
		if !reflect.DeepEqual(m[k], want) {
			t.Errorf("posted %s = %#v, want %#v", k, m[k], want)
		}
	}
}

type fakeTVDB map[string]int

func (f fakeTVDB) SeriesID(_ context.Context, imdbID string) (int, error) {
	id, ok := f[imdbID]
	if !ok {
		return 0, errors.New("unknown series")
	}
	return id, nil
}

func TestSonarrAdd(t *testing.T) {
	lookup := `[{"title": "A Show", "imdbId": "tt0000002", "tvdbId": 81189, "titleSlug": "a-show", "genres": ["Animation", "Anime"], "seasons": [{"seasonNumber": 1}]}]`

	tests := []struct {
		name             string
		languageProfiles response
		wantLanguage     any
	}{
		{"sonarr v3", response{body: `[{"id": 5, "name": "English"}]`}, 5.0},
		{"sonarr v4 and later", response{body: `[{"id": 1, "name": "Deprecated"}]`}, 1.0},
		{"no language profiles", response{status: http.StatusNotFound}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, cfg, hc := newFakeArr(t, map[string]response{
				"GET /api/v3/series":                        {body: `[]`},
				"GET /api/v3/rootfolder":                    {body: `[{"path": "/tv"}]`},
				"GET /api/v3/qualityprofile":                {body: `[{"id": 4, "name": "Ultra-HD"}]`},
				"GET /api/v3/languageprofile":               tt.languageProfiles,
				"GET /api/v3/series/lookup?term=tvdb:81189": {body: lookup},
				"GET /api/v3/tag":                           {body: `[{"id": 2, "label": "pickarr"}]`},
				"POST /api/v3/series":                       {status: http.StatusCreated, body: `{"imdbId": "tt0000002", "titleSlug": "a-show"}`},
			})

			got, err := NewSonarr(cfg, fakeTVDB{"tt0000002": 81189}, hc).Add(t.Context(), "tt0000002")
			if err != nil {
				t.Fatalf("Add: %v", err)
			}
			if want := cfg.URL + "series/a-show"; got != want {
				t.Errorf("Add = %q, want %q", got, want)
			}

			sr := f.sent("POST /api/v3/series")
			checks := map[string]any{
				"seriesType":        "anime",
				"rootFolderPath":    "/tv",
				"qualityProfileId":  4.0,
				"languageProfileId": tt.wantLanguage,
				"seasonFolder":      true,
				"tags":              []any{2.0},
				"monitored":         true,
				"addOptions": map[string]any{
					"searchForMissingEpisodes":     true,
					"searchForCutoffUnmetEpisodes": false,
					"monitor":                      "all",
				},
				"seasons": []any{map[string]any{"seasonNumber": 1.0}},
			}
			for k, want := range checks {
				if !reflect.DeepEqual(sr[k], want) {
					t.Errorf("posted %s = %#v, want %#v", k, sr[k], want)
				}
			}
		})
	}
}

func TestSonarrLookup(t *testing.T) {
	_, cfg, hc := newFakeArr(t, map[string]response{
		"GET /api/v3/series/lookup?term=tvdb:81189": {body: `[{"title": "A Show", "imdbId": "tt0000002", "network": "HBO", "year": 2023}]`},
	})

	got, err := NewSonarr(cfg, fakeTVDB{"tt0000002": 81189}, hc).Lookup(t.Context(), "tt0000002")
	if err != nil {
		t.Fatalf("Lookup: %v", err)
	}
	want := media.Title{IMDbID: "tt0000002", Name: "A Show", Year: 2023, From: "HBO"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Lookup = %+v, want %+v", got, want)
	}
}

func TestRadarrAddMisconfigured(t *testing.T) {
	tests := []struct {
		name      string
		responses map[string]response
		wantErr   string
	}{
		{
			name:      "wrong API key",
			responses: map[string]response{"GET /api/v3/movie": {status: http.StatusUnauthorized, body: "Unauthorized"}},
			wantErr:   "radarr: GET movie: unexpected status 401: Unauthorized",
		},
		{
			name: "no root folder",
			responses: map[string]response{
				"GET /api/v3/movie":      {body: `[]`},
				"GET /api/v3/rootfolder": {body: `[]`},
			},
			wantErr: "radarr: no root folder configured",
		},
		{
			name: "unknown quality profile",
			responses: map[string]response{
				"GET /api/v3/movie":          {body: `[]`},
				"GET /api/v3/rootfolder":     {body: `[{"path": "/movies"}]`},
				"GET /api/v3/qualityprofile": {body: `[{"id": 3, "name": "ultra-hd"}]`},
			},
			wantErr: `radarr: no quality profile named "Ultra-HD"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, cfg, hc := newFakeArr(t, tt.responses)

			_, err := NewRadarr(cfg, hc).Add(t.Context(), "tt0000001")
			if err == nil || err.Error() != tt.wantErr {
				t.Errorf("Add error = %v, want %q", err, tt.wantErr)
			}
			if _, ok := f.received["POST /api/v3/movie"]; ok {
				t.Error("Add posted a movie despite the error")
			}
		})
	}
}

func TestQualityProfiles(t *testing.T) {
	_, cfg, hc := newFakeArr(t, map[string]response{
		"GET /api/v3/qualityprofile": {body: `[{"id": 3, "name": "HD-1080p"}, {"id": 4, "name": "Ultra-HD"}]`},
	})
	got, err := QualityProfiles(t.Context(), "sonarr", cfg, hc)
	if want := []string{"HD-1080p", "Ultra-HD"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("QualityProfiles = %v, %v, want %v", got, err, want)
	}

	_, cfg, hc = newFakeArr(t, map[string]response{
		"GET /api/v3/qualityprofile": {status: http.StatusUnauthorized, body: "Unauthorized"},
	})
	_, err = QualityProfiles(t.Context(), "sonarr", cfg, hc)
	if want := "sonarr: GET qualityprofile: unexpected status 401: Unauthorized"; err == nil || err.Error() != want {
		t.Errorf("QualityProfiles error = %v, want %q", err, want)
	}
}
