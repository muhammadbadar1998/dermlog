#!/usr/bin/env bash
set -euo pipefail

# Deploy DermLog to Google Cloud Run with Litestream (SQLite -> GCS)
# and a GCS volume mount for uploaded photos. Zero VMs, zero firewalls.
#
# Required env vars:
#   PROJECT_ID    Google Cloud project ID
#   ADMIN_EMAILS  Comma-separated admin Google email(s)
#
# Optional env vars:
#   REGION                Default: us-central1 (Free Tier eligible US region)
#   SERVICE_NAME          Default: dermlog
#   BUCKET_NAME           Default: ${PROJECT_ID}-dermlog-data
#   GOOGLE_CLIENT_ID      Google OAuth Client ID (can be added on a re-run)
#   GOOGLE_CLIENT_SECRET  Google OAuth Client Secret (can be added on a re-run)
#   SESSION_SECRET        64-hex string (auto-generated if omitted and not already set)
#   BASE_URL              Explicit public URL (auto-detected from Cloud Run URL if omitted)

if [[ -z "${PROJECT_ID:-}" ]]; then
  echo "Error: PROJECT_ID is required. Example: PROJECT_ID=my-gcp-project ADMIN_EMAILS=you@gmail.com ./deploy/cloudrun-deploy.sh" >&2
  exit 1
fi
if [[ -z "${ADMIN_EMAILS:-}" ]]; then
  echo "Error: ADMIN_EMAILS is required. Example: PROJECT_ID=my-gcp-project ADMIN_EMAILS=you@gmail.com ./deploy/cloudrun-deploy.sh" >&2
  exit 1
fi

REGION="${REGION:-us-central1}"
SERVICE_NAME="${SERVICE_NAME:-dermlog}"
BUCKET_NAME="${BUCKET_NAME:-${PROJECT_ID}-dermlog-data}"
SA_NAME="dermlog-run"
SA_EMAIL="${SA_NAME}@${PROJECT_ID}.iam.gserviceaccount.com"

echo "==> Using project=${PROJECT_ID}, region=${REGION}, service=${SERVICE_NAME}, bucket=${BUCKET_NAME}"
gcloud config set project "$PROJECT_ID" >/dev/null

echo "==> Enabling required Google Cloud APIs..."
gcloud services enable \
  run.googleapis.com \
  cloudbuild.googleapis.com \
  artifactregistry.googleapis.com \
  storage.googleapis.com \
  iam.googleapis.com

echo "==> Ensuring GCS bucket gs://${BUCKET_NAME} exists..."
if ! gcloud storage buckets describe "gs://${BUCKET_NAME}" >/dev/null 2>&1; then
  gcloud storage buckets create "gs://${BUCKET_NAME}" \
    --location="$REGION" \
    --default-storage-class=STANDARD \
    --uniform-bucket-level-access
  # Enable object versioning as a safety net for accidental deletes.
  gcloud storage buckets update "gs://${BUCKET_NAME}" --versioning
fi

echo "==> Ensuring dedicated least-privilege service account ${SA_EMAIL} exists..."
if ! gcloud iam service-accounts describe "$SA_EMAIL" >/dev/null 2>&1; then
  gcloud iam service-accounts create "$SA_NAME" \
    --display-name="DermLog Cloud Run service account"
fi

echo "==> Granting bucket-scoped roles/storage.objectAdmin to ${SA_EMAIL}..."
for attempt in 1 2 3 4 5 6; do
  if gcloud storage buckets add-iam-policy-binding "gs://${BUCKET_NAME}" \
    --member="serviceAccount:${SA_EMAIL}" \
    --role="roles/storage.objectAdmin" >/dev/null; then
    break
  fi
  if [[ "$attempt" -eq 6 ]]; then
    echo "Error: failed to grant bucket IAM binding after ${attempt} attempts." >&2
    exit 1
  fi
  echo "    Waiting for service account propagation (attempt ${attempt}/6)..."
  sleep 3
done

