# Notes for future agents working on ghstats

This file captures decisions and conventions that aren't obvious from
the code alone. Read it before making non-trivial changes.

## Dev environment

- Always work inside `nix develop` — Go is not on the user's global
  PATH; only the flake provides it.
- After any edit: `gofumpt -w . && go vet ./... && go test ./...`.
- The test suite is fast (~50ms total) — there is no reason to skip it.

## Architectural conventions

- **Layered cleanly, top-down:** `cmd/ghstats` → `runner` →
  (`github`, `cache`, `analyzer`, `render`). No upward imports.
- **`internal/github.Client` is the single seam to GitHub.** Tests
  use `FakeClient`; production wires `RealClient`. New GitHub data
  needs go through this interface — do not add direct GraphQL calls
  outside `internal/github`.
- **`internal/analyzer` is pure.** No `time.Now()`, no I/O, no
  randomness. Any new metric is a new field on `Report` plus pure
  code in `Analyze`. If you find yourself wanting to inject a clock
  into the analyzer, the data structure is wrong.
- **`Render` writes only inside `outDir`.** Nothing in the renderer
  touches the network or anything outside its output directory.

## Things easy to get wrong

- **`time.Time` is always UTC** in this codebase. Window math at
  midnight breaks if any boundary is in local time.
- **PR filter is half-open `[from, to)`.** Tested explicitly; do not
  "fix" by including `to`.
- **Self-review is never counted.** `ReviewersByLogin` containing
  the author's login is filtered in the analyzer. If a future API
  surfaces self-reviews differently, the test
  `TestAnalyze_PerUserCounters` will catch it.
- **Cache framing is 4-byte magic `GHSC` + 32-byte SHA-256 + payload.**
  When debugging cache files, skip the first 36 bytes:
  `tail -c +37 path | jq` works because payloads are JSON.

## Statistics policy (locked in by tests)

- **Median** = average of two middles for even N (Excel's `MEDIAN`).
  Excel/spreadsheet compatibility matters more than statistical
  purity here — stakeholders will sanity-check by hand.
- **p90** = nearest-rank. Always an observed value, never interpolated.
- **Zero samples** → zero `time.Duration`. The renderer turns that
  into "—".

## Adding a new metric (cheat sheet)

1. Add a field to `analyzer.UserReport` (or `Totals`, or `RepoSummary`).
2. Compute it inside `Analyze` — never in the renderer.
3. Add a table test in `analyzer_test.go` covering the happy path
   AND the empty case.
4. Add the field to the relevant template(s) under
   `internal/render/templates/`.
5. Regenerate the golden file: `go test ./internal/render/ -update`.
   Eyeball the diff before committing.

## When the GitHub schema changes

GraphQL field renames manifest as build failures inside
`internal/github/real.go`. Fix the struct tags / field names there;
nothing else should need to change because the `Client` interface
hides the schema from everyone else.

## Date/time parsing (`parseWindow` and helpers)

`--from` and `--to` accept (tried in this order):
- **Relative durations** (from only): `-6mo`, `-2y`, `-90d`, `-12w`.
  For `--from` these are relative to `--to`. For `--to` they are relative to now.
- **Date-only**: `2025-01-15` → midnight UTC.
- **RFC3339**: `2025-01-15T12:30:00Z` or `2025-01-15T00:00:00+08:00`.
- **`now`** (to only): today midnight UTC.

Defaults when omitted: `--to` = today UTC midnight, `--from` = `to - 365d`.
All times are normalized to UTC. `parseTime`, `parseRelativeDuration`, and
`parseNonNegInt` live in `cmd/ghstats/main.go`.

## Useful runs

- Smoke: `./ghstats --org SOMEORG --out /tmp/r` (uses `gh auth token`)
- Force refetch one namespace: `./ghstats --org X --refresh prs`
- Hard reset cache: `./ghstats --org X --refresh all`
- Custom window (RFC3339): `--from 2025-01-01T00:00:00Z --to 2025-07-01T00:00:00Z`
- Relative window: `--from -6mo` (last 6 months)
- Date-only window: `--from 2025-01-01 --to 2025-06-01`
