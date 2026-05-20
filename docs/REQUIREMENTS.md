# ghstats — Requirements

## Purpose

`ghstats` is an internal command-line tool that generates an HTML
productivity report covering the last 365 days of activity for a single
GitHub organization. The report covers the organization as a whole *and*
each active developer in it.

## Users

Internal engineering leadership and individual contributors. The tool
runs locally on a developer machine; output is plain files that can be
opened in a browser or served from any static host.

## Functional requirements

### FR1 — Inputs

- The user specifies a single GitHub organization (CLI flag `--org`).
- The reporting window is the most recent 365 days, ending at the
  current UTC date at the time of invocation. Override via
  `--from` / `--to` (ISO-8601 dates) for ad-hoc windows.
- Authentication token is resolved in this order:
  1. `--token` CLI flag
  2. `GITHUB_TOKEN` environment variable
  3. `gh auth token` (the locally authenticated `gh` CLI)
- Output directory: `--out` (default `./report/`).

### FR2 — Scope

- All repositories owned by the org, including private and archived
  repos the token can read. Archived repos are flagged but not excluded.
- Forks owned by the org are included by default; `--no-forks` hides
  them.

### FR3 — "Active developer" definition

A user is considered an active developer for the window if they are a
member of the org AND have ≥1 commit authored OR ≥1 pull request
created OR ≥1 review submitted in any org repo during the window.

### FR4 — Metrics

Organization-wide and per-developer:

- Commits authored (count, with daily distribution)
- Pull requests opened / merged / closed-without-merge
- Code reviews submitted (PRs reviewed for others)
- Lines added / removed (sourced from PR data, not raw commits — PRs
  are the unit of integrated change)
- Median and p90 **time-to-merge** for merged PRs
- Median and p90 **time-to-first-review** for PRs that received review
- Active-day count (distinct UTC days with ≥1 contribution)
- Language breakdown (bytes per language, aggregated from repos the
  developer contributed to, weighted by PR count)
- Top repos by contribution

Issue-related metrics are **out of scope** (the org does not use GitHub
Issues).

### FR5 — Output

- Self-contained HTML files under `--out`:
  - `index.html` — org summary, links to per-developer pages
  - `users/<login>.html` — one page per active developer
  - `assets/` — Chart.js (vendored, no CDN required for offline use)
    and a small CSS file
- Charts: daily activity heatmap (calendar-style), language pie,
  PR-throughput line chart.

### FR6 — Repeatability

- Raw API responses are cached on disk under `--cache` (default
  `./.cache/`), keyed by `org + window + query hash`.
- Re-running with the same window should not re-hit the API except
  for whatever the user passes `--refresh` for (`all`, `prs`,
  `commits`, …).

## Non-functional requirements

### NFR1 — Reliability

- Respect GitHub's primary and secondary rate limits. On 403/429,
  back off using the `Retry-After` / `X-RateLimit-Reset` header.
- Resume safely after interruption (partial cache is valid).

### NFR2 — Performance

- For an org with ~50 repos and ~20 devs, a cold run should complete
  in under ~5 minutes on a typical broadband connection. Cached re-runs
  should complete in under 5 seconds.

### NFR3 — Reproducible build

- A `flake.nix` provides Go, `gopls`, `golangci-lint`, and any other
  needed dev tools. `nix develop` is the entry point.

### NFR4 — Testability

- Network calls go through a single client interface, mockable in
  tests. Report generation is a pure function of cached JSON →
  rendered HTML, testable without network.

## Open questions (deferred, defaults chosen)

- **Active-developer threshold**: defaulting to ≥1 contribution. Will
  expose `--min-contributions` later if needed.
- **Bot filtering**: any account whose login ends in `[bot]` or whose
  GitHub `type` is `Bot` is excluded by default. `--include-bots`
  overrides.
