#!/usr/bin/env bash
# Helium updater with automatic pre-update backup and rollback.
#
# Usage: sudo ./scripts/update.sh [options]
#   --check            only check whether an update is available (exit 0 = up to date, 10 = update available)
#   --version vX.Y.Z   update (or downgrade, with --force) to a specific release tag
#   --channel C        stable (latest GitHub release, default) or main (latest commit on main)
#   --with-uploads     include uploaded files in the pre-update backup
#   --force            re-deploy even if already up to date / allow local changes / downgrades
#   --rollback         restore the state before the last update (code, images and database)
#   -y, --yes          do not ask for confirmation
#   -h, --help         show this help
#
# Steps: backup (pg_dump + .env + config) -> fetch release -> pull images
# (published release images, or build from source) -> start (migrations run
# automatically) -> health check -> rollback on failure -> prune old images.
set -Eeuo pipefail
umask 077

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

# Git replaces this script during the update. Bash reads scripts
# incrementally, so run from a private copy of the scripts directory.
if [[ -z "${HELIUM_UPDATE_REEXEC:-}" ]]; then
	HELIUM_ROOT="${HELIUM_ROOT:-$(cd "${SCRIPT_DIR}/.." && pwd)}"
	tmp_dir="$(mktemp -d /tmp/helium-update.XXXXXX)"
	cp -R "${SCRIPT_DIR}/." "$tmp_dir/"
	HELIUM_UPDATE_REEXEC="$tmp_dir" HELIUM_ROOT="$HELIUM_ROOT" exec bash "${tmp_dir}/update.sh" "$@"
fi

HELIUM_ROOT="${HELIUM_ROOT:?}"
export HELIUM_ROOT
# shellcheck source=scripts/lib/common.sh
source "${SCRIPT_DIR}/lib/common.sh"

STATE_FILE="${HELIUM_ROOT}/backups/.last-update"
EXIT_UPDATE_AVAILABLE=10

cleanup() {
	local tmp="${HELIUM_UPDATE_REEXEC:-}"
	if [[ -n "$tmp" && "$tmp" == /tmp/helium-update.* && -d "$tmp" ]]; then
		rm -rf -- "$tmp"
	fi
}
trap cleanup EXIT

usage() {
	sed -n '2,17p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

# -----------------------------------------------------------------------------
# Target resolution
# -----------------------------------------------------------------------------

# Prints "<ref> <commit> <version>" for the update target.
resolve_target() {
	local channel="$1" requested="$2" tag commit version
	git_repo fetch --quiet --prune --tags origin || die "git fetch from ${HELIUM_REPO_URL} failed."
	if [[ -n "$requested" ]]; then
		[[ "$requested" == v* ]] || requested="v${requested}"
		commit="$(git_repo rev-parse --verify --quiet "refs/tags/${requested}^{commit}")" ||
			die "Release ${requested} does not exist."
		printf '%s %s %s\n' "$requested" "$commit" "$requested"
		return
	fi
	case "$channel" in
		stable)
			tag="$(latest_release_tag)" || die "Could not determine the latest release of ${HELIUM_GITHUB_REPO}."
			git_repo fetch --quiet origin "refs/tags/${tag}:refs/tags/${tag}" 2>/dev/null || true
			commit="$(git_repo rev-parse --verify --quiet "refs/tags/${tag}^{commit}")" ||
				die "Release tag ${tag} not found in the repository."
			printf '%s %s %s\n' "$tag" "$commit" "$tag"
			;;
		main)
			git_repo fetch --quiet origin main || die "git fetch origin main failed."
			commit="$(git_repo rev-parse --verify FETCH_HEAD)"
			version="v$(git_repo show "${commit}:VERSION" 2>/dev/null | tr -d '[:space:]')"
			printf '%s %s %s\n' "origin/main" "$commit" "${version}-main.${commit:0:7}"
			;;
		*) die "Unknown channel '${channel}' (expected stable or main)." ;;
	esac
}

