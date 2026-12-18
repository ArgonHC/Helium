# syntax=docker/dockerfile:1.7
#
# Builds the React web app and bakes it into a minimal Caddy image.
# Build context: repository root.

# The web app is the same on every architecture: build it once on the
# build machine.
FROM --platform=$BUILDPLATFORM node:25-alpine AS web-build
WORKDIR /build/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
COPY VERSION /build/VERSION
ARG HELIUM_COMMIT=unknown
RUN HELIUM_VERSION="$(cat /build/VERSION)" HELIUM_COMMIT="${HELIUM_COMMIT}" npm run build

FROM caddy:2.11-alpine
ARG HELIUM_COMMIT=unknown
LABEL org.opencontainers.image.title="helium-caddy" \
      org.opencontainers.image.source="https://github.com/ArgonHC/Helium" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.revision="${HELIUM_COMMIT}"
COPY deploy/caddy/entrypoint.sh /usr/local/bin/helium-caddy-entrypoint
COPY --from=web-build /build/web/dist /srv
RUN chmod 0755 /usr/local/bin/helium-caddy-entrypoint && find /srv -type d -exec chmod 0755 {} + && find /srv -type f -exec chmod 0644 {} +
ENTRYPOINT ["/usr/local/bin/helium-caddy-entrypoint"]
