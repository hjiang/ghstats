// Package analyzer turns raw GitHub data into a typed productivity
// Report. It is a pure function: no I/O, no clock, no network. The
// same input always produces the same output.
package analyzer

import (
	"time"

	gh "github.com/hjiang/ghstats/internal/github"
)

// RawData is everything the analyzer needs. The orchestrator builds it
// by fetching (and caching) via a github.Client.
type RawData struct {
	Org      string
	From, To time.Time // half-open window [From, To)

	Members         []gh.User
	Repos           []gh.Repo
	PRsByRepo       map[string][]gh.PR          // repo name -> PRs
	CommitsByRepo   map[string][]gh.Commit      // repo name -> commits
	LanguagesByRepo map[string]map[string]int64 // repo name -> lang -> bytes
}

// Report is the rendered output's data model.
type Report struct {
	Org      string
	From, To time.Time
	Repos    []RepoSummary
	Users    []UserReport // active developers only, sorted by Login
	Totals   Totals
	Timeline []TimelineBucket // weekly activity, oldest first; one bucket per 7-day slice of the window
}

// TimelineBucket is one 7-day slice of the report window. Buckets are
// window-relative (bucket 0 starts at Report.From) to keep the math
// independent of calendar week conventions and DST.
type TimelineBucket struct {
	WeekStart    time.Time
	Commits      int
	PRsMerged    int
	Reviews      int
	ActiveDevs   int // distinct contributors who committed/PRed/reviewed in this bucket
	LinesAdded   int // additions from PRs merged in this bucket
	LinesRemoved int // deletions from PRs merged in this bucket
}

// Totals are organization-wide sums for the window.
type Totals struct {
	Commits          int
	PRsOpened        int
	PRsMerged        int
	PRsClosed        int
	ReviewsSubmitted int
	LinesAdded       int
	LinesRemoved     int
	ActiveDevelopers int
	Languages        map[string]int64 // bytes, summed across all repos
}

// RepoSummary is per-repo aggregates.
type RepoSummary struct {
	Name               string
	IsFork             bool
	IsArchived         bool
	Commits            int
	PRsOpened          int
	PRsMerged          int
	PRsClosed          int
	LinesAdded         int
	LinesRemoved       int
	UniqueContributors int
}

// UserReport is per-developer aggregates. Inactive members are not
// included in Report.Users.
type UserReport struct {
	Login            string
	Commits          int
	PRsOpened        int
	PRsMerged        int
	PRsClosed        int
	ReviewsSubmitted int
	LinesAdded       int
	LinesRemoved     int

	// Percentiles are computed only over the user's *merged* PRs (for TTM)
	// and *reviewed* PRs (for TTFR). Zero duration means "no samples".
	MedianTimeToMerge       time.Duration
	P90TimeToMerge          time.Duration
	MedianTimeToFirstReview time.Duration
	P90TimeToFirstReview    time.Duration

	ActiveDays    int                // distinct UTC days with ≥1 contribution
	DailyActivity map[string]int     // ISO date "YYYY-MM-DD" -> contribution count
	Languages     map[string]int64   // bytes, weighted by repos the user contributed to
	TopRepos      []RepoContribution // sorted, top N by total contribution
}

// RepoContribution captures one user's footprint in one repo.
type RepoContribution struct {
	Repo    string
	Commits int
	PRs     int
	Reviews int
}
