FROM golang:1.23-alpine AS build
WORKDIR /src/backend
COPY backend/ ./
RUN go mod download
RUN CGO_ENABLED=0 go build -mod=mod -trimpath -ldflags="-s -w" -o /out/api ./cmd/api && \
    CGO_ENABLED=0 go build -mod=mod -trimpath -ldflags="-s -w" -o /out/migrate ./migrate && \
    CGO_ENABLED=0 go build -mod=mod -trimpath -ldflags="-s -w" -o /out/seeder ./seeder

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata tini && \
    addgroup -S ledgify && adduser -S -G ledgify -h /app ledgify && \
    mkdir -p /app/backend && chown -R ledgify:ledgify /app
WORKDIR /app/backend
COPY --from=build /out/api /out/migrate /out/seeder /usr/local/bin/
COPY backend/docker-entrypoint.sh /usr/local/bin/ledgify-start
RUN chmod 0755 /usr/local/bin/ledgify-start
USER ledgify
ENV PORT=8080
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=120s --retries=3 CMD wget -q -O /dev/null "http://127.0.0.1:${PORT}/healthz" || exit 1
ENTRYPOINT ["/sbin/tini", "-g", "--", "/usr/local/bin/ledgify-start"]
CMD ["api"]
