package github

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"time"
)

// FakeClient is an in-memory Client for tests. Populate the exported
// fields, then pass it where a Client is expected.
//
// The fake validates that requested orgs/repos are known and returns
// an error otherwise — mirroring how a real GraphQL 404 would surface.
type FakeClient struct {
	Members   map[string][]User           // org -> users
	Repos     map[string][]Repo           // org -> repos
	PRs       map[string][]PR             // "org/repo" -> PRs (any time range)
	Commits   map[string][]Commit         // "org/repo" -> commits
	Languages map[string]map[string]int64 // "org/repo" -> lang->bytes

	// Calls records every method invocation in order; tests can assert
	// against it when they need to verify call patterns.
	Calls []string
}

func (f *FakeClient) record(format string, args ...any) {
	f.Calls = append(f.Calls, fmt.Sprintf(format, args...))
}

func (f *FakeClient) ListMembers(_ context.Context, org string) ([]User, error) {
	f.record("ListMembers(%s)", org)
	out, ok := f.Members[org]
	if !ok {
		return nil, fmt.Errorf("fake: unknown org %q", org)
	}
	out = slices.Clone(out)
	slices.SortFunc(out, func(a, b User) int { return cmp.Compare(a.Login, b.Login) })
	return out, nil
}

func (f *FakeClient) ListRepos(_ context.Context, org string) ([]Repo, error) {
	f.record("ListRepos(%s)", org)
	out, ok := f.Repos[org]
	if !ok {
		return nil, fmt.Errorf("fake: unknown org %q", org)
	}
	out = slices.Clone(out)
	slices.SortFunc(out, func(a, b Repo) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

func (f *FakeClient) ListPRs(_ context.Context, org, repo string, from, to time.Time) ([]PR, error) {
	f.record("ListPRs(%s/%s,%s,%s)", org, repo, from.Format(time.RFC3339), to.Format(time.RFC3339))
	all, ok := f.PRs[org+"/"+repo]
	if !ok {
		return nil, fmt.Errorf("fake: unknown repo %q in org %q", repo, org)
	}
	var out []PR
	for _, p := range all {
		if !p.CreatedAt.Before(from) && p.CreatedAt.Before(to) {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b PR) int {
		return cmp.Or(cmp.Compare(a.Repo, b.Repo), cmp.Compare(a.Number, b.Number))
	})
	return out, nil
}

func (f *FakeClient) ListCommits(_ context.Context, org, repo string, from, to time.Time) ([]Commit, error) {
	f.record("ListCommits(%s/%s,%s,%s)", org, repo, from.Format(time.RFC3339), to.Format(time.RFC3339))
	all, ok := f.Commits[org+"/"+repo]
	if !ok {
		return nil, fmt.Errorf("fake: unknown repo %q in org %q", repo, org)
	}
	var out []Commit
	for _, c := range all {
		if !c.CommittedAt.Before(from) && c.CommittedAt.Before(to) {
			out = append(out, c)
		}
	}
	slices.SortFunc(out, func(a, b Commit) int {
		return cmp.Or(
			cmp.Compare(a.Repo, b.Repo),
			a.CommittedAt.Compare(b.CommittedAt),
			cmp.Compare(a.SHA, b.SHA),
		)
	})
	return out, nil
}

func (f *FakeClient) RepoLanguages(_ context.Context, org, repo string) (map[string]int64, error) {
	f.record("RepoLanguages(%s/%s)", org, repo)
	out, ok := f.Languages[org+"/"+repo]
	if !ok {
		return nil, fmt.Errorf("fake: unknown repo %q in org %q", repo, org)
	}
	return maps.Clone(out), nil
}

// Compile-time check that FakeClient satisfies Client.
var _ Client = (*FakeClient)(nil)
