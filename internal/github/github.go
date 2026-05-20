// Package github defines the data-unit contract between ghstats and
// any concrete GitHub client (GraphQL, REST, or a test fake).
//
// All time.Time values in this package are in UTC. All slices returned
// by Client methods are owned by the caller and safe to mutate.
package github

import (
	"context"
	"time"
)

// User is a GitHub account, either human or bot.
type User struct {
	Login string
	IsBot bool
}

// Repo identifies a repository within the queried organization.
//
// PushedAt is the timestamp of the most recent push to any branch. The
// runner uses it as a fast "is this repo even active?" check so it can
// skip the per-repo PR/commit/language fetches for dormant repos.
type Repo struct {
	Name       string
	IsFork     bool
	IsArchived bool
	PushedAt   time.Time
}

// PRState reflects the GitHub PR lifecycle.
type PRState string

const (
	PRStateOpen   PRState = "OPEN"
	PRStateMerged PRState = "MERGED"
	PRStateClosed PRState = "CLOSED" // closed without merge
)

// PR is a pull request snapshot relevant to productivity metrics. Only
// fields the analyzer actually uses are included; new fields will be
// added as analyzers need them.
type PR struct {
	Repo             string
	Number           int
	Author           string
	State            PRState
	CreatedAt        time.Time
	MergedAt         time.Time // zero if not merged
	ClosedAt         time.Time // zero if still open
	FirstReviewAt    time.Time // zero if never reviewed
	Additions        int
	Deletions        int
	ReviewersByLogin []string // distinct logins that submitted a review
}

// Commit is the minimal commit info the analyzer needs.
type Commit struct {
	Repo        string
	SHA         string
	Author      string
	CommittedAt time.Time
}

// Client is the data-unit contract. Concrete implementations handle
// pagination and rate limits internally.
//
// All methods MUST return values in deterministic order so cache keys
// and golden tests are stable: repos by name, PRs by (repo, number),
// commits by (repo, time, sha), users by login.
type Client interface {
	// ListMembers returns members of the organization.
	ListMembers(ctx context.Context, org string) ([]User, error)

	// ListRepos returns every repository owned by the organization,
	// including private and archived. Forks are included; callers filter.
	ListRepos(ctx context.Context, org string) ([]Repo, error)

	// ListPRs returns pull requests created in [from, to) on the repo.
	ListPRs(ctx context.Context, org, repo string, from, to time.Time) ([]PR, error)

	// ListCommits returns commits to the repo's default branch in [from, to).
	ListCommits(ctx context.Context, org, repo string, from, to time.Time) ([]Commit, error)

	// RepoLanguages returns the GitHub-detected language byte counts.
	RepoLanguages(ctx context.Context, org, repo string) (map[string]int64, error)
}
