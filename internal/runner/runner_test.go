package runner_test

import (
	"strings"
	"testing"
	"time"

	"github.com/hjiang/ghstats/internal/cache"
	gh "github.com/hjiang/ghstats/internal/github"
	"github.com/hjiang/ghstats/internal/runner"
)

func tm(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return v
}

func newRunnerWithFake(t *testing.T) (*runner.Runner, *gh.FakeClient) {
	t.Helper()
	c, err := cache.Open(t.TempDir())
	if err != nil {
		t.Fatalf("cache.Open: %v", err)
	}
	fc := &gh.FakeClient{
		Members: map[string][]gh.User{
			"acme": {{Login: "alice"}, {Login: "bob"}},
		},
		Repos: map[string][]gh.Repo{
			"acme": {{Name: "api"}},
		},
		PRs: map[string][]gh.PR{
			"acme/api": {{
				Repo: "api", Number: 1, Author: "alice", State: gh.PRStateMerged,
				CreatedAt: tm(t, "2025-06-01T10:00:00Z"),
				MergedAt:  tm(t, "2025-06-02T10:00:00Z"),
				Additions: 10, Deletions: 1,
			}},
		},
		Commits: map[string][]gh.Commit{
			"acme/api": {{Repo: "api", SHA: "a1", Author: "alice", CommittedAt: tm(t, "2025-06-01T10:00:00Z")}},
		},
		Languages: map[string]map[string]int64{
			"acme/api": {"Go": 100},
		},
	}
	return &runner.Runner{Client: fc, Cache: c}, fc
}

func TestRunner_EndToEndProducesReport(t *testing.T) {
	t.Parallel()
	r, _ := newRunnerWithFake(t)
	rep, err := r.Run(t.Context(), "acme",
		tm(t, "2025-01-01T00:00:00Z"),
		tm(t, "2026-01-01T00:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	if rep.Org != "acme" {
		t.Errorf("Org = %q", rep.Org)
	}
	if rep.Totals.Commits != 1 || rep.Totals.PRsMerged != 1 {
		t.Errorf("totals = %+v", rep.Totals)
	}
	if len(rep.Users) != 1 || rep.Users[0].Login != "alice" {
		t.Errorf("users = %+v", rep.Users)
	}
}

func TestRunner_CachesAndAvoidsRefetch(t *testing.T) {
	t.Parallel()
	r, fc := newRunnerWithFake(t)
	from := tm(t, "2025-01-01T00:00:00Z")
	to := tm(t, "2026-01-01T00:00:00Z")

	if _, err := r.Run(t.Context(), "acme", from, to); err != nil {
		t.Fatal(err)
	}
	first := append([]string(nil), fc.Calls...)
	if len(first) == 0 {
		t.Fatal("expected at least one API call on cold run")
	}

	if _, err := r.Run(t.Context(), "acme", from, to); err != nil {
		t.Fatal(err)
	}
	if len(fc.Calls) != len(first) {
		t.Fatalf("second run made extra calls: %v", fc.Calls[len(first):])
	}
}

func TestRunner_ProgressFiresOnColdRunNotOnCacheHit(t *testing.T) {
	t.Parallel()
	r, _ := newRunnerWithFake(t)
	var lines []string
	r.Progress = func(s string) { lines = append(lines, s) }

	from := tm(t, "2025-01-01T00:00:00Z")
	to := tm(t, "2026-01-01T00:00:00Z")

	if _, err := r.Run(t.Context(), "acme", from, to); err != nil {
		t.Fatal(err)
	}
	coldCount := len(lines)
	if coldCount == 0 {
		t.Fatal("cold run produced no progress lines")
	}

	before := len(lines)
	if _, err := r.Run(t.Context(), "acme", from, to); err != nil {
		t.Fatal(err)
	}
	// Only the two summary lines ("N members", "N repos") should fire on a cache-hit re-run.
	warm := lines[before:]
	for _, l := range warm {
		if !strings.Contains(l, "members") && !strings.Contains(l, "repos") {
			t.Errorf("warm run emitted unexpected progress line: %q", l)
		}
	}
}

func TestRunner_RejectsInvertedWindow(t *testing.T) {
	t.Parallel()
	r, _ := newRunnerWithFake(t)
	_, err := r.Run(t.Context(), "acme",
		tm(t, "2026-01-01T00:00:00Z"),
		tm(t, "2025-01-01T00:00:00Z"))
	if err == nil || !strings.Contains(err.Error(), "must precede") {
		t.Fatalf("err = %v, want 'must precede' message", err)
	}
}
