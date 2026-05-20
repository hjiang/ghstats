// Package runner orchestrates a single ghstats report: fetch via
// Client (with caching), feed into the analyzer, return a Report.
//
// The Runner owns no I/O of its own; everything is injected. This keeps
// the orchestration logic pure-flow and trivial to test.
package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/hjiang/ghstats/internal/analyzer"
	"github.com/hjiang/ghstats/internal/cache"
	gh "github.com/hjiang/ghstats/internal/github"
)

// Runner is the orchestration seam. Wire concrete dependencies in main;
// substitute fakes in tests.
type Runner struct {
	Client gh.Client
	Cache  *cache.Cache

	// Progress, if non-nil, is called with human-readable status
	// messages as work proceeds. Implementations typically write to
	// stderr. Cached steps are NOT reported — only actual fetches.
	Progress func(string)

	// ExcludeRepos is a set of repo names to exclude from all
	// metrics. Use for automated/bot repos (e.g. readme-sync) that
	// would otherwise distort productivity numbers.
	ExcludeRepos map[string]bool
}

func (r *Runner) report(format string, args ...any) {
	if r.Progress != nil {
		r.Progress(fmt.Sprintf(format, args...))
	}
}

// Run fetches everything needed for org over [from, to), caches it,
// runs the analyzer, and returns the Report.
//
// Precondition: from.Before(to). All times must be UTC.
func (r *Runner) Run(ctx context.Context, org string, from, to time.Time) (analyzer.Report, error) {
	if !from.Before(to) {
		return analyzer.Report{}, fmt.Errorf("runner: from (%v) must precede to (%v)", from, to)
	}

	raw, err := r.fetch(ctx, org, from, to)
	if err != nil {
		return analyzer.Report{}, err
	}
	return analyzer.Analyze(raw), nil
}

func (r *Runner) fetch(ctx context.Context, org string, from, to time.Time) (analyzer.RawData, error) {
	raw := analyzer.RawData{
		Org: org, From: from, To: to,
		PRsByRepo:       map[string][]gh.PR{},
		CommitsByRepo:   map[string][]gh.Commit{},
		LanguagesByRepo: map[string]map[string]int64{},
	}

	// Members
	if err := r.cachedProgress(
		ctx, "members", cacheKey(org, "members"),
		fmt.Sprintf("fetching members of %s", org),
		func() (any, error) { return r.Client.ListMembers(ctx, org) },
		&raw.Members,
	); err != nil {
		return raw, err
	}
	r.report("%d members", len(raw.Members))

	// Repos: fetch the full list (and cache it), then drop the ones
	// that haven't been pushed in the window. Dormant repos cost three
	// network calls each if left in, so this filter is a real time
	// saver on large orgs.
	var allRepos []gh.Repo
	if err := r.cachedProgress(
		ctx, "repos", cacheKey(org, "repos"),
		fmt.Sprintf("fetching repos of %s", org),
		func() (any, error) { return r.Client.ListRepos(ctx, org) },
		&allRepos,
	); err != nil {
		return raw, err
	}
	raw.Repos = activeRepos(allRepos, from)
	var dormant, excluded int
	if len(raw.Repos) < len(allRepos) {
		dormant = len(allRepos) - len(raw.Repos)
	}
	// Exclude explicitly-named repos before the per-repo fetch loop.
	if len(r.ExcludeRepos) > 0 {
		raw.Repos = excludeRepos(raw.Repos, r.ExcludeRepos)
		excluded = len(allRepos) - dormant - len(raw.Repos)
	}
	// Progress message.
	switch {
	case dormant > 0 && excluded > 0:
		r.report("%d repos (%d active, %d dormant, %d excluded)",
			len(allRepos), len(raw.Repos), dormant, excluded)
	case dormant > 0:
		r.report("%d repos (%d active in window, %d skipped as dormant)",
			len(allRepos), len(raw.Repos), dormant)
	case excluded > 0:
		r.report("%d repos (%d active, %d excluded)",
			len(allRepos), len(raw.Repos), excluded)
	default:
		r.report("%d repos", len(allRepos))
	}

	// Per-repo: PRs, Commits, Languages
	winKey := fmt.Sprintf("%s|%s", from.UTC().Format(time.RFC3339), to.UTC().Format(time.RFC3339))
	for i, repo := range raw.Repos {
		prefix := fmt.Sprintf("[%d/%d] %s", i+1, len(raw.Repos), repo.Name)

		var prs []gh.PR
		if err := r.cachedProgress(
			ctx, "prs", cacheKey(org, repo.Name, winKey),
			prefix+": PRs",
			func() (any, error) { return r.Client.ListPRs(ctx, org, repo.Name, from, to) },
			&prs,
		); err != nil {
			return raw, err
		}
		raw.PRsByRepo[repo.Name] = prs

		var commits []gh.Commit
		if err := r.cachedProgress(
			ctx, "commits", cacheKey(org, repo.Name, winKey),
			prefix+": commits",
			func() (any, error) { return r.Client.ListCommits(ctx, org, repo.Name, from, to) },
			&commits,
		); err != nil {
			return raw, err
		}
		raw.CommitsByRepo[repo.Name] = commits

		var langs map[string]int64
		if err := r.cachedProgress(
			ctx, "langs", cacheKey(org, repo.Name),
			prefix+": languages",
			func() (any, error) { return r.Client.RepoLanguages(ctx, org, repo.Name) },
			&langs,
		); err != nil {
			return raw, err
		}
		raw.LanguagesByRepo[repo.Name] = langs
	}

	return raw, nil
}

// cachedProgress wraps cache.GetOrFetch with a progress message that
// fires only when the underlying fetcher actually runs (cache miss).
// JSON is the on-disk format because it's language-stable across
// compiler versions and human-readable for debugging.
func (r *Runner) cachedProgress(
	ctx context.Context, namespace, key, msg string,
	fetch func() (any, error),
	out any,
) error {
	data, err := r.Cache.GetOrFetch(ctx, namespace, key, func() ([]byte, error) {
		r.report("%s", msg)
		v, err := fetch()
		if err != nil {
			return nil, err
		}
		return json.Marshal(v)
	})
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func cacheKey(parts ...string) string {
	return strings.Join(parts, "|")
}

// activeRepos drops repos whose most recent push predates the window
// start. A real repo always has a push timestamp, so a zero PushedAt
// means the field wasn't populated (e.g. older cached data) — in that
// case we keep the repo to avoid silently dropping it.
func activeRepos(repos []gh.Repo, from time.Time) []gh.Repo {
	out := make([]gh.Repo, 0, len(repos))
	for _, r := range repos {
		if r.PushedAt.IsZero() || !r.PushedAt.Before(from) {
			out = append(out, r)
		}
	}
	return out
}

func excludeRepos(repos []gh.Repo, exclude map[string]bool) []gh.Repo {
	out := make([]gh.Repo, 0, len(repos))
	for _, r := range repos {
		if !exclude[r.Name] {
			out = append(out, r)
		}
	}
	return out
}