# Preserve an existing SESSION_SECRET on re-deploy if one isn't supplied.
if [[ -z "${SESSION_SECRET:-}" ]]; then
  EXISTING_SECRET="$(gcloud run services describe "$SERVICE_NAME" --region="$REGION" \
    --format="value(spec.template.spec.containers[0].env.filter(name:SESSION_SECRET).extract(value).flatten())" 2>/dev/null || true)"
  if [[ -n "$EXISTING_SECRET" ]]; then
    SESSION_SECRET="$EXISTING_SECRET"
    echo "==> Reusing existing SESSION_SECRET from Cloud Run service."
  else
    SESSION_SECRET="$(openssl rand -hex 32)"
    echo "==> Generated new SESSION_SECRET (save this securely if you want to recreate the service later)."
  fi
fi

# Build env vars string using ';' separator so ADMIN_EMAILS commas work cleanly.
ENV_PAIRS=(
  "DATA_DIR=/data"
  "DB_PATH=/data/dermlog.db"
  "UPLOADS_DIR=/mnt/gcs/uploads"
  "LITESTREAM_GCS_BUCKET=${BUCKET_NAME}"
  "TRUST_PROXY=true"
  "COOKIE_SECURE=true"
  "DEV_AUTH_ENABLED=false"
  "ADMIN_EMAILS=${ADMIN_EMAILS}"
  "SESSION_SECRET=${SESSION_SECRET}"
)

if [[ -n "${GOOGLE_CLIENT_ID:-}" ]]; then
  ENV_PAIRS+=("GOOGLE_CLIENT_ID=${GOOGLE_CLIENT_ID}")
fi
if [[ -n "${GOOGLE_CLIENT_SECRET:-}" ]]; then
  ENV_PAIRS+=("GOOGLE_CLIENT_SECRET=${GOOGLE_CLIENT_SECRET}")
fi
if [[ -n "${BASE_URL:-}" ]]; then
  ENV_PAIRS+=("BASE_URL=${BASE_URL}")
fi

ENV_VARS_ARG="^;^$(IFS=';'; echo "${ENV_PAIRS[*]}")"

echo "==> Deploying ${SERVICE_NAME} to Cloud Run from source..."
gcloud run deploy "$SERVICE_NAME" \
  --source . \
  --region="$REGION" \
  --service-account="$SA_EMAIL" \
  --execution-environment=gen2 \
  --max-instances=1 \
  --min-instances=0 \
  --no-cpu-throttling \
  --memory=512Mi \
  --cpu=1 \
  --allow-unauthenticated \
  --add-volume="name=gcs-data,type=cloud-storage,bucket=${BUCKET_NAME},mount-options=uid=10001;gid=10001" \
  --add-volume-mount="volume=gcs-data,mount-path=/mnt/gcs" \
  --set-env-vars="$ENV_VARS_ARG"

SERVICE_URL="$(gcloud run services describe "$SERVICE_NAME" --region="$REGION" --format='value(status.url)')"

if [[ -z "${BASE_URL:-}" ]]; then
  echo "==> Setting BASE_URL=${SERVICE_URL} on Cloud Run service..."
  gcloud run services update "$SERVICE_NAME" \
    --region="$REGION" \
    --update-env-vars="BASE_URL=${SERVICE_URL}" >/dev/null
  FINAL_BASE_URL="$SERVICE_URL"
else
  FINAL_BASE_URL="$BASE_URL"
fi

echo ""
echo "================================================================"
echo "DermLog is live!"
echo "  App URL:             ${FINAL_BASE_URL}"
echo "  OAuth Origin:        ${FINAL_BASE_URL}"
echo "  OAuth Redirect URI:  ${FINAL_BASE_URL}/auth/google/callback"
echo "  GCS Data Bucket:     gs://${BUCKET_NAME}"
echo "================================================================"
if [[ -z "${GOOGLE_CLIENT_ID:-}" || -z "${GOOGLE_CLIENT_SECRET:-}" ]]; then
  echo ""
  echo "Next step: create a Google OAuth Web Client ID using the Origin"
  echo "and Redirect URI above, then re-run with GOOGLE_CLIENT_ID and"
  echo "GOOGLE_CLIENT_SECRET set (or update them in the Cloud Run UI)."
fi
