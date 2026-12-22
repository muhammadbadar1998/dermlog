FROM golang:1.26-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 go vet ./... \
 && CGO_ENABLED=0 go test ./... \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/dermlog ./cmd/server

FROM litestream/litestream:0.3 AS litestream

FROM alpine:3.21

RUN apk add --no-cache ca-certificates tzdata wget \
 && addgroup -S -g 10001 dermlog \
 && adduser -S -D -H -u 10001 -G dermlog dermlog \
 && mkdir -p /data/uploads \
 && chown -R 10001:10001 /data

COPY --from=builder /out/dermlog /usr/local/bin/dermlog
COPY --from=litestream /usr/local/bin/litestream /usr/local/bin/litestream
COPY deploy/litestream.yml /etc/litestream.yml
COPY deploy/entrypoint.sh /usr/local/bin/entrypoint.sh
RUN chmod +x /usr/local/bin/entrypoint.sh

ENV PORT=8080 \
    DATA_DIR=/data \
    DB_PATH=/data/dermlog.db \
    TRUST_PROXY=true \
    COOKIE_SECURE=auto

USER 10001:10001
VOLUME ["/data"]
EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD sh -c 'wget -qO- "http://127.0.0.1:${PORT:-8080}/healthz" >/dev/null || exit 1'

ENTRYPOINT ["/usr/local/bin/entrypoint.sh"]
