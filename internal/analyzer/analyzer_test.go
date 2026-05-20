package analyzer_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/hjiang/ghstats/internal/analyzer"
	gh "github.com/hjiang/ghstats/internal/github"
)

func tm(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return v
}

// findUser returns the UserReport with the given login, or fails the
// test. Replaces the repeated "for/continue/return; t.Fatal('not found')"
// idiom that several percentile/language tests would otherwise use.
func findUser(t *testing.T, rep analyzer.Report, login string) analyzer.UserReport {
	t.Helper()
	for _, u := range rep.Users {
		if u.Login == login {
			return u
		}
	}
	t.Fatalf("user %q not in Report.Users", login)
	return analyzer.UserReport{}
}

// twoUsersThreeReposMixedPRStates is the workhorse fixture used by
// several tests. Build it fresh each time to avoid cross-test mutation.
func twoUsersThreeReposMixedPRStates(t *testing.T) analyzer.RawData {
	return analyzer.RawData{
		Org:  "acme",
		From: tm(t, "2025-01-01T00:00:00Z"),
		To:   tm(t, "2026-01-01T00:00:00Z"),

		Members: []gh.User{
			{Login: "alice"},
			{Login: "bob"},
			{Login: "carol-no-activity"},
			{Login: "dependabot", IsBot: true},
		},
		Repos: []gh.Repo{
			{Name: "api"},
			{Name: "web"},
			{Name: "docs", IsArchived: true},
		},
		PRsByRepo: map[string][]gh.PR{
			"api": {
				{
					Repo: "api", Number: 1, Author: "alice", State: gh.PRStateMerged,
					CreatedAt:     tm(t, "2025-03-01T10:00:00Z"),
					MergedAt:      tm(t, "2025-03-03T10:00:00Z"), // TTM=48h
					FirstReviewAt: tm(t, "2025-03-01T22:00:00Z"), // TTFR=12h
					Additions:     100, Deletions: 10,
					ReviewersByLogin: []string{"bob"},
				},
				{
					Repo: "api", Number: 2, Author: "alice", State: gh.PRStateMerged,
					CreatedAt: tm(t, "2025-04-01T10:00:00Z"),
					MergedAt:  tm(t, "2025-04-02T10:00:00Z"), // TTM=24h
					// never reviewed — excluded from TTFR.
					Additions: 50, Deletions: 5,
				},
				{
					Repo: "api", Number: 3, Author: "bob", State: gh.PRStateClosed,
					CreatedAt: tm(t, "2025-05-01T10:00:00Z"),
					ClosedAt:  tm(t, "2025-05-02T10:00:00Z"),
					Additions: 10, Deletions: 1,
				},
			},
			"web": {
				{
					Repo: "web", Number: 1, Author: "bob", State: gh.PRStateMerged,
					CreatedAt:     tm(t, "2025-06-01T10:00:00Z"),
					MergedAt:      tm(t, "2025-06-11T10:00:00Z"), // TTM=10d
					FirstReviewAt: tm(t, "2025-06-02T10:00:00Z"), // TTFR=24h
					Additions:     200, Deletions: 20,
					ReviewersByLogin: []string{"alice"},
				},
				{
					Repo: "web", Number: 2, Author: "alice", State: gh.PRStateOpen,
					CreatedAt: tm(t, "2025-12-01T10:00:00Z"),
					Additions: 30, Deletions: 3,
				},
			},
			"docs": {},
		},
		CommitsByRepo: map[string][]gh.Commit{
			"api": {
				{Repo: "api", SHA: "a1", Author: "alice", CommittedAt: tm(t, "2025-03-01T10:00:00Z")},
				{Repo: "api", SHA: "a2", Author: "alice", CommittedAt: tm(t, "2025-04-01T10:00:00Z")},
				{Repo: "api", SHA: "b1", Author: "bob", CommittedAt: tm(t, "2025-05-01T10:00:00Z")},
			},
			"web": {
				{Repo: "web", SHA: "b2", Author: "bob", CommittedAt: tm(t, "2025-06-01T10:00:00Z")},
				{Repo: "web", SHA: "a3", Author: "alice", CommittedAt: tm(t, "2025-12-01T10:00:00Z")},
			},
			"docs": {},
		},
		LanguagesByRepo: map[string]map[string]int64{
			"api":  {"Go": 10000, "Shell": 500},
			"web":  {"TypeScript": 8000, "CSS": 2000},
			"docs": {"Markdown": 1000},
		},
	}
}

// --- Totals -----------------------------------------------------------

