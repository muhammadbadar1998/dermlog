# DermLog — Eczema Tracker

A private, invite-only **100% Pure Go** eczema tracker that works seamlessly on mobile and desktop as an installable Progressive Web App (PWA). Zero Node.js, zero npm, zero CGO — compiles to a single binary with the entire frontend embedded via `go:embed`.

## Features

- **Hybrid daily logging:** Prominent free-text journal plus structured skin severity ratings (overall 1–10 + itch, redness, dryness), moisturizer counter & notes, sleep hours/quality, mood, medications, substances, and affected body areas.
- **Multiple timestamped entries per day:** Log morning, afternoon, and evening check-ins with quick-pick chips based on your history.
- **Photo uploads:** Attach JPEG/PNG/WebP photos (up to 10 MB, magic-byte validated) stored privately and served only to the authenticated owner.
- **Custom situation switches:** Create toggles (e.g., *Alcohol*, *Dairy*, *Cold Shower*, *Wool Sweater*) with auto-match keywords.
  - Flip switches inline on any historical entry card.
  - Click **Scan Past Notes** to search old free-text entries and bulk-tag matches retroactively.
- **Switchboard explorer & impact ranking:** Combine custom switches (`Any`/`ON`/`OFF`) with built-in filters (moisturizing count, sleep, medication, substance, body area, keyword), choose outcome lag (`Same Day`, `+1 Day`, `+2 Days`), and compare matched days vs. baseline with inline SVG timeline & comparison bar charts.
- **Invite-only Google OAuth:** Secure OAuth2 + PKCE login restricted strictly to bootstrap `ADMIN_EMAILS`, admin email allowlist entries, or one-time invite links.
- **Remote MCP Server for External AI Agents (`/mcp`):** Connect external agents (Gemini Connected Apps where enabled, Gemini CLI, Antigravity, Claude, ChatGPT) via built-in **OAuth 2.1** (PKCE + Dynamic Client Registration + Consent Screen) or revocable **Personal Bearer Tokens** in Settings. Agents can read your history/correlations and create/update entries on your behalf — automatically tagged **`Agent Filled`**.
- **Data export:** Download all entries and custom switch states as **CSV** or **JSON** anytime.
- **Dark mode & PWA install:** Install to iOS/Android home screens or desktop; service worker caches only the static shell (never private API responses).

## Quick Start (Local Dev)

Requires Go 1.26+ (no Node/Python/C compiler needed).

```bash
cp .env.example .env
```

For fast local testing **before** creating Google OAuth credentials, edit `.env`:

```env
DEV_AUTH_ENABLED=true
ADMIN_EMAILS=you@gmail.com
BASE_URL=http://localhost:8080
```

Then run:

```bash
make dev
# or: go run ./cmd/server
```

Open `http://localhost:8080`. The local dev login form uses the exact same invite-only authorization logic as Google OAuth, and refuses to activate unless `BASE_URL` is `http://localhost` or `http://127.0.0.1`.

## Commands

| Command | Description |
| --- | --- |
| `make dev` | Run server locally with `go run ./cmd/server` |
| `make build` | Build static `CGO_ENABLED=0` binary (`./dermlog`) |
| `make test` | Run `go vet ./...` and `go test -v -race ./...` |
| `make docker-build` | Build container image |

## Architecture

- **Backend:** Go `net/http` (Go 1.22+ routing), `golang.org/x/oauth2`, `modernc.org/sqlite` (WAL mode, single-writer pool, foreign keys enabled).
- **Frontend:** Vanilla ES modules + modern CSS + inline SVG charts, embedded directly into the Go binary (`internal/web/static/`). Set `WEB_DIR=internal/web/static` in `.env` to live-edit assets without restarting.
- **Storage:** SQLite DB at `$DB_PATH` (defaults to `$DATA_DIR/dermlog.db`), photos at `$UPLOADS_DIR` (defaults to `$DATA_DIR/uploads/<user_id>/<id>.<ext>`), persistent session secret at `$DATA_DIR/.session_secret`.
- **Managed cloud replication:** Optional **Litestream** (`LITESTREAM_GCS_BUCKET`) continuously replicates SQLite to Google Cloud Storage while photos mount directly from GCS on Cloud Run.

## Deploying to Google Cloud (Zero Firewalls)

See [deploy/gcp-deploy.md](deploy/gcp-deploy.md) for the managed **Cloud Run + Litestream + GCS** guide using `./deploy/cloudrun-deploy.sh` (free automatic HTTPS, zero VMs, zero firewalls, expected **~\$0–\$1/mo**), **Google Cloud Build CI/CD** ([cloudbuild.yaml](cloudbuild.yaml)) that never overwrites SQLite, and connecting external AI agents via `/mcp`. An optional self-hosted VM (`deploy/docker-compose.yml`) config is also documented there.
