# syntax=docker/dockerfile:1
FROM golang:1.23-alpine AS build
WORKDIR /src/backend
# Build the backend module directly; root workspace wrappers are for local use.
ENV GOWORK=off CGO_ENABLED=0
COPY backend/ ./
RUN go mod download
RUN go build -mod=mod -trimpath -ldflags="-s -w" -o /out/api ./cmd/api && \
    go build -mod=mod -trimpath -ldflags="-s -w" -o /out/migrate ./migrate && \
    go build -mod=mod -trimpath -ldflags="-s -w" -o /out/seeder ./seeder

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata tini && \
    addgroup -S ledgify && adduser -S -G ledgify -h /app ledgify && \
    mkdir -p /app && chown ledgify:ledgify /app
WORKDIR /app
COPY --from=build /out/api /out/migrate /out/seeder /usr/local/bin/
COPY backend/docker-entrypoint.sh /usr/local/bin/ledgify-start
RUN chmod 0755 /usr/local/bin/ledgify-start
USER ledgify
ENV PORT=8080
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=180s --retries=3 CMD wget -q -O /dev/null "http://127.0.0.1:${PORT}/healthz" || exit 1
ENTRYPOINT ["/sbin/tini", "-g", "--", "/usr/local/bin/ledgify-start"]
CMD ["api"]