func TestAnalyze_OrgTotals(t *testing.T) {
	t.Parallel()
	rep := analyzer.Analyze(twoUsersThreeReposMixedPRStates(t))

	want := analyzer.Totals{
		Commits:          5,
		PRsOpened:        5, // every PR was created in window
		PRsMerged:        3,
		PRsClosed:        1,
		ReviewsSubmitted: 2, // bob reviewed api#1, alice reviewed web#1
		LinesAdded:       390,
		LinesRemoved:     39,
		ActiveDevelopers: 2, // alice + bob; carol inactive, dependabot bot
	}
	// Languages is verified separately by TestAnalyze_LanguagesScopedToContributedRepos.
	got := rep.Totals
	got.Languages = nil
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Totals mismatch:\n got  = %+v\n want = %+v", got, want)
	}
}

// --- Active developer set --------------------------------------------

func TestAnalyze_BotsAreFiltered(t *testing.T) {
	t.Parallel()
	rep := analyzer.Analyze(twoUsersThreeReposMixedPRStates(t))
	for _, u := range rep.Users {
		if u.Login == "dependabot" {
			t.Fatalf("dependabot should be filtered, got %+v", u)
		}
	}
}

func TestAnalyze_InactiveMemberOmitted(t *testing.T) {
	t.Parallel()
	rep := analyzer.Analyze(twoUsersThreeReposMixedPRStates(t))
	for _, u := range rep.Users {
		if u.Login == "carol-no-activity" {
			t.Fatalf("carol should be omitted from active developers")
		}
	}
}

func TestAnalyze_UsersSortedByLogin(t *testing.T) {
	t.Parallel()
	rep := analyzer.Analyze(twoUsersThreeReposMixedPRStates(t))
	if len(rep.Users) != 2 {
		t.Fatalf("len(Users) = %d, want 2", len(rep.Users))
	}
	if rep.Users[0].Login != "alice" || rep.Users[1].Login != "bob" {
		t.Fatalf("Users = %q, %q; want alice, bob",
			rep.Users[0].Login, rep.Users[1].Login)
	}
}

// --- Per-user counters -----------------------------------------------

func TestAnalyze_PerUserCounters(t *testing.T) {
	t.Parallel()
	rep := analyzer.Analyze(twoUsersThreeReposMixedPRStates(t))
	alice := findUser(t, rep, "alice")
	if alice.Commits != 3 {
		t.Errorf("alice.Commits = %d, want 3", alice.Commits)
	}
	if alice.PRsOpened != 3 {
		t.Errorf("alice.PRsOpened = %d, want 3", alice.PRsOpened)
	}
	if alice.PRsMerged != 2 {
		t.Errorf("alice.PRsMerged = %d, want 2", alice.PRsMerged)
	}
	if alice.ReviewsSubmitted != 1 {
		t.Errorf("alice.ReviewsSubmitted = %d, want 1", alice.ReviewsSubmitted)
	}
	if alice.LinesAdded != 180 || alice.LinesRemoved != 18 {
		t.Errorf("alice lines: +%d -%d, want +180 -18", alice.LinesAdded, alice.LinesRemoved)
	}

	bob := findUser(t, rep, "bob")
	if bob.Commits != 2 {
		t.Errorf("bob.Commits = %d, want 2", bob.Commits)
	}
	if bob.PRsOpened != 2 || bob.PRsMerged != 1 || bob.PRsClosed != 1 {
		t.Errorf("bob PR counts: opened=%d merged=%d closed=%d; want 2/1/1",
			bob.PRsOpened, bob.PRsMerged, bob.PRsClosed)
	}
	if bob.ReviewsSubmitted != 1 {
		t.Errorf("bob.ReviewsSubmitted = %d, want 1", bob.ReviewsSubmitted)
	}
}

// --- Percentiles ------------------------------------------------------

// alice has 2 merged PRs (TTM 48h and 24h). Median of [24,48] = 36h.
// p90 of two samples = the larger one (48h) under nearest-rank.
func TestAnalyze_PercentilesAlice(t *testing.T) {
	t.Parallel()
	rep := analyzer.Analyze(twoUsersThreeReposMixedPRStates(t))
	u := findUser(t, rep, "alice")
	if u.MedianTimeToMerge != 36*time.Hour {
		t.Errorf("alice median TTM = %v, want 36h", u.MedianTimeToMerge)
	}
	if u.P90TimeToMerge != 48*time.Hour {
		t.Errorf("alice p90 TTM = %v, want 48h", u.P90TimeToMerge)
	}
	// only 1 reviewed PR (api#1, TTFR 12h)
	if u.MedianTimeToFirstReview != 12*time.Hour {
		t.Errorf("alice median TTFR = %v, want 12h", u.MedianTimeToFirstReview)
	}
	if u.P90TimeToFirstReview != 12*time.Hour {
		t.Errorf("alice p90 TTFR = %v, want 12h", u.P90TimeToFirstReview)
	}
}

