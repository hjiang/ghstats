package github_test

import (
	"testing"
	"time"

	gh "github.com/hjiang/ghstats/internal/github"
)

func mustTime(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatalf("parse %q: %v", s, err)
	}
	return v
}

func TestFake_ListMembersSortedAndIsolated(t *testing.T) {
	t.Parallel()
	f := &gh.FakeClient{
		Members: map[string][]gh.User{
			"acme":  {{Login: "bob"}, {Login: "alice"}},
			"other": {{Login: "z"}},
		},
	}
	got, err := f.ListMembers(t.Context(), "acme")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Login != "alice" || got[1].Login != "bob" {
		t.Fatalf("got = %v, want [alice bob]", got)
	}
}

func TestFake_UnknownOrgIsAnError(t *testing.T) {
	t.Parallel()
	f := &gh.FakeClient{}
	if _, err := f.ListMembers(t.Context(), "ghost"); err == nil {
		t.Fatal("expected error for unknown org")
	}
}

func TestFake_ListPRsFiltersByCreatedAtHalfOpenInterval(t *testing.T) {
	t.Parallel()
	from := mustTime(t, "2025-01-01T00:00:00Z")
	to := mustTime(t, "2025-02-01T00:00:00Z") // exclusive

	f := &gh.FakeClient{
		PRs: map[string][]gh.PR{
			"acme/api": {
				{Repo: "api", Number: 1, CreatedAt: mustTime(t, "2024-12-31T23:59:59Z")}, // before
				{Repo: "api", Number: 2, CreatedAt: from},                                // inclusive
				{Repo: "api", Number: 3, CreatedAt: mustTime(t, "2025-01-15T12:00:00Z")}, // in
				{Repo: "api", Number: 4, CreatedAt: to},                                  // exclusive — must drop
				{Repo: "api", Number: 5, CreatedAt: mustTime(t, "2025-03-01T00:00:00Z")}, // after
			},
		},
	}
	got, err := f.ListPRs(t.Context(), "acme", "api", from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Number != 2 || got[1].Number != 3 {
		t.Fatalf("got numbers = %v, want [2 3]", numbers(got))
	}
}

func TestFake_RepoLanguagesReturnsCopy(t *testing.T) {
	t.Parallel()
	f := &gh.FakeClient{
		Languages: map[string]map[string]int64{
			"acme/api": {"Go": 100, "Shell": 5},
		},
	}
	got, err := f.RepoLanguages(t.Context(), "acme", "api")
	if err != nil {
		t.Fatal(err)
	}
	got["Go"] = 999 // mutate; original must be unaffected.
	again, _ := f.RepoLanguages(t.Context(), "acme", "api")
	if again["Go"] != 100 {
		t.Fatalf("fake leaked its internal map: got %d", again["Go"])
	}
}

func TestFake_RecordsCallsInOrder(t *testing.T) {
	t.Parallel()
	f := &gh.FakeClient{
		Members: map[string][]gh.User{"acme": nil},
		Repos:   map[string][]gh.Repo{"acme": nil},
	}
	_, _ = f.ListMembers(t.Context(), "acme")
	_, _ = f.ListRepos(t.Context(), "acme")
	if len(f.Calls) != 2 || f.Calls[0] != "ListMembers(acme)" || f.Calls[1] != "ListRepos(acme)" {
		t.Fatalf("calls = %v", f.Calls)
	}
}

func numbers(prs []gh.PR) []int {
	out := make([]int, len(prs))
	for i, p := range prs {
		out[i] = p.Number
	}
	return out
}
