package render_test

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/net/html"

	"github.com/hjiang/ghstats/internal/analyzer"
	"github.com/hjiang/ghstats/internal/render"
)

var update = flag.Bool("update", false, "update golden files")

func fixtureReport(t *testing.T) analyzer.Report {
	t.Helper()
	tm := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatalf("parse %q: %v", s, err)
		}
		return v
	}
	return analyzer.Report{
		Org:  "acme",
		From: tm("2025-05-20T00:00:00Z"),
		To:   tm("2026-05-20T00:00:00Z"),
		Repos: []analyzer.RepoSummary{
			{Name: "api", Commits: 50, PRsOpened: 12, PRsMerged: 10, PRsClosed: 1, LinesAdded: 1234, LinesRemoved: 567, UniqueContributors: 3},
			{Name: "web", Commits: 30, PRsOpened: 8, PRsMerged: 7, LinesAdded: 800, LinesRemoved: 200, UniqueContributors: 2},
		},
		Users: []analyzer.UserReport{
			{
				Login: "alice", Commits: 40, PRsOpened: 10, PRsMerged: 9, PRsClosed: 1,
				ReviewsSubmitted: 5, LinesAdded: 1000, LinesRemoved: 400,
				MedianTimeToMerge: 24 * time.Hour, P90TimeToMerge: 48 * time.Hour,
				MedianTimeToFirstReview: 6 * time.Hour, P90TimeToFirstReview: 12 * time.Hour,
				ActiveDays: 87,
				DailyActivity: map[string]int{
					"2025-06-01": 2, "2025-06-02": 1, "2025-12-15": 3,
				},
				Languages: map[string]int64{"Go": 10000, "TypeScript": 5000, "Shell": 500},
				TopRepos: []analyzer.RepoContribution{
					{Repo: "api", Commits: 30, PRs: 7, Reviews: 3},
					{Repo: "web", Commits: 10, PRs: 3, Reviews: 2},
				},
			},
			{
				Login: "bob", Commits: 20, PRsOpened: 5, PRsMerged: 4,
				ReviewsSubmitted: 7, LinesAdded: 500, LinesRemoved: 100,
				ActiveDays:    45,
				DailyActivity: map[string]int{"2025-07-01": 1},
				Languages:     map[string]int64{"Go": 3000},
				TopRepos:      []analyzer.RepoContribution{{Repo: "api", Commits: 20, PRs: 5, Reviews: 7}},
			},
		},
		Totals: analyzer.Totals{
			Commits: 80, PRsOpened: 20, PRsMerged: 17, PRsClosed: 1,
			ReviewsSubmitted: 12, LinesAdded: 2034, LinesRemoved: 667,
			ActiveDevelopers: 2,
			Languages:        map[string]int64{"Go": 13000, "TypeScript": 5000, "Shell": 500},
		},
	}
}

func TestRender_ProducesExpectedFiles(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := render.Render(fixtureReport(t), dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{
		"index.html",
		"users/alice.html",
		"users/bob.html",
		"assets/style.css",
	} {
		if _, err := os.Stat(filepath.Join(dir, p)); err != nil {
			t.Errorf("missing output %s: %v", p, err)
		}
	}
}

func TestRender_IndexContainsOrgAndUsers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := render.Render(fixtureReport(t), dir); err != nil {
		t.Fatal(err)
	}
	idx := readFile(t, filepath.Join(dir, "index.html"))
	for _, want := range []string{"acme", "alice", "bob", "Active Developers"} {
		if !strings.Contains(idx, want) {
			t.Errorf("index.html missing %q", want)
		}
	}
}

func TestRender_UserPageContainsMetrics(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := render.Render(fixtureReport(t), dir); err != nil {
		t.Fatal(err)
	}
	page := readFile(t, filepath.Join(dir, "users/alice.html"))
	for _, want := range []string{
		"alice",
		"Active Days",
		"87", // alice's active days
		"Go",
		"TypeScript",
		"api",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("alice page missing %q", want)
		}
	}
}

func TestRender_HTMLParses(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := render.Render(fixtureReport(t), dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"index.html", "users/alice.html"} {
		f, err := os.Open(filepath.Join(dir, p))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := html.Parse(f); err != nil {
			t.Errorf("html.Parse(%s): %v", p, err)
		}
		f.Close()
	}
}

func TestRender_NoUnsubstitutedTemplateMarkers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := render.Render(fixtureReport(t), dir); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"index.html", "users/alice.html"} {
		c := readFile(t, filepath.Join(dir, p))
		if strings.Contains(c, "{{") || strings.Contains(c, "}}") {
			t.Errorf("%s contains unsubstituted template markers", p)
		}
	}
}

func TestRender_GoldenIndex(t *testing.T) {
	// Not parallel: -update may write to testdata.
	dir := t.TempDir()
	if err := render.Render(fixtureReport(t), dir); err != nil {
		t.Fatal(err)
	}
	got := readFile(t, filepath.Join(dir, "index.html"))

	goldenPath := filepath.Join("testdata", "golden", "index.html")
	if *update {
		if err := os.MkdirAll(filepath.Dir(goldenPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(goldenPath, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want := readFile(t, goldenPath)
	if got != want {
		t.Errorf("index.html differs from golden; run with -update to refresh")
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}
