#!/usr/bin/env bash
# Helium backup: PostgreSQL dump + .env + configuration (+ optional uploads).
#
# Usage: sudo ./scripts/backup.sh [options]
#   --kind KIND        manual (default), scheduled or pre-update
#   --no-uploads       do not include the uploaded files volume
#   --keep N           keep the newest N backups of this kind (default: HELIUM_BACKUP_KEEP or 10)
#   --quiet            only print the backup path
#   -h, --help         show this help
#
# Cron example (daily at 03:30):
#   30 3 * * * root /opt/helium/scripts/backup.sh --kind scheduled --quiet >/dev/null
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
	local kind="manual" with_uploads=1 keep="" quiet=0
	while (($#)); do
		case "$1" in
			--kind)
				kind="${2:?--kind needs a value}"
				shift 2
				;;
			--no-uploads)
				with_uploads=0
				shift
				;;
			--keep)
				keep="${2:?--keep needs a value}"
				shift 2
				;;
			--quiet)
				quiet=1
				shift
				;;
			-h | --help)
				usage
				exit 0
				;;
			*) die "Unknown option: $1 (see --help)" ;;
		esac
	done

	require_root
	require_helium_checkout
	require_docker_access
	acquire_lock backup

	keep="${keep:-$(env_get HELIUM_BACKUP_KEEP 10)}"
	[[ "$keep" =~ ^[0-9]+$ ]] || die "--keep must be a number."

	local dir
	if ((quiet)); then
		dir="$(backup_create "$kind" "$with_uploads" 2>/dev/null)"
	else
		dir="$(backup_create "$kind" "$with_uploads")"
	fi
	backup_prune "$kind" "$keep" 2>/dev/null || true
	printf '%s\n' "$dir"
}

main "$@"
