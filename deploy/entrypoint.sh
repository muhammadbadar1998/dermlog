#!/bin/sh
set -eu

DATA_DIR="${DATA_DIR:-/data}"
DB_PATH="${DB_PATH:-${DATA_DIR}/dermlog.db}"
export DATA_DIR DB_PATH

mkdir -p "$(dirname "$DB_PATH")"

if [ -n "${LITESTREAM_GCS_BUCKET:-}" ]; then
  echo "Litestream enabled: restoring ${DB_PATH} from gs://${LITESTREAM_GCS_BUCKET}/litestream/dermlog.db (if present)"
  litestream restore -if-db-not-exists -if-replica-exists -config /etc/litestream.yml "$DB_PATH"
  exec litestream replicate -config /etc/litestream.yml -exec "/usr/local/bin/dermlog"
fi

exec /usr/local/bin/dermlog
