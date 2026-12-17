// Package media defines the types shared across pickarr: what is popular,
// what is already in the library and what gets recommended.
package media

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
)

// Kind distinguishes movies, managed by Radarr, from TV shows, managed by
// Sonarr.
type Kind int

const (
	Movie Kind = iota
	TVShow
)

// String returns a stable identifier for k, suitable for storage and logs.
func (k Kind) String() string {
	switch k {
	case Movie:
		return "movie"
	case TVShow:
		return "tv"
	default:
		return "unknown"
	}
}

// ParseKind returns the Kind whose String is s.
func ParseKind(s string) (Kind, error) {
	switch s {
	case "movie":
		return Movie, nil
	case "tv":
		return TVShow, nil
	default:
		return 0, fmt.Errorf("unknown kind %q", s)
	}
}

// Popular is an entry of a popularity chart, or a title looked up on its own.
type Popular struct {
	IMDbID string
	Title  string
	Year   int
	Link   string
	Rating float64
	Votes  int
	// Rank is the position in the chart, or 0 for a title out of it.
	Rank int
}

// Title is a movie or TV show as described by Radarr or Sonarr.
type Title struct {
	IMDbID    string
	Name      string
	Overview  string
	Year      int
	PosterURL string
	Genres    []string
	// From is the studio of a movie or the network of a TV show.
	From string
}

// Recommendation is a popular title, enriched with the details needed to
// present it.
type Recommendation struct {
	Title
	Link   string
	Rating float64
	Votes  int
	Rank   int
	// Language is the ISO 639-1 code of the original language.
	Language string
	// Cast is ordered by popularity, most popular first.
	Cast []string
	// Delayed is set when the title is recommended again after its
	// recommendation was delayed, and tells how it stood the previous time.
	Delayed *Delayed
	// Streaming tells where the title could be streamed when it was
	// recommended, if that is known.
	Streaming *Streaming
}

// Streaming tells where a title can be streamed in a country. It is stored
// as JSON: its field names must not change.
type Streaming struct {
	// Region is the ISO 3166-1 code of the country.
	Region string `json:"region"`
	// Services is empty when the title cannot be streamed there. The most
	// prominent come first.
	Services []StreamingService `json:"services"`
	// Link leads to a page listing every way to watch the title there.
	Link string `json:"link"`
	// CheckedAt is when the services were looked up.
	CheckedAt time.Time `json:"checkedAt,omitzero"`
}

// StreamingService is a service a title can be streamed on, by subscription,
// with ads or for free.
type StreamingService struct {
	Name    string `json:"name"`
	LogoURL string `json:"logoUrl"`
}

// Status is where a recommendation stands. Statuses are stored in the
// database: their values must not change.
type Status string

const (
	// StatusSent is a recommendation sent and awaiting a decision.
	StatusSent Status = "sent"
	// StatusBlocked is a recommendation never sent, because its title is in
	// a blacklisted language.
	StatusBlocked Status = "blocked"
	// StatusDelayed is a recommendation whose decision was put off: its title
	// is recommended again once Requirements.Due.
	StatusDelayed Status = "delayed"
	// StatusDismissed is a recommendation turned down: its title is never
	// recommended again.
	StatusDismissed Status = "dismissed"
	// StatusAdded is a recommendation whose title was added to its library.
	StatusAdded Status = "added"
)

// SavedRecommendation is a recommendation as recorded, along with what was
// decided about it.
type SavedRecommendation struct {
	Recommendation
	Kind   Kind
	Status Status
	// RecommendedAt is when the title was last recommended, and UpdatedAt
	// when its recommendation last changed.
	RecommendedAt time.Time
	UpdatedAt     time.Time
	// LibraryURL is the page of the title in its library, once added.
	LibraryURL string
}

// Delayed is how a title whose recommendation was delayed stood when it was
// last recommended.
type Delayed struct {
	Rating        float64
	Votes         int
	RecommendedAt time.Time
}

// Requirements are the criteria a popular title must meet to be recommended.
type Requirements struct {
	MinYear   int
	MinVotes  int
	MinRating float64
	// LanguageBlacklist holds lower case ISO 639-1 codes.
	LanguageBlacklist []string

	// DelayVotes is how many votes a delayed title must gain, and
	// DelayPeriod how long it must wait, after it was last recommended to be
	// recommended again. When DelayGrowth is not 0, a title whose votes would
	// grow by that share with fewer votes than DelayVotes needs only those:
	// a few thousand votes more say much of a title that had just as many,
	// little of one that had hundreds of thousands.
	DelayVotes  int
	DelayGrowth float64
	DelayPeriod time.Duration
}

// Match reports whether p meets the year, votes and rating requirements.
func (r Requirements) Match(p Popular) bool {
	return p.Year >= r.MinYear && p.Votes >= r.MinVotes && p.Rating >= r.MinRating
}

// Blocks reports whether titles in the given language must not be
// recommended.
func (r Requirements) Blocks(language string) bool {
	return slices.Contains(r.LanguageBlacklist, strings.ToLower(language))
}

// Due reports whether a delayed title, which stood as d when it was last
// recommended and now stands as p, has gained enough votes and waited long
// enough to be recommended again. It must still Match as well.
func (r Requirements) Due(d Delayed, p Popular, now time.Time) bool {
	needed := r.DelayVotes
	if r.DelayGrowth > 0 {
		needed = min(needed, int(math.Ceil(float64(d.Votes)*r.DelayGrowth)))
	}
	return p.Votes >= d.Votes+needed && now.Sub(d.RecommendedAt) >= r.DelayPeriod
}
