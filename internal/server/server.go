// Package server serves the web UI where recommendations are decided upon,
// and the JSON API behind it.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/rrvieira/pickarr/internal/media"
	"github.com/rrvieira/pickarr/internal/settings"
	"github.com/rrvieira/pickarr/internal/tracker"
)

var imdbIDPattern = regexp.MustCompile(`^tt\d+$`)

// libraries are the kinds of title each library in the paths of the API
// holds.
var libraries = map[string]media.Kind{"radarr": media.Movie, "sonarr": media.TVShow}

// maxBody bounds the size of request bodies.
const maxBody = 64 << 10

// Adder adds titles to a library.
type Adder interface {
	// Add adds the title with the given IMDb ID, unless it is already in
	// the library, and returns the URL of its page in the library.
	Add(ctx context.Context, imdbID string) (string, error)
}

// Recommendations keeps the recommendations and what is decided about them.
type Recommendations interface {
	Recommendations(ctx context.Context) ([]media.SavedRecommendation, error)
	// Recommendation reports false when the title was never recommended.
	Recommendation(ctx context.Context, imdbID string) (media.SavedRecommendation, bool, error)
	// Delay and Dismiss report false when the recommendation cannot change
	// that way.
	Delay(ctx context.Context, imdbID string) (bool, error)
	Dismiss(ctx context.Context, imdbID string) (bool, error)
	MarkAdded(ctx context.Context, imdbID, libraryURL string) error
	// UpdateStreaming reports false when the title was never recommended.
	UpdateStreaming(ctx context.Context, imdbID string, streaming *media.Streaming) (bool, error)
}

// Tracker checks the charts for recommendations, on demand too.
type Tracker interface {
	Refresh(ctx context.Context) (tracker.RunStatus, error)
	Status() tracker.Status
}

// StreamingSource tells where titles can be streamed.
type StreamingSource interface {
	Streaming(ctx context.Context, imdbID string) (*media.Streaming, error)
}

// SettingsService keeps the settings, and puts changes to them into effect.
type SettingsService interface {
	Settings() settings.Settings
	// UpdateSettings changes the settings to s, as settings.Settings.Update
	// does, and returns them as saved. It returns settings.Problems, and
	// changes nothing, when s cannot be used.
	UpdateSettings(ctx context.Context, s settings.Settings) (settings.Settings, error)
	// QualityProfiles returns the names of the quality profiles of the
	// library of kind at lib, as settings.Settings.Connection finds it. It
	// returns settings.Problems when lib cannot be used.
	QualityProfiles(ctx context.Context, kind media.Kind, lib settings.Library) ([]string, error)
}

// Services are what the API relies on.
type Services struct {
	// Libraries holds the library each kind of title is added to.
	Libraries       map[media.Kind]Adder
	Recommendations Recommendations
	Tracker         Tracker
	Streaming       StreamingSource
	Settings        SettingsService
}

type server struct {
	Services
	logger *slog.Logger
}

// New returns the handler of the web UI and of its API, which relies on svc.
// assets holds the built UI and must contain index.html.
func New(svc Services, assets fs.FS, logger *slog.Logger) (http.Handler, error) {
	ui, err := spa(assets)
	if err != nil {
		return nil, err
	}
	s := &server{Services: svc, logger: logger}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	})
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("POST /api/refresh", s.refresh)
	mux.HandleFunc("GET /api/recommendations", s.list)
	mux.HandleFunc("POST /api/recommendations/{imdbID}/add", s.add)
	mux.HandleFunc("POST /api/recommendations/{imdbID}/delay", s.decide(svc.Recommendations.Delay, "delayed"))
	mux.HandleFunc("POST /api/recommendations/{imdbID}/dismiss", s.decide(svc.Recommendations.Dismiss, "dismissed"))
	mux.HandleFunc("POST /api/recommendations/{imdbID}/streaming", s.updateStreaming)
	mux.HandleFunc("GET /api/settings", s.settings)
	mux.HandleFunc("PUT /api/settings", s.updateSettings)
	mux.HandleFunc("POST /api/settings/{library}/profiles", s.qualityProfiles)
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut} {
		mux.HandleFunc(method+" /api/", func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusNotFound, "not found")
		})
	}
	mux.Handle("GET /", ui)

	return withHeaders(mux), nil
}

func (s *server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, statusToJSON(s.Tracker.Status()))
}

// refresh checks the charts now, and replies once done with the status of
// the tracker, which tells how that went.
func (s *server) refresh(w http.ResponseWriter, r *http.Request) {
	if _, err := s.Tracker.Refresh(r.Context()); err != nil {
		switch {
		case errors.Is(err, tracker.ErrNotConfigured):
			writeError(w, http.StatusConflict, "Pickarr isn't set up yet: finish its settings first")
		case errors.Is(err, tracker.ErrNotRunning):
			writeError(w, http.StatusServiceUnavailable, "pickarr is shutting down")
		}
		// Otherwise the client went away.
		return
	}
	writeJSON(w, http.StatusOK, statusToJSON(s.Tracker.Status()))
}

