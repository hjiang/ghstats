package github

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/shurcooL/githubv4"
	"golang.org/x/oauth2"

	"github.com/hjiang/ghstats/internal/httpx"
)

// pageInfo is the GraphQL pagination block shared by every connection.
// Hoisted to package level so each query embeds the same type instead
// of redeclaring the shape inline.
type pageInfo struct {
	HasNextPage githubv4.Boolean
	EndCursor   githubv4.String
}

// RealClient is the production github.Client backed by the GitHub
// GraphQL API (v4) for everything except RepoLanguages, which uses the
// REST endpoint /repos/{owner}/{repo}/languages.
//
// Construct with NewRealClient.
type RealClient struct {
	gql  *githubv4.Client
	rest *http.Client
}

// NewRealClient wires up an authenticated HTTP client with retry
// middleware and returns a RealClient.
func NewRealClient(ctx context.Context, token string) *RealClient {
	src := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})
	oauthClient := oauth2.NewClient(ctx, src)

	// Layer retry middleware on top of the oauth transport.
	oauthClient.Transport = &httpx.RetryTransport{Base: oauthClient.Transport}

	return &RealClient{
		gql:  githubv4.NewClient(oauthClient),
		rest: oauthClient,
	}
}

// --- ListMembers -----------------------------------------------------

func (c *RealClient) ListMembers(ctx context.Context, org string) ([]User, error) {
	var q struct {
		Organization struct {
			MembersWithRole struct {
				Nodes []struct {
					Login githubv4.String
				}
				PageInfo pageInfo
			} `graphql:"membersWithRole(first: 100, after: $cursor)"`
		} `graphql:"organization(login: $org)"`
	}
	vars := map[string]any{
		"org":    githubv4.String(org),
		"cursor": (*githubv4.String)(nil),
	}
	var out []User
	for {
		if err := c.gql.Query(ctx, &q, vars); err != nil {
			return nil, fmt.Errorf("ListMembers: %w", err)
		}
		for _, n := range q.Organization.MembersWithRole.Nodes {
			out = append(out, User{Login: string(n.Login)})
		}
		if !bool(q.Organization.MembersWithRole.PageInfo.HasNextPage) {
			break
		}
		vars["cursor"] = githubv4.NewString(q.Organization.MembersWithRole.PageInfo.EndCursor)
	}
	slices.SortFunc(out, func(a, b User) int { return cmp.Compare(a.Login, b.Login) })
	return out, nil
}

// --- ListRepos -------------------------------------------------------

func (c *RealClient) ListRepos(ctx context.Context, org string) ([]Repo, error) {
	var q struct {
		Organization struct {
			Repositories struct {
				Nodes []struct {
					Name       githubv4.String
					IsFork     githubv4.Boolean
					IsArchived githubv4.Boolean
					PushedAt   githubv4.DateTime
				}
				PageInfo pageInfo
			} `graphql:"repositories(first: 100, after: $cursor, ownerAffiliations: OWNER)"`
		} `graphql:"organization(login: $org)"`
	}
	vars := map[string]any{
		"org":    githubv4.String(org),
		"cursor": (*githubv4.String)(nil),
	}
	var out []Repo
	for {
		if err := c.gql.Query(ctx, &q, vars); err != nil {
			return nil, fmt.Errorf("ListRepos: %w", err)
		}
		for _, n := range q.Organization.Repositories.Nodes {
			out = append(out, Repo{
				Name:       string(n.Name),
				IsFork:     bool(n.IsFork),
				IsArchived: bool(n.IsArchived),
				PushedAt:   n.PushedAt.Time,
			})
		}
		if !bool(q.Organization.Repositories.PageInfo.HasNextPage) {
			break
		}
		vars["cursor"] = githubv4.NewString(q.Organization.Repositories.PageInfo.EndCursor)
	}
	slices.SortFunc(out, func(a, b Repo) int { return cmp.Compare(a.Name, b.Name) })
	return out, nil
}

// --- ListPRs ---------------------------------------------------------

