#!/usr/bin/env bash
# Helium restore: replaces the database (and optionally uploads and .env)
# with the contents of a backup created by backup.sh or update.sh.
#
# Usage: sudo ./scripts/restore.sh <backup-directory> [options]
#   --with-uploads     also restore the uploaded files volume
#   --with-env         also restore the .env file from the backup
#   -y, --yes          do not ask for confirmation
#   -h, --help         show this help
#
# The server is stopped during the restore. A safety backup of the current
# state (kind "manual") is created first unless --no-safety-backup is given.
set -Eeuo pipefail
umask 077

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
HELIUM_ROOT="${HELIUM_ROOT:-$(cd "${SCRIPT_DIR}/.." && pwd)}"
export HELIUM_ROOT
# shellcheck source=scripts/lib/common.sh
source "${SCRIPT_DIR}/lib/common.sh"

usage() {
	sed -n '2,13p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

main() {
	local dir="" with_uploads=0 with_env=0 safety=1
	while (($#)); do
		case "$1" in
			--with-uploads)
				with_uploads=1
				shift
				;;
			--with-env)
				with_env=1
				shift
				;;
			--no-safety-backup)
				safety=0
				shift
				;;
			-y | --yes)
				export HELIUM_ASSUME_YES=1
				shift
				;;
			-h | --help)
				usage
				exit 0
				;;
			-*) die "Unknown option: $1 (see --help)" ;;
			*)
				[[ -z "$dir" ]] || die "Only one backup directory may be given."
				dir="$1"
				shift
				;;
		esac
	done
	[[ -n "$dir" ]] || {
		usage
		exit 64
	}
	dir="$(cd "$dir" && pwd)" || die "Backup directory not found."

	require_root
	require_helium_checkout
	require_docker_access
	acquire_lock maintenance
	backup_verify "$dir"
	if ((with_uploads)) && [[ ! -f "${dir}/uploads.tar.gz" ]]; then
		die "This backup does not contain uploaded files."
	fi

	log_warn "This replaces the current Helium database with the backup:"
	sed 's/^/    /' "${dir}/manifest.json" >&2
	confirm "Continue?" n || die "Aborted."

	if ((safety)); then
		log_info "Creating a safety backup of the current state..."
		backup_create manual "$with_uploads" >/dev/null
	fi

	log_info "Stopping Helium services..."
	compose stop caddy server >/dev/null 2>&1 || true

	if ((with_env)); then
		log_info "Restoring .env..."
		install -m 0600 "${dir}/env" "${HELIUM_ROOT}/.env"
	fi
	backup_restore_database "$dir"
	if ((with_uploads)); then
		backup_restore_uploads "$dir"
	fi

	log_info "Starting Helium..."
	compose up -d --no-build --remove-orphans
	wait_healthy server 240 || die "Helium did not become healthy after the restore. Check: docker compose logs server"
	sync_domain_env || true
	log_ok "Restore completed from ${dir}"
}

main "$@"