func TestAnalyze_ZeroMergedPRsGivesZeroPercentiles(t *testing.T) {
	t.Parallel()
	raw := analyzer.RawData{
		Org:     "acme",
		From:    tm(t, "2025-01-01T00:00:00Z"),
		To:      tm(t, "2026-01-01T00:00:00Z"),
		Members: []gh.User{{Login: "dave"}},
		Repos:   []gh.Repo{{Name: "api"}},
		PRsByRepo: map[string][]gh.PR{
			"api": {{
				Repo: "api", Number: 1, Author: "dave", State: gh.PRStateOpen,
				CreatedAt: tm(t, "2025-06-01T10:00:00Z"),
				Additions: 1,
			}},
		},
		CommitsByRepo:   map[string][]gh.Commit{"api": nil},
		LanguagesByRepo: map[string]map[string]int64{"api": {"Go": 1}},
	}
	rep := analyzer.Analyze(raw)
	if len(rep.Users) != 1 {
		t.Fatalf("len(Users) = %d, want 1", len(rep.Users))
	}
	u := rep.Users[0]
	if u.MedianTimeToMerge != 0 || u.P90TimeToMerge != 0 {
		t.Errorf("TTM should be zero: median=%v p90=%v", u.MedianTimeToMerge, u.P90TimeToMerge)
	}
	if u.MedianTimeToFirstReview != 0 || u.P90TimeToFirstReview != 0 {
		t.Errorf("TTFR should be zero")
	}
}

// --- Active-day calc: timezone edge ----------------------------------

// A user opens a PR at 23:30 UTC and receives its first review at
// 00:30 UTC next day — must count as TWO active days (PR-open day +
// review-day for the *reviewer*). For the *author*, the PR opening
// counts as one active day; the next-day review doesn't credit the
// author.
func TestAnalyze_ActiveDays_CrossesUTCMidnight(t *testing.T) {
	t.Parallel()
	raw := analyzer.RawData{
		Org:     "acme",
		From:    tm(t, "2025-01-01T00:00:00Z"),
		To:      tm(t, "2026-01-01T00:00:00Z"),
		Members: []gh.User{{Login: "eve"}, {Login: "frank"}},
		Repos:   []gh.Repo{{Name: "api"}},
		PRsByRepo: map[string][]gh.PR{
			"api": {{
				Repo: "api", Number: 1, Author: "eve", State: gh.PRStateOpen,
				CreatedAt:        tm(t, "2025-06-30T23:30:00Z"),
				FirstReviewAt:    tm(t, "2025-07-01T00:30:00Z"),
				ReviewersByLogin: []string{"frank"},
				Additions:        1,
			}},
		},
		CommitsByRepo:   map[string][]gh.Commit{"api": nil},
		LanguagesByRepo: map[string]map[string]int64{"api": {"Go": 1}},
	}
	rep := analyzer.Analyze(raw)
	if got := findUser(t, rep, "eve").ActiveDays; got != 1 {
		t.Errorf("eve.ActiveDays = %d, want 1 (opened a PR on one UTC day)", got)
	}
	if got := findUser(t, rep, "frank").ActiveDays; got != 1 {
		t.Errorf("frank.ActiveDays = %d, want 1 (reviewed on one UTC day, the next)", got)
	}
}

// --- Language weighting -----------------------------------------------

// alice contributed to api and web; her Languages aggregate must
// include Go+Shell+TypeScript+CSS. docs is archived and she didn't
// contribute, so Markdown is excluded.
func TestAnalyze_LanguagesScopedToContributedRepos(t *testing.T) {
	t.Parallel()
	rep := analyzer.Analyze(twoUsersThreeReposMixedPRStates(t))
	u := findUser(t, rep, "alice")
	if _, ok := u.Languages["Markdown"]; ok {
		t.Errorf("alice.Languages must NOT include Markdown (no contribution to docs)")
	}
	for _, lang := range []string{"Go", "Shell", "TypeScript", "CSS"} {
		if u.Languages[lang] == 0 {
			t.Errorf("alice.Languages[%q] = 0, want > 0", lang)
		}
	}
}

// --- Repo summaries ---------------------------------------------------

