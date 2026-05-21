# Cloudflare Pages + Google Auth Gating

This guide covers publishing `ghstats` reports to Cloudflare Pages and
restricting access to users with an email address in a specific domain
(e.g. `@acme.com`) via Google Workspace / Gmail authentication.

## Architecture

```
Browser → Cloudflare Access (Google OAuth) → Cloudflare Pages (static site)
                │
                ├─ Identity Provider: Google
                └─ Policy: allow emails ending in @acme.com
```

You need:
- A Cloudflare account with a zone (domain) or a `*.pages.dev` subdomain.
- Cloudflare Zero Trust enabled (free tier is fine for this use case).
- A Google Cloud project configured as the OAuth identity provider
  (a few clicks in Zero Trust; no code to write).

---

## Step 1: Deploy the static site to Cloudflare Pages

### 1a. Generate the report

```bash
nix develop
go build -o ghstats ./cmd/ghstats
./ghstats --org YOUR_ORG --out out/
```

### 1b. Deploy with Wrangler

Install Wrangler (one-time):

```bash
npm install -g wrangler
wrangler login
```

Then deploy:

```bash
npx wrangler pages deploy out/ --project-name ghstats
```

On first deploy Wrangler will prompt you to create the project. Accept the
defaults — this is a static site, no functions needed.

The site is now live at `https://ghstats.pages.dev`.

---

## Step 2: Enable Cloudflare Zero Trust

1. Go to <https://one.dash.cloudflare.com/>.
2. Select your account.
3. If you haven't set up a team domain yet, enter one (e.g. `myteam`).
   Your Zero Trust dashboard will be at `myteam.cloudflareaccess.com`.

---

## Step 3: Add Google as an identity provider

1. In Zero Trust, navigate to **Settings → Authentication**.
2. Under *Login methods*, click **Add new**.
3. Select **Google**.
4. Accept the default OAuth consent screen configuration (Cloudflare
   provisions this for you — no Google Cloud Console visit needed).
5. Click **Save**.

---

## Step 4: Create the Access application

1. Go to **Access → Applications**.
2. Click **Add an application** → **Self-hosted**.
3. Fill in:
   - **Application name**: `ghstats`
   - **Application domain / subdomain**: `ghstats.pages.dev`
     (or your custom domain if you set one up).
   - **Identity providers**: select **Google** (uncheck any others).
4. Click **Next**.

### Policy

On the *Add policies* screen:

1. **Policy name**: `Allow company domain`
2. **Action**: `Allow`
3. **Configure rules**:
   - *Selector*: `Emails ending in`
   - *Value*: `@acme.com`  ← *your company domain here*
4. Click **Next**.

> **Tip:** You can add multiple domains (e.g. `@acme.com` and
> `@acme.co.uk`) with *OR* logic — add another row.

### Additional settings

- CORS / cookie settings: leave defaults.
- Click **Add application**.

---

## Step 5: Verify

1. Open a private/incognito browser window.
2. Navigate to `https://ghstats.pages.dev`.
3. You should be redirected to Google's sign-in page.
4. Sign in with an `@acme.com` account → the report loads.
5. Try with a `@gmail.com` account (non-acme) → Cloudflare blocks access.

---

## Optional: Custom domain

If you want a prettier URL:

1. Add your domain to Cloudflare (if you haven't yet).
2. In Cloudflare Pages → **ghstats** → **Custom domains**, add
   `ghstats.acme.com`.
3. Update the Access application subdomain to `ghstats.acme.com`.
4. Deploy is automatic — the Pages project gets a new custom-domain binding.

---

## Optional: Long-lived deploy script

Drop this in your repo as `scripts/deploy.sh`:

```bash
#!/usr/bin/env bash
set -euo pipefail

PROJECT="${CLOUDFLARE_PAGES_PROJECT:-ghstats}"

echo "→ Generating report…"
go run ./cmd/ghstats --org "${1:?missing org}" --out out/

echo "→ Deploying to Cloudflare Pages…"
npx wrangler pages deploy out/ --project-name "$PROJECT" --branch main

echo "→ Done. https://${PROJECT}.pages.dev"
```

Usage: `./scripts/deploy.sh acme`

---

## Pricing

- **Cloudflare Pages**: 1 build/minute, 500 builds/month free.
  Since you push static files directly (`wrangler pages deploy`), you
  aren't using builds — the free tier is effectively unlimited for this
  use case.
- **Cloudflare Access**: Free for up to 50 seats.
  If you need more, see [Cloudflare's pricing page](https://www.cloudflare.com/plans/zero-trust-services/).
