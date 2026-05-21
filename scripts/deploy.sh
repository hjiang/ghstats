#!/usr/bin/env bash
set -euo pipefail

PROJECT="${CLOUDFLARE_PAGES_PROJECT:-ghstats}"

echo "→ Generating report…"
go run ./cmd/ghstats --org "${1:?missing org}" --out out/

echo "→ Deploying to Cloudflare Pages…"
npx wrangler pages deploy out/ --project-name "$PROJECT" --branch main

echo "→ Done. https://${PROJECT}.pages.dev"
