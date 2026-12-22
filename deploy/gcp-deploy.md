# Deploying DermLog on Google Cloud (Managed, Zero Firewalls)

The simplest way to run DermLog on Google Cloud is **Cloud Run + Litestream + Google Cloud Storage (GCS)**:
- **Zero VMs** to patch or SSH into
- **Zero firewall rules** to configure
- **Free automatic HTTPS** (`https://dermlog-xxxxx.run.app`) that works out of the box with Google OAuth and mobile PWA install — no custom domain required to get started
- **Persistent data in GCS:**
  - **Litestream** runs inside the container, keeping the live SQLite DB fast on local `/data/dermlog.db` while continuously replicating changes (every 1s) to `gs://<bucket>/litestream/dermlog.db` and restoring automatically on cold start
  - **Photos** are stored directly on a mounted GCS bucket (`/mnt/gcs/uploads`) with object versioning enabled for accidental-delete protection

> **Why `--max-instances=1`?** SQLite + Litestream expect a single writer container. Setting `--max-instances=1` guarantees zero database lock conflicts and easily handles dozens to hundreds of invite-only users.

---

## Expected Monthly Cost

| Item | Tier / Spec | Typical Cost |
| --- | --- | --- |
| Cloud Run (`max-instances=1`, `min-instances=0`) | 2M requests, 180k vCPU-sec, 360k GiB-sec/mo free | **\$0–\$1/mo** *(note: `--no-cpu-throttling` keeps Litestream syncing while active; low-traffic personal use stays tiny)* |
| Google Cloud Storage (DB + photos) | 5 GB Standard storage/mo free (US regions) | **\$0/mo** |
| HTTPS & `*.run.app` domain | Managed by Cloud Run | **\$0/mo** |
| Google OAuth | Standard Google Sign-In | **\$0/mo** |
| Custom domain (optional) | Optional mapping in Cloud Run | **~\$10–\$12/yr** (if you want one later) |

---

## Prerequisites

1. A Google Cloud project with billing enabled (required for Cloud Run even in the Free Tier).
2. The `gcloud` CLI installed and logged in:
   ```bash
   gcloud auth login
   ```
   *(Or run these commands directly from **Google Cloud Shell** in your browser — `gcloud` is already pre-installed!)*

---

## Step 1: First Deploy (Zero Firewalls, 1 Command)

From the root of this repository:

```bash
export PROJECT_ID="your-gcp-project-id"
export ADMIN_EMAILS="you@gmail.com"
./deploy/cloudrun-deploy.sh
```

The script automatically:
1. Enables the Cloud Run, Cloud Build, Artifact Registry, and Storage APIs.
2. Creates a private versioned GCS bucket (`gs://${PROJECT_ID}-dermlog-data`).
3. Creates a dedicated least-privilege service account (`dermlog-run@...`) with `roles/storage.objectAdmin` **only** on that bucket.
4. Builds the container (Go binary + Litestream) via Cloud Build and deploys it to Cloud Run with `--max-instances=1`, `--execution-environment=gen2`, and the GCS photo volume mounted at `/mnt/gcs`.
5. Sets `BASE_URL` to your new `https://*.run.app` URL and prints your exact Google OAuth URLs.

---

## Step 2: Configure Google OAuth

1. In Google Cloud Console → **APIs & Services → OAuth consent screen**:
   - Choose **External** (or Internal if using Google Workspace).
   - Add scopes: `openid`, `email`, `profile`.
   - While in Testing mode, add allowed test user emails (or publish the app once ready — DermLog enforces its own invite-only allowlist regardless).
2. Go to **APIs & Services → Credentials → Create Credentials → OAuth client ID**:
   - Application type: **Web application**
   - Authorized JavaScript origins: paste the **OAuth Origin** printed by Step 1 (`https://dermlog-xxxxx.run.app`)
   - Authorized redirect URIs: paste the **OAuth Redirect URI** printed by Step 1 (`https://dermlog-xxxxx.run.app/auth/google/callback`)
3. Copy the **Client ID** and **Client Secret**.

---

## Step 3: Add OAuth Keys & Re-Run

```bash
export GOOGLE_CLIENT_ID="your-client-id.apps.googleusercontent.com"
export GOOGLE_CLIENT_SECRET="your-client-secret"
./deploy/cloudrun-deploy.sh
```

The script automatically preserves your existing `SESSION_SECRET` and updates the live service. Open the printed **App URL**, sign in with your `ADMIN_EMAILS` Google account, and invite other users from **Settings → Admin**.

*(You can also add/update `GOOGLE_CLIENT_ID` and `GOOGLE_CLIENT_SECRET` in the Cloud Run web UI under **Edit & deploy new revision → Variables & Secrets**.)*