func TestAnalyze_TimelineBasics(t *testing.T) {
	t.Parallel()
	from := tm(t, "2025-01-01T00:00:00Z")
	to := tm(t, "2026-01-01T00:00:00Z")
	raw := analyzer.RawData{
		Org: "acme", From: from, To: to,
		Members: []gh.User{{Login: "alice"}, {Login: "bob"}},
		Repos:   []gh.Repo{{Name: "api"}},
		PRsByRepo: map[string][]gh.PR{
			"api": {
				// Week 0 (Jan 1-7): merged in window
				{
					Repo: "api", Number: 1, Author: "alice", State: gh.PRStateMerged,
					CreatedAt: tm(t, "2025-01-03T10:00:00Z"), MergedAt: tm(t, "2025-01-04T10:00:00Z"), FirstReviewAt: tm(t, "2025-01-03T22:00:00Z"),
					Additions: 1, ReviewersByLogin: []string{"bob"},
				},
				// Week 2 (Jan 15-21): merged in window
				{
					Repo: "api", Number: 2, Author: "bob", State: gh.PRStateMerged,
					CreatedAt: tm(t, "2025-01-16T10:00:00Z"), MergedAt: tm(t, "2025-01-17T10:00:00Z"),
					Additions: 1,
				},
			},
		},
		CommitsByRepo: map[string][]gh.Commit{
			"api": {
				// Week 0
				{Repo: "api", SHA: "c1", Author: "alice", CommittedAt: tm(t, "2025-01-02T10:00:00Z")},
				// Week 2
				{Repo: "api", SHA: "c2", Author: "bob", CommittedAt: tm(t, "2025-01-16T10:00:00Z")},
			},
		},
		LanguagesByRepo: map[string]map[string]int64{"api": {"Go": 1}},
	}
	rep := analyzer.Analyze(raw)

	if len(rep.Timeline) == 0 {
		t.Fatal("Timeline is empty")
	}
	w0 := rep.Timeline[0]
	if w0.Commits != 1 || w0.PRsMerged != 1 || w0.Reviews != 1 || w0.ActiveDevs != 2 || w0.LinesAdded != 1 || w0.LinesRemoved != 0 {
		t.Errorf("week 0: commits=%d prs=%d reviews=%d devs=%d added=%d removed=%d; want 1/1/1/2/1/0",
			w0.Commits, w0.PRsMerged, w0.Reviews, w0.ActiveDevs, w0.LinesAdded, w0.LinesRemoved)
	}
	w2 := rep.Timeline[2]
	if w2.Commits != 1 || w2.PRsMerged != 1 || w2.Reviews != 0 || w2.ActiveDevs != 1 || w2.LinesAdded != 1 || w2.LinesRemoved != 0 {
		t.Errorf("week 2: commits=%d prs=%d reviews=%d devs=%d added=%d removed=%d; want 1/1/0/1/1/0",
			w2.Commits, w2.PRsMerged, w2.Reviews, w2.ActiveDevs, w2.LinesAdded, w2.LinesRemoved)
	}
	// Week 1 should be a zero-bucket with WeekStart correctly positioned.
	w1 := rep.Timeline[1]
	if w1.Commits != 0 || w1.PRsMerged != 0 || w1.Reviews != 0 || w1.ActiveDevs != 0 {
		t.Errorf("week 1 should be all-zero, got %+v", w1)
	}
	if !w1.WeekStart.Equal(tm(t, "2025-01-08T00:00:00Z")) {
		t.Errorf("week 1 WeekStart = %v, want 2025-01-08", w1.WeekStart)
	}
}

func TestAnalyze_TimelineBucketCount(t *testing.T) {
	t.Parallel()
	raw := analyzer.RawData{
		Org:             "acme",
		From:            tm(t, "2025-01-01T00:00:00Z"),
		To:              tm(t, "2025-01-10T00:00:00Z"), // 9 days = 2 buckets
		Members:         []gh.User{{Login: "a"}},
		Repos:           []gh.Repo{{Name: "x"}},
		PRsByRepo:       map[string][]gh.PR{"x": nil},
		CommitsByRepo:   map[string][]gh.Commit{"x": nil},
		LanguagesByRepo: map[string]map[string]int64{"x": nil},
	}
	rep := analyzer.Analyze(raw)
	if len(rep.Timeline) != 2 {
		t.Fatalf("9-day window → %d buckets, want 2", len(rep.Timeline))
	}
}

func TestAnalyze_RepoSummary_UniqueContributors(t *testing.T) {
	t.Parallel()
	rep := analyzer.Analyze(twoUsersThreeReposMixedPRStates(t))
	for _, r := range rep.Repos {
		if r.Name != "api" {
			continue
		}
		if r.UniqueContributors != 2 { // alice + bob
			t.Errorf("api.UniqueContributors = %d, want 2", r.UniqueContributors)
		}
		return
	}
	t.Fatal("api repo not found")
}
