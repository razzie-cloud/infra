FROM caddy:2.11.4-builder-alpine AS builder
RUN xcaddy build v2.11.4 \
    --with github.com/lucaslorentz/caddy-docker-proxy/v2@v2.13.1 \
    --with github.com/caddyserver/cache-handler@v0.17.0 \
    --with github.com/darkweak/storages/badger/caddy@v0.0.20 \
    --with github.com/pierrec/lz4/v4@v4.1.34

FROM caddy:2.11.4-alpine
LABEL org.opencontainers.image.source="https://github.com/razzie-cloud/infra"
COPY --from=builder /usr/bin/caddy /usr/bin/caddy
COPY static-assets.caddy /etc/caddy/static-assets.caddy