func (c *RealClient) ListPRs(ctx context.Context, org, repo string, from, to time.Time) ([]PR, error) {
	// PRs are queried newest-first by createdAt. We page until the
	// oldest PR on a page predates `from`, then stop.
	var q struct {
		Repository struct {
			PullRequests struct {
				Nodes []struct {
					Number    githubv4.Int
					CreatedAt githubv4.DateTime
					MergedAt  *githubv4.DateTime
					ClosedAt  *githubv4.DateTime
					Merged    githubv4.Boolean
					State     githubv4.String
					Additions githubv4.Int
					Deletions githubv4.Int
					Author    *struct {
						Login githubv4.String
					}
					Reviews struct {
						Nodes []struct {
							SubmittedAt githubv4.DateTime
							Author      *struct {
								Login githubv4.String
							}
						}
					} `graphql:"reviews(first: 100)"`
				}
				PageInfo pageInfo
			} `graphql:"pullRequests(first: 50, after: $cursor, orderBy: {field: CREATED_AT, direction: DESC})"`
		} `graphql:"repository(owner: $org, name: $repo)"`
	}
	vars := map[string]any{
		"org":    githubv4.String(org),
		"repo":   githubv4.String(repo),
		"cursor": (*githubv4.String)(nil),
	}
	var out []PR
pages:
	for {
		if err := c.gql.Query(ctx, &q, vars); err != nil {
			return nil, fmt.Errorf("ListPRs %s/%s: %w", org, repo, err)
		}
		for _, n := range q.Repository.PullRequests.Nodes {
			created := n.CreatedAt.Time
			if created.Before(from) {
				break pages
			}
			if !created.Before(to) {
				continue // newer than window
			}
			pr := PR{
				Repo:      repo,
				Number:    int(n.Number),
				CreatedAt: created,
				Additions: int(n.Additions),
				Deletions: int(n.Deletions),
			}
			if n.Author != nil {
				pr.Author = string(n.Author.Login)
			}
			switch {
			case bool(n.Merged):
				pr.State = PRStateMerged
				if n.MergedAt != nil {
					pr.MergedAt = n.MergedAt.Time
				}
			case string(n.State) == "CLOSED":
				pr.State = PRStateClosed
				if n.ClosedAt != nil {
					pr.ClosedAt = n.ClosedAt.Time
				}
			default:
				pr.State = PRStateOpen
			}

			// Reviews: take earliest submittedAt; collect distinct reviewers.
			seen := map[string]bool{}
			for _, rv := range n.Reviews.Nodes {
				if rv.Author == nil {
					continue
				}
				login := string(rv.Author.Login)
				if !seen[login] {
					seen[login] = true
					pr.ReviewersByLogin = append(pr.ReviewersByLogin, login)
				}
				if pr.FirstReviewAt.IsZero() || rv.SubmittedAt.Time.Before(pr.FirstReviewAt) {
					pr.FirstReviewAt = rv.SubmittedAt.Time
				}
			}
			slices.Sort(pr.ReviewersByLogin)
			out = append(out, pr)
		}
		if !bool(q.Repository.PullRequests.PageInfo.HasNextPage) {
			break
		}
		vars["cursor"] = githubv4.NewString(q.Repository.PullRequests.PageInfo.EndCursor)
	}
	slices.SortFunc(out, func(a, b PR) int { return cmp.Compare(a.Number, b.Number) })
	return out, nil
}

// --- ListCommits -----------------------------------------------------

func (c *RealClient) ListCommits(ctx context.Context, org, repo string, from, to time.Time) ([]Commit, error) {
	var q struct {
		Repository struct {
			DefaultBranchRef *struct {
				Target struct {
					Commit struct {
						History struct {
							Nodes []struct {
								Oid           githubv4.String
								CommittedDate githubv4.DateTime
								Author        *struct {
									User *struct {
										Login githubv4.String
									}
								}
							}
							PageInfo pageInfo
						} `graphql:"history(first: 100, after: $cursor, since: $since, until: $until)"`
					} `graphql:"... on Commit"`
				}
			}
		} `graphql:"repository(owner: $org, name: $repo)"`
	}
	vars := map[string]any{
		"org":    githubv4.String(org),
		"repo":   githubv4.String(repo),
		"cursor": (*githubv4.String)(nil),
		"since":  githubv4.GitTimestamp{Time: from},
		"until":  githubv4.GitTimestamp{Time: to},
	}
	var out []Commit
	for {
		if err := c.gql.Query(ctx, &q, vars); err != nil {
			return nil, fmt.Errorf("ListCommits %s/%s: %w", org, repo, err)
		}
		if q.Repository.DefaultBranchRef == nil {
			break // empty repo
		}
		hist := q.Repository.DefaultBranchRef.Target.Commit.History
		for _, n := range hist.Nodes {
			c := Commit{
				Repo:        repo,
				SHA:         string(n.Oid),
				CommittedAt: n.CommittedDate.Time,
			}
			if n.Author != nil && n.Author.User != nil {
				c.Author = string(n.Author.User.Login)
			}
			out = append(out, c)
		}
		if !bool(hist.PageInfo.HasNextPage) {
			break
		}
		vars["cursor"] = githubv4.NewString(hist.PageInfo.EndCursor)
	}
	slices.SortFunc(out, func(a, b Commit) int {
		return cmp.Or(a.CommittedAt.Compare(b.CommittedAt), cmp.Compare(a.SHA, b.SHA))
	})
	return out, nil
}

// --- RepoLanguages (REST) -------------------------------------------

func (c *RealClient) RepoLanguages(ctx context.Context, org, repo string) (map[string]int64, error) {
	url := fmt.Sprintf("https://api.github.com/repos/%s/%s/languages", org, repo)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := c.rest.Do(req)
	if err != nil {
		return nil, fmt.Errorf("RepoLanguages %s/%s: %w", org, repo, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("RepoLanguages %s/%s: HTTP %s", org, repo, resp.Status)
	}
	out := map[string]int64{}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("RepoLanguages %s/%s: decode: %w", org, repo, err)
	}
	return out, nil
}

// Compile-time check.
var _ Client = (*RealClient)(nil)
