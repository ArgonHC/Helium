# syntax=docker/dockerfile:1.7
#
# Helium backend: a single static Go binary (API, signaling, SFU, workers,
# migrations, admin CLI). Build context: repository root.

# The build stage runs on the build machine and cross-compiles, so
# multi-architecture images do not compile under emulation.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src/server
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY server/go.mod server/go.sum ./
RUN --mount=type=cache,target=/root/go/pkg/mod go mod download
COPY server/ ./
COPY VERSION /src/VERSION
ARG HELIUM_COMMIT=unknown
ARG TARGETOS=linux
ARG TARGETARCH
RUN --mount=type=cache,target=/root/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    export GOOS="${TARGETOS}" GOARCH="${TARGETARCH:-$(go env GOARCH)}" && \
    VERSION="$(cat /src/VERSION)" && \
    BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)" && \
    go build -ldflags "-s -w \
        -X github.com/ArgonHC/Helium/server/internal/version.Version=v${VERSION} \
        -X github.com/ArgonHC/Helium/server/internal/version.Commit=${HELIUM_COMMIT} \
        -X github.com/ArgonHC/Helium/server/internal/version.BuildDate=${BUILD_DATE}" \
        -o /out/helium ./cmd/helium

# Runtime: Alpine (instead of distroless) because the admin backup feature
# needs pg_dump in the exact major version of the database server, and the
# Podcaster app mixes recordings with opusdec (opus-tools) and lame.
FROM alpine:3.25
ARG HELIUM_COMMIT=unknown
LABEL org.opencontainers.image.title="helium-server" \
      org.opencontainers.image.source="https://github.com/ArgonHC/Helium" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.revision="${HELIUM_COMMIT}"
RUN apk add --no-cache ca-certificates tzdata postgresql18-client opus-tools lame && \
    addgroup -S -g 10001 helium && \
    adduser -S -D -H -u 10001 -G helium -s /sbin/nologin helium && \
    mkdir -p /data /backups && chown helium:helium /data /backups && chmod 0700 /data
COPY --from=build /out/helium /usr/local/bin/helium
USER 10001:10001
EXPOSE 8080/tcp 50000/udp
ENTRYPOINT []
CMD ["/usr/local/bin/helium", "serve"]
