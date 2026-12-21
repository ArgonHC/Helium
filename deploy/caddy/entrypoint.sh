#!/bin/sh
# Prepares the environment for the Caddyfile and starts Caddy.
#
# Certificates and the domain are managed by the Helium server (Admin >
# Domain & certificate); Caddy fetches them during the TLS handshake. Only
# the public HTTPS port is needed here, for the HTTP -> HTTPS redirect.
set -eu

port="${HELIUM_HTTPS_PORT:-443}"
case "$port" in
	'' | *[!0-9]*)
		echo "helium-caddy: invalid HELIUM_HTTPS_PORT '${port}'" >&2
		exit 64
		;;
	443) HELIUM_CADDY_HTTPS_PORT_SUFFIX="" ;;
	*) HELIUM_CADDY_HTTPS_PORT_SUFFIX=":${port}" ;;
esac

export HELIUM_CADDY_HTTPS_PORT_SUFFIX
exec caddy run --config /etc/caddy/Caddyfile --adapter caddyfile
