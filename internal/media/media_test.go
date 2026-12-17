package media

import (
	"testing"
	"time"
)

func TestRequirementsMatch(t *testing.T) {
	r := Requirements{MinYear: 2021, MinVotes: 3000, MinRating: 5.7}

	tests := []struct {
		name string
		p    Popular
		want bool
	}{
		{"meets all", Popular{Year: 2022, Votes: 5000, Rating: 7.1}, true},
		{"exactly at limits", Popular{Year: 2021, Votes: 3000, Rating: 5.7}, true},
		{"too old", Popular{Year: 2020, Votes: 5000, Rating: 7.1}, false},
		{"too few votes", Popular{Year: 2022, Votes: 2999, Rating: 7.1}, false},
		{"rating too low", Popular{Year: 2022, Votes: 5000, Rating: 5.6}, false},
		{"unknown year", Popular{Votes: 5000, Rating: 7.1}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := r.Match(tt.p); got != tt.want {
				t.Errorf("Match(%+v) = %v, want %v", tt.p, got, tt.want)
			}
		})
	}
}

func TestRequirementsBlocks(t *testing.T) {
	r := Requirements{LanguageBlacklist: []string{"hi", "ta"}}

	tests := []struct {
		language string
		want     bool
	}{
		{"hi", true},
		{"TA", true},
		{"en", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := r.Blocks(tt.language); got != tt.want {
			t.Errorf("Blocks(%q) = %v, want %v", tt.language, got, tt.want)
		}
	}
}

func TestKindString(t *testing.T) {
	// These values are stored in the database: they must not change.
	for kind, want := range map[Kind]string{Movie: "movie", TVShow: "tv", Kind(9): "unknown"} {
		if got := kind.String(); got != want {
			t.Errorf("Kind(%d).String() = %q, want %q", kind, got, want)
		}
	}
}

func TestRequirementsDue(t *testing.T) {
	r := Requirements{DelayVotes: 3000, DelayPeriod: 7 * 24 * time.Hour}
	grows := r
	grows.DelayGrowth = 0.5
	now := time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC)
	week := 7 * 24 * time.Hour

	tests := []struct {
		name    string
		r       Requirements
		delayed Delayed
		votes   int
		want    bool
	}{
		{"enough votes, long enough", r, Delayed{Votes: 5000, RecommendedAt: now.Add(-8 * 24 * time.Hour)}, 8100, true},
		{"exactly at limits", r, Delayed{Votes: 5000, RecommendedAt: now.Add(-week)}, 8000, true},
		{"too few new votes", r, Delayed{Votes: 5000, RecommendedAt: now.Add(-30 * 24 * time.Hour)}, 7999, false},
		{"too recent", r, Delayed{Votes: 5000, RecommendedAt: now.Add(-week + time.Minute)}, 50000, false},
		{"grown by half", grows, Delayed{Votes: 3001, RecommendedAt: now.Add(-week)}, 4502, true},
		{"grown by less than half", grows, Delayed{Votes: 3001, RecommendedAt: now.Add(-week)}, 4501, false},
		{"half is more than the votes", grows, Delayed{Votes: 72000, RecommendedAt: now.Add(-week)}, 75000, true},
		{"grown by half, too recent", grows, Delayed{Votes: 3000, RecommendedAt: now.Add(-week + time.Minute)}, 9000, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.r.Due(tt.delayed, Popular{Votes: tt.votes}, now); got != tt.want {
				t.Errorf("Due(%+v, %d votes) = %v, want %v", tt.delayed, tt.votes, got, tt.want)
			}
		})
	}
}
