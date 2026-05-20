# ghstats — Architecture

## Overview

`ghstats` is a Go CLI that fetches data from GitHub's GraphQL (primary)
and REST (fallback) APIs, caches it on disk, and renders a static HTML
report.

```
        CLI (cobra-lite / std flag)
                  |
                  v
        +-------------------+
        |   orchestrator    |  (window, org, output paths)
        +-------------------+
           |          |
           v          v
    +----------+  +---------+
    | fetcher  |  | cache   |  (read-through JSON cache on disk)
    +----------+  +---------+
       |   |          ^
       |   v          |
       |  GitHub API  |
       |  (GraphQL    |
       |   + REST)    |
       v
    +----------+
    | analyzer |  (pure: cached JSON -> typed metrics)
    +----------+
       |
       v
    +----------+
    | renderer |  (html/template -> ./report/*)
    +----------+
```

## Modules

### `cmd/ghstats`

`main.go`. Parses flags, wires concrete implementations into the
orchestrator. Nothing else.

### `internal/github`

Thin client over GitHub. Two concrete clients:

- `GraphQLClient` — used for: org members, contributionsCollection
  per user, repo list, PRs with reviews and merge timestamps.
- `RESTClient` — used for: per-repo language bytes (`/repos/{o}/{r}/languages`)
  and anything GraphQL exposes awkwardly.

Both implement a single `Client` interface so tests can substitute a
fake. The client owns rate-limit handling and exponential backoff.

### `internal/cache`

Content-addressed JSON cache. Key = SHA256 of
`org|from|to|query|variables`. Value = raw response bytes plus a
fetched-at timestamp. The fetcher is a read-through layer:
`fetch(key, fn) -> bytes` returns cached bytes if present, else calls
`fn`, stores, returns. The `--refresh` flag invalidates selected
prefixes before reading.

### `internal/analyzer`

Pure functions: `Analyze(raw RawData) Report`. No I/O. Computes:

- per-user counters
- per-day buckets (`map[civil.Date]int`)
- percentile helpers (`time-to-merge`, `time-to-first-review`)
- language aggregation

Produces typed `Report` / `UserReport` structs the renderer consumes.

### `internal/render`

`html/template`-based renderer. Templates live under
`internal/render/templates/*.tmpl`, embedded with `//go:embed`. Static
assets (CSS, Chart.js) live under `internal/render/assets/` and are
also embedded — guarantees a single binary with no runtime FS deps.

### `internal/clock`

A tiny `Now() time.Time` indirection so tests can pin "today" and the
365-day window is deterministic.

## Data model (sketch)

```go
type Report struct {
    Org        string
    From, To   time.Time
    Repos      []RepoSummary
    Users      []UserReport      // active developers only
    Totals     Totals
}

type UserReport struct {
    Login              string
    Commits            int
    PRsOpened          int
    PRsMerged          int
    PRsClosed          int
    ReviewsSubmitted   int
    LinesAdded         int
    LinesRemoved       int
    MedianTimeToMerge       time.Duration
    P90TimeToMerge          time.Duration
    MedianTimeToFirstReview time.Duration
    P90TimeToFirstReview    time.Duration
    ActiveDays         int
    DailyActivity      map[civil.Date]int
    Languages          map[string]int64   // bytes
    TopRepos           []RepoContribution
}
```

## External dependencies (kept minimal)

- `github.com/shurcooL/githubv4` — typed GraphQL client. Avoids hand-
  rolling query strings and brittle JSON parsing.
- `github.com/google/go-github/v66/github` — REST endpoints we still
  need (mainly `/languages`).
- `golang.org/x/oauth2` — token source for both clients.
- Standard library for everything else (`html/template`, `embed`,
  `flag`, `encoding/json`, `crypto/sha256`).

Chart.js is vendored as a single JS file under
`internal/render/assets/` (MIT-licensed; pin a specific release).

## Testing strategy

- `internal/analyzer` — table tests with hand-crafted `RawData`
  fixtures. The bulk of the test coverage lives here.
- `internal/cache` — round-trip tests on a `t.TempDir()`.
- `internal/render` — golden-file tests: render a fixed `Report` to
  HTML, diff against `testdata/golden/*.html`.
- `internal/github` — interface-level fakes used by the orchestrator
  test. The real client gets a small integration test gated behind a
  build tag, only run manually.

## Build & dev environment

`flake.nix` provides:

- Go (latest stable, pinned via nixpkgs)
- `gopls`, `golangci-lint`, `gofumpt`
- `gh` (already on the user's system, but pinned here for the dev
  shell so re-runs are reproducible)

Entry points: `nix develop`, then `go build ./cmd/ghstats`,
`go test ./...`.
