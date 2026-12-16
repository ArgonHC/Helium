#!/bin/sh
# Derives the TLS configuration for the Caddyfile from HELIUM_DOMAIN,
# LETSENCRYPT_EMAIL and HELIUM_TLS_MODE, then starts Caddy.
set -eu

domain="${HELIUM_DOMAIN:?HELIUM_DOMAIN is required}"
mode="${HELIUM_TLS_MODE:-auto}"
email="${LETSENCRYPT_EMAIL:-}"
acme_ca="${HELIUM_ACME_CA:-https://acme-v02.api.letsencrypt.org/directory}"

is_local_name() {
	case "$1" in
		localhost | *.localhost | *.local | *.internal | *.lan | *.home.arpa | *.test) return 0 ;;
	esac
	# IPv4 or IPv6 literal (with or without brackets).
	if printf '%s' "$1" | grep -Eq '^[0-9]{1,3}(\.[0-9]{1,3}){3}$'; then return 0; fi
	if printf '%s' "$1" | grep -Eq '^\[?[0-9A-Fa-f:]+\]?$'; then return 0; fi
	return 1
}

if [ "$mode" = "auto" ]; then
	if is_local_name "$domain"; then mode="internal"; else mode="acme"; fi
fi

case "$mode" in
	acme)
		if [ -n "$email" ]; then
			HELIUM_CADDY_ACME_OPTIONS="email ${email}
	acme_ca ${acme_ca}"
		else
			echo "helium-caddy: LETSENCRYPT_EMAIL is empty, registering ACME account without e-mail" >&2
			HELIUM_CADDY_ACME_OPTIONS="acme_ca ${acme_ca}"
		fi
		HELIUM_CADDY_TLS=""
		echo "helium-caddy: using Let's Encrypt certificates for ${domain}" >&2
		;;
	internal)
		HELIUM_CADDY_ACME_OPTIONS="local_certs"
		HELIUM_CADDY_TLS="tls internal"
		echo "helium-caddy: using internal self-signed CA for ${domain} (testing only)" >&2
		;;
	*)
		echo "helium-caddy: invalid HELIUM_TLS_MODE '${mode}' (expected auto, acme or internal)" >&2
		exit 64
		;;
esac

export HELIUM_CADDY_ACME_OPTIONS HELIUM_CADDY_TLS
exec caddy run --config /etc/caddy/Caddyfile --adapter caddyfile