func (s *server) list(w http.ResponseWriter, r *http.Request) {
	saved, err := s.Recommendations.Recommendations(r.Context())
	if err != nil {
		s.logger.Error("listing recommendations", "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	recs := make([]recommendation, len(saved))
	for i, sr := range saved {
		recs[i] = toJSON(sr)
	}
	writeJSON(w, http.StatusOK, map[string]any{"recommendations": recs})
}

func (s *server) add(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.find(w, r)
	if !ok {
		return
	}
	lib, ok := s.Libraries[rec.Kind]
	if !ok {
		writeError(w, http.StatusInternalServerError, fmt.Sprintf("no library for %v", rec.Kind))
		return
	}

	pageURL, err := lib.Add(r.Context(), rec.IMDbID)
	if err != nil {
		s.logger.Error("adding title", "imdb_id", rec.IMDbID, "error", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	s.logger.Info("added title", "imdb_id", rec.IMDbID)
	// The title is in its library regardless: failing to record it only
	// leaves its recommendation as it was.
	if err := s.Recommendations.MarkAdded(r.Context(), rec.IMDbID, pageURL); err != nil {
		s.logger.Error("recording added title", "imdb_id", rec.IMDbID, "error", err)
	}
	writeJSON(w, http.StatusOK, map[string]string{"libraryUrl": pageURL})
}

// updateStreaming looks up again where a recommended title can be streamed,
// and replies with the recommendation as updated.
func (s *server) updateStreaming(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.find(w, r)
	if !ok {
		return
	}
	streaming, err := s.Streaming.Streaming(r.Context(), rec.IMDbID)
	if err != nil {
		s.logger.Error("looking up streaming services", "imdb_id", rec.IMDbID, "error", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	if _, err := s.Recommendations.UpdateStreaming(r.Context(), rec.IMDbID, streaming); err != nil {
		s.logger.Error("recording streaming services", "imdb_id", rec.IMDbID, "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	rec.Streaming = streaming
	writeJSON(w, http.StatusOK, toJSON(rec))
}

func (s *server) settings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, settingsToJSON(s.Settings.Settings()))
}

// updateSettings replaces the settings. Those left out of the request keep
// their values, as do the credentials left empty, unless settings.Update
// decides otherwise.
func (s *server) updateSettings(w http.ResponseWriter, r *http.Request) {
	next, _ := s.Settings.Settings().Redacted()
	if !decodeBody(w, r, &next) {
		return
	}
	saved, err := s.Settings.UpdateSettings(r.Context(), next)
	if writeProblems(w, err) {
		return
	}
	if err != nil {
		s.logger.Error("saving settings", "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, settingsToJSON(saved))
}

// qualityProfiles lists the quality profiles of a library at the URL and with
// the API key of the request, which tells whether pickarr can reach it.
func (s *server) qualityProfiles(w http.ResponseWriter, r *http.Request) {
	kind, ok := libraries[r.PathValue("library")]
	if !ok {
		writeError(w, http.StatusNotFound, "no library named "+r.PathValue("library"))
		return
	}
	var lib settings.Library
	if !decodeBody(w, r, &lib) {
		return
	}
	profiles, err := s.Settings.QualityProfiles(r.Context(), kind, lib)
	if writeProblems(w, err) {
		return
	}
	if err != nil {
		s.logger.Warn("listing quality profiles", "library", r.PathValue("library"), "error", err)
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string][]string{"profiles": orEmpty(profiles)})
}

// decide returns a handler that changes a recommendation with change, which
// leaves it as status.
func (s *server) decide(change func(context.Context, string) (bool, error), status string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rec, ok := s.find(w, r)
		if !ok {
			return
		}
		changed, err := change(r.Context(), rec.IMDbID)
		if err != nil {
			s.logger.Error("deciding on title", "imdb_id", rec.IMDbID, "status", status, "error", err)
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if !changed {
			writeError(w, http.StatusConflict, fmt.Sprintf("%s is %s, so it cannot be %s", rec.Name, rec.Status, status))
			return
		}
		s.logger.Info("decided on title", "imdb_id", rec.IMDbID, "status", status)
		w.WriteHeader(http.StatusNoContent)
	}
}

// find returns the recommendation whose IMDb ID is in the path of r. When
// there is none, it replies with an error and returns false.
func (s *server) find(w http.ResponseWriter, r *http.Request) (media.SavedRecommendation, bool) {
	id := r.PathValue("imdbID")
	if !imdbIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid IMDb ID")
		return media.SavedRecommendation{}, false
	}
	rec, ok, err := s.Recommendations.Recommendation(r.Context(), id)
	if err != nil {
		s.logger.Error("finding recommendation", "imdb_id", id, "error", err)
		writeError(w, http.StatusInternalServerError, err.Error())
		return media.SavedRecommendation{}, false
	}
	if !ok {
		writeError(w, http.StatusNotFound, "no recommendation of "+id)
		return media.SavedRecommendation{}, false
	}
	return rec, true
}

// recommendation is the JSON form of a media.SavedRecommendation.
type recommendation struct {
	IMDbID        string           `json:"imdbId"`
	Kind          string           `json:"kind"`
	Status        string           `json:"status"`
	Title         string           `json:"title"`
	Year          int              `json:"year"`
	Overview      string           `json:"overview"`
	PosterURL     string           `json:"posterUrl"`
	Genres        []string         `json:"genres"`
	From          string           `json:"from"`
	IMDbURL       string           `json:"imdbUrl"`
	Rating        float64          `json:"rating"`
	Votes         int              `json:"votes"`
	Rank          int              `json:"rank"`
	Language      string           `json:"language"`
	Cast          []string         `json:"cast"`
	Streaming     *media.Streaming `json:"streaming,omitempty"`
	Previous      *previous        `json:"previous,omitempty"`
	LibraryURL    string           `json:"libraryUrl,omitempty"`
	RecommendedAt time.Time        `json:"recommendedAt"`
	UpdatedAt     time.Time        `json:"updatedAt"`
}

// previous is how a title stood when recommended before being delayed.
type previous struct {
	Rating        float64   `json:"rating"`
	Votes         int       `json:"votes"`
	RecommendedAt time.Time `json:"recommendedAt"`
}

func toJSON(sr media.SavedRecommendation) recommendation {
	rec := recommendation{
		IMDbID:        sr.IMDbID,
		Kind:          sr.Kind.String(),
		Status:        string(sr.Status),
		Title:         sr.Name,
		Year:          sr.Year,
		Overview:      sr.Overview,
		PosterURL:     sr.PosterURL,
		Genres:        orEmpty(sr.Genres),
		From:          sr.From,
		IMDbURL:       sr.Link,
		Rating:        sr.Rating,
		Votes:         sr.Votes,
		Rank:          sr.Rank,
		Language:      sr.Language,
		Cast:          orEmpty(sr.Cast),
		Streaming:     sr.Streaming,
		LibraryURL:    sr.LibraryURL,
		RecommendedAt: sr.RecommendedAt,
		UpdatedAt:     sr.UpdatedAt,
	}
	if d := sr.Delayed; d != nil {
		rec.Previous = &previous{Rating: d.Rating, Votes: d.Votes, RecommendedAt: d.RecommendedAt}
	}
	return rec
}

// settingsJSON is the JSON form of the settings. Credentials are left out:
// Secrets tells which are set instead.
type settingsJSON struct {
	Settings settings.Settings `json:"settings"`
	Secrets  map[string]bool   `json:"secrets"`
	// Problems tells what keeps the settings from being used, by field.
	Problems settings.Problems `json:"problems"`
}

func settingsToJSON(st settings.Settings) settingsJSON {
	redacted, secrets := st.Redacted()
	problems := settings.Problems{}
	if _, err := st.Config(); err != nil {
		problems, _ = errors.AsType[settings.Problems](err)
	}
	return settingsJSON{Settings: redacted, Secrets: secrets, Problems: problems}
}

// status is the JSON form of a tracker.Status.
type status struct {
	Configured bool       `json:"configured"`
	Running    bool       `json:"running"`
	Last       *runStatus `json:"last,omitempty"`
	Next       *time.Time `json:"next,omitempty"`
}

type runStatus struct {
	StartedAt time.Time `json:"startedAt"`
	EndedAt   time.Time `json:"endedAt"`
	New       int       `json:"new"`
	Error     string    `json:"error,omitempty"`
}

func statusToJSON(ts tracker.Status) status {
	st := status{Configured: ts.Configured, Running: ts.Running}
	if l := ts.Last; l != nil {
		st.Last = &runStatus{StartedAt: l.StartedAt, EndedAt: l.EndedAt, New: l.New}
		if l.Err != nil {
			st.Last.Error = l.Err.Error()
		}
	}
	if !ts.Next.IsZero() {
		st.Next = &ts.Next
	}
	return st
}

func orEmpty(items []string) []string {
	if items == nil {
		return []string{}
	}
	return items
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	// A failed write means the client went away: there is nothing to do.
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// writeProblems replies with the problems err holds, by field, if it holds
// any, and reports whether it did.
func writeProblems(w http.ResponseWriter, err error) bool {
	problems, ok := errors.AsType[settings.Problems](err)
	if !ok {
		return false
	}
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
		"error":    "Some settings are missing or invalid",
		"problems": problems,
	})
	return true
}

// decodeBody decodes the JSON body of r into v. When it can't, it replies with
// an error and returns false.
func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	// Browsers send JSON to another site only if CORS, which pickarr doesn't
	// allow, lets them: other sites can't make these requests.
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "expected a JSON body")
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON: "+err.Error())
		return false
	}
	return true
}

func withHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

// spa serves the built web UI. Paths that aren't files in assets get
// index.html, so the UI can route /later and /history itself.
func spa(assets fs.FS) (http.Handler, error) {
	index, err := fs.ReadFile(assets, "index.html")
	if err != nil {
		return nil, fmt.Errorf("server: loading the web UI: %w", err)
	}
	files := http.FileServerFS(assets)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if info, err := fs.Stat(assets, name); err == nil && info.Mode().IsRegular() && name != "index.html" {
			if strings.HasPrefix(name, "assets/") {
				// Vite names assets after their content.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			files.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	}), nil
}