# Pulls the images of all enabled services that are not built locally
# (postgres, redis, coturn, clamav).
pull_third_party_images() {
	local -a services=()
	local svc
	while IFS= read -r svc; do
		case "$svc" in
			caddy | server | migrate | "") ;;
			*) services+=("$svc") ;;
		esac
	done < <(compose config --services)
	((${#services[@]})) || return 0
	compose pull --quiet "${services[@]}"
}

# -----------------------------------------------------------------------------
# Image snapshots for fast rollback
# -----------------------------------------------------------------------------

snapshot_images() {
	local img
	for img in helium/server helium/caddy; do
		if docker image inspect "${img}:local" >/dev/null 2>&1; then
			docker image tag "${img}:local" "${img}:rollback"
		fi
	done
}

restore_image_snapshots() {
	local img ok=0
	for img in helium/server helium/caddy; do
		if docker image inspect "${img}:rollback" >/dev/null 2>&1; then
			docker image tag "${img}:rollback" "${img}:local"
			ok=1
		fi
	done
	((ok))
}

# -----------------------------------------------------------------------------
# Rollback
# -----------------------------------------------------------------------------

# rollback PREVIOUS_COMMIT BACKUP_DIR
rollback() {
	local prev_commit="$1" backup_dir="$2"
	log_warn "Rolling back to ${prev_commit:0:12} using backup ${backup_dir}..."

	compose stop caddy server >/dev/null 2>&1 || true

	git_repo checkout --quiet --force --detach "$prev_commit" ||
		die "Rollback failed: could not check out ${prev_commit}. Manual intervention required."
	fix_mount_permissions "$HELIUM_ROOT"

	if [[ -f "${backup_dir}/env" ]]; then
		install -m 0600 "${backup_dir}/env" "${HELIUM_ROOT}/.env"
	fi

	# The new version may already have migrated the schema: restore the dump.
	backup_restore_database "$backup_dir"

	export HELIUM_COMMIT="${prev_commit:0:12}"
	if [[ "$(env_get HELIUM_PULL_POLICY build)" != build ]]; then
		# The restored .env names the previous release images; compose pulls
		# them again if they were removed.
		compose up -d --no-build --remove-orphans
	elif restore_image_snapshots; then
		compose up -d --no-build --remove-orphans
	else
		log_warn "No image snapshot found, rebuilding the previous version..."
		build_images
		compose up -d --no-build --remove-orphans
	fi

	if wait_healthy server 240 && { sync_domain_env || true; } && wait_http_healthy 120; then
		log_ok "Rollback completed. Helium is running $(local_version) (${prev_commit:0:12})."
		return 0
	fi
	log_error "Helium is still unhealthy after the rollback."
	log_error "Inspect the logs with: docker compose logs --tail 200 server migrate caddy"
	return 1
}

manual_rollback() {
	[[ -f "$STATE_FILE" ]] || die "No previous update recorded (${STATE_FILE} missing)."
	local prev_commit backup_dir
	prev_commit="$(env_get PREVIOUS_COMMIT "" "$STATE_FILE")"
	backup_dir="$(env_get BACKUP_DIR "" "$STATE_FILE")"
	[[ -n "$prev_commit" && -d "$backup_dir" ]] || die "The recorded update state is incomplete."
	backup_verify "$backup_dir"
	log_warn "This restores commit ${prev_commit:0:12} and the database from ${backup_dir}."
	log_warn "All data written since that backup will be lost."
	confirm "Roll back now?" n || die "Aborted."
	rollback "$prev_commit" "$backup_dir"
}

# -----------------------------------------------------------------------------
# Main
# -----------------------------------------------------------------------------

main() {
	local check_only=0 requested="" channel="" with_uploads=0 force=0 do_rollback=0
	while (($#)); do
		case "$1" in
			--check)
				check_only=1
				shift
				;;
			--version)
				requested="${2:?--version needs a value}"
				shift 2
				;;
			--channel)
				channel="${2:?--channel needs a value}"
				shift 2
				;;
			--with-uploads)
				with_uploads=1
				shift
				;;
			--force)
				force=1
				shift
				;;
			--rollback)
				do_rollback=1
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
			*) die "Unknown option: $1 (see --help)" ;;
		esac
	done

	require_command git curl sha256sum
	require_helium_checkout
	if ((check_only)); then
		require_docker_access
	else
		require_root
		require_docker_access
		acquire_lock maintenance
	fi
	git_repo rev-parse --is-inside-work-tree >/dev/null 2>&1 ||
		die "${HELIUM_ROOT} is not a git checkout. Reinstall with scripts/install.sh."

	if ((do_rollback)); then
		manual_rollback
		return
	fi

	channel="${channel:-$(env_get HELIUM_UPDATE_CHANNEL stable)}"

	local current_version current_commit target target_ref target_commit target_version
	current_version="$(local_version)"
	current_commit="$(git_repo rev-parse HEAD)"
	target="$(resolve_target "$channel" "$requested")"
	read -r target_ref target_commit target_version <<<"$target"
	[[ -n "$target_commit" ]] || die "Could not resolve the update target."

	log_info "Installed: ${current_version} (${current_commit:0:12})"
	log_info "Target:    ${target_version} (${target_commit:0:12}, ${target_ref})"

	if [[ "$target_commit" == "$current_commit" ]] && ((!force)); then
		log_ok "Helium is up to date."
		return 0
	fi
	if [[ "$channel" == "stable" && -z "$requested" ]] && ! semver_gt "$target_version" "$current_version" && ((!force)); then
		log_ok "No newer release available (latest: ${target_version})."
		return 0
	fi
	if ((check_only)); then
		log_info "Update available: ${current_version} -> ${target_version}"
		log_info "Release notes: https://github.com/${HELIUM_GITHUB_REPO}/releases"
		exit "$EXIT_UPDATE_AVAILABLE"
	fi
	if [[ -n "$requested" ]] && semver_gt "$current_version" "$target_version" && ((!force)); then
		die "${target_version} is older than the installed ${current_version}. Use --force to downgrade (the database is NOT downgraded automatically)."
	fi

	if [[ -n "$(git_repo status --porcelain --untracked-files=no)" ]]; then
		log_warn "Tracked files were modified locally:"
		git_repo status --short --untracked-files=no >&2
		if ((!force)); then
			die "Move local changes to docker-compose.override.yml / .env, or re-run with --force to discard them."
		fi
	fi

	confirm "Update Helium from ${current_version} to ${target_version}?" y || die "Aborted."

	# 1. Backup ----------------------------------------------------------------
	log_info "Creating pre-update backup..."
	local backup_dir
	backup_dir="$(backup_create pre-update "$with_uploads")"
	backup_prune pre-update "$(env_get HELIUM_BACKUP_KEEP 10)" || true
	snapshot_images
	{
		printf 'PREVIOUS_COMMIT=%s\n' "$current_commit"
		printf 'PREVIOUS_VERSION=%s\n' "$current_version"
		printf 'TARGET_COMMIT=%s\n' "$target_commit"
		printf 'TARGET_VERSION=%s\n' "$target_version"
		printf 'BACKUP_DIR=%s\n' "$backup_dir"
		printf 'STARTED_AT=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
	} >"$STATE_FILE"
	chmod 0600 "$STATE_FILE"

	# From here on, any failure triggers an automatic rollback.
	local failed=0

	# 2. Fetch new code ----------------------------------------------------------
	log_info "Checking out ${target_version}..."
	if ! git_repo checkout --quiet --force --detach "$target_commit"; then
		failed=1
	else
		fix_mount_permissions "$HELIUM_ROOT"
	fi

	# 3. Pull base images, rebuild, restart -------------------------------------
	if ((!failed)); then
		export HELIUM_COMMIT="${target_commit:0:12}"
		log_info "Pulling updated third-party images..."
		pull_third_party_images || log_warn "Some images could not be pulled; continuing with the local copies."
		if ! prepare_images "$target_ref" "$target_commit"; then
			failed=1
		else
			log_info "Starting containers (database migrations run automatically)..."
			compose up -d --no-build --remove-orphans || failed=1
		fi
	fi

	# 4. Health checks -----------------------------------------------------------
	if ((!failed)); then
		log_info "Waiting for Helium to become healthy..."
		if ! wait_healthy server 300 || ! check_migrations; then
			failed=1
		elif ! { sync_domain_env || true; } || ! wait_http_healthy 120; then
			log_error "https://$(env_get HELIUM_DOMAIN)/api/health is not reachable through Caddy."
			failed=1
		fi
	fi

	if ((failed)); then
		log_error "Update to ${target_version} failed."
		compose logs --no-color --tail 80 server migrate caddy >&2 || true
		if rollback "$current_commit" "$backup_dir"; then
			printf 'RESULT=rolled_back\n' >>"$STATE_FILE"
			exit 2
		fi
		printf 'RESULT=rollback_failed\n' >>"$STATE_FILE"
		exit 3
	fi

	printf 'RESULT=success\nFINISHED_AT=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >>"$STATE_FILE"

	# 5. Cleanup -----------------------------------------------------------------
	log_info "Removing unused Docker images..."
	remove_release_images "$(env_get HELIUM_SERVER_IMAGE)" "$(env_get HELIUM_CADDY_IMAGE)" \
		"$(env_get HELIUM_SERVER_IMAGE "" "${backup_dir}/env")" "$(env_get HELIUM_CADDY_IMAGE "" "${backup_dir}/env")"
	docker image prune -f >/dev/null || true

	log_ok "Helium updated: ${current_version} -> $(local_version) (${target_commit:0:12})."
	log_info "Pre-update backup: ${backup_dir}"
	log_info "To undo this update: sudo ./scripts/update.sh --rollback"
}

main "$@"
