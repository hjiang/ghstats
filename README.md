# ghstats

GitHub organization activity report generator. Produces a
self-contained HTML report with activity charts, per-developer
breakdowns, and repository summaries for the past year.

## Quick start

```bash
# Enter the dev shell
nix develop

# Build
go build ./cmd/ghstats

# Generate a report (uses gh auth token)
./ghstats --org YOUR-ORG --out ./report
open ./report/index.html
```

## What you get

- **Organization totals** — commits, PRs, reviews, lines changed
- **Activity timeline** — weekly SVG chart (commits, PRs merged, reviews)
- **Language breakdown** — SVG pie chart
- **Per-developer pages** — daily heatmap, per-repo contributions, TTFR/TTM percentiles
- **Repository list** — with unique-contributor counts
- **Skip noisy repos** — `--exclude-repo` for automated/bot repos
- **Offline-friendly** — single directory of HTML + CSS, no CDN or JS dependencies

## CLI flags

| Flag | Default | Description |
|------|---------|-------------|
| `--org` | *required* | GitHub organization |
| `--token` | `gh auth token` | GitHub token (or set `GITHUB_TOKEN`) |
| `--out` | `./report` | Output directory |
| `--cache` | `./.cache` | Cache directory |
| `--from` | today − 365d | Window start: RFC3339, YYYY-MM-DD, or relative (`-6mo`, `-90d`, `-2y`) |
| `--to` | today | Window end: RFC3339, YYYY-MM-DD, `now`, or relative |
| `--refresh` | — | Invalidate cache: `all`, `prs`, `commits`, `repos`, `members`, `langs` |
| `--exclude-repo` | — | Exclude a repo from metrics (repeatable) |
| `--version` | — | Print version and exit |

## Repeatability

API responses are cached on disk keyed by org + query + window. Re-running
with the same window is a full cache hit — the report regenerates in under
a second. Use `--refresh` to force re-fetch.

Example: exclude a noisy automated-sync repo and regenerate quickly:

```bash
./ghstats --org acme --exclude-repo some-readme-sync-bot
```

## Dev

```bash
nix develop
go test ./...    # 45 tests, <100ms
go build ./cmd/ghstats
```

## Architecture

```
cmd/ghstats        CLI flags, token resolution, wires everything together
internal/
  github/          Client interface + RealClient (GraphQL) + FakeClient (tests)
  cache/           Read-through namespaced disk cache
  runner/          Orchestrator: fetch → filter → analyze
  analyzer/        Pure RawData → Report (counters, percentiles, timelines)
  render/          html/template + embedded SVG charts → self-contained HTML
  httpx/           RetryTransport (429/403/5xx with exponential backoff)
  auth/            Token resolution: --token > $GITHUB_TOKEN > gh auth token
```

## License

MIT