---

## Updating DermLog Later (Manual or Automatic CI/CD)

### Option A: Automatic CI/CD with Google Cloud Build (Recommended)

This repo includes [cloudbuild.yaml](../cloudbuild.yaml), which runs `go vet ./... && go test ./...`, builds the Docker image, pushes it to Artifact Registry, and runs **`gcloud run services update --image=...`** on every push to `main`.

Because it updates **only the container image**:
- Your **SQLite database** (Litestream → GCS) and **uploaded photos** are **never overwritten**.
- All env vars (`GOOGLE_CLIENT_ID`, `GOOGLE_CLIENT_SECRET`, `GEMINI_API_KEY`, `SESSION_SECRET`, `ADMIN_EMAILS`, `BASE_URL`) and the GCS volume mount stay intact.
- Additive SQLite migrations run automatically on startup.

1. Grant Cloud Build permission to update your Cloud Run service (one-time, in Cloud Shell):
   ```bash
   PROJECT_ID="gen-lang-client-0005611542"
   PROJECT_NUMBER="$(gcloud projects describe "$PROJECT_ID" --format='value(projectNumber)')"
   BUILD_SA="${PROJECT_NUMBER}-compute@developer.gserviceaccount.com"

   gcloud projects add-iam-policy-binding "$PROJECT_ID" \
     --member="serviceAccount:${BUILD_SA}" \
     --role="roles/run.developer"

   gcloud iam service-accounts add-iam-policy-binding "dermlog-run@${PROJECT_ID}.iam.gserviceaccount.com" \
     --member="serviceAccount:${BUILD_SA}" \
     --role="roles/iam.serviceAccountUser"
   ```
2. Push this repo to GitHub.
3. In Google Cloud Console → **Cloud Build → Triggers → Connect repository**:
   - Connect your GitHub repo.
   - Create a trigger: **Event** = Push to branch `^main$`, **Configuration** = Cloud Build configuration file (`cloudbuild.yaml`).
4. Every push to `main` now tests, builds, and deploys safely!

### Connecting External AI Agents (Remote MCP + OAuth 2.1)

DermLog exposes a built-in **Remote MCP server** at `https://<your-cloud-run-url>/mcp` with full **OAuth 2.1 (PKCE + Dynamic Client Registration + Consent Screen)** and revocable **Personal Bearer Tokens**.

- **Gemini Connected Apps / Claude / ChatGPT (OAuth 2.1):** Paste `https://dermlog-t4tcoxfi2a-uc.a.run.app/mcp` as a custom MCP app URL, sign in with Google (invite-only enforced), approve the consent screen, and the agent can read history/insights and log entries tagged **`Agent Filled`**. *(Note: Google rolls out Custom MCP apps gradually under `gemini.google.com` → Settings → Connected Apps.)*
- **Gemini CLI / Antigravity / static MCP clients:** Open DermLog → **Settings → Connected Agents (MCP)** → create a **Personal Bearer Token**, and add the header `Authorization: Bearer dlm_...` to your MCP config for `https://dermlog-t4tcoxfi2a-uc.a.run.app/mcp`.
- You can revoke any OAuth app or Bearer token immediately from **Settings → Connected Agents (MCP)**.

### Option B: Manual Redeploy

```bash
git pull
./deploy/cloudrun-deploy.sh
```

All SQLite data (via Litestream) and photos live safely in GCS, so every redeploy restores your full history automatically.

## Optional: Custom Domain

Once running, map your own domain in Cloud Console → **Cloud Run → dermlog → Manage custom domains**, then re-run `./deploy/cloudrun-deploy.sh` with `BASE_URL=https://dermlog.yourdomain.com` and add that redirect URI in Google OAuth.

---

## Alternative: Self-Hosted VM (Docker Compose + Caddy)

If you ever prefer a single Compute Engine `e2-micro` VM with local disk storage instead of Cloud Run, [docker-compose.yml](docker-compose.yml) and [Caddyfile](Caddyfile) are included in this directory:

1. Create an `e2-micro` VM in `us-central1`, `us-west1`, or `us-east1` using `--boot-disk-type=pd-standard --boot-disk-size=30GB` (keeps compute & disk inside the Always Free tier; note that attached public IPv4 addresses cost ~\$3.65/mo).
2. Open TCP ports `80` and `443`, point your domain's DNS A record to the VM IP, copy `.env.example` to `.env` (leave `LITESTREAM_GCS_BUCKET` blank), `chown -R 10001:10001 data`, and run:
   ```bash
   docker compose -f deploy/docker-compose.yml up -d --build
   ```
