#!/usr/bin/env bash
# Shared helpers for Helium's operational scripts (update.sh, backup.sh,
# restore.sh). Sourced, never executed directly.
#
# Callers must set HELIUM_ROOT (the repository checkout containing
# docker-compose.yml and .env) before sourcing this file.

if [[ -n "${HELIUM_COMMON_SOURCED:-}" ]]; then
	return 0
fi
HELIUM_COMMON_SOURCED=1

: "${HELIUM_ROOT:?HELIUM_ROOT must be set before sourcing common.sh}"

HELIUM_SERVER_UID=10001
HELIUM_REPO_URL="${HELIUM_REPO_URL:-https://github.com/ArgonHC/Helium.git}"
HELIUM_GITHUB_REPO="${HELIUM_GITHUB_REPO:-ArgonHC/Helium}"
HELIUM_BACKUP_DIR="${HELIUM_BACKUP_DIR:-${HELIUM_ROOT}/backups}"

# -----------------------------------------------------------------------------
# Output
# -----------------------------------------------------------------------------

if [[ -t 2 && -z "${NO_COLOR:-}" ]]; then
	C_RESET=$'\033[0m'
	C_BOLD=$'\033[1m'
	C_RED=$'\033[31m'
	C_GREEN=$'\033[32m'
	C_YELLOW=$'\033[33m'
	C_BLUE=$'\033[34m'
else
	C_RESET=""
	C_BOLD=""
	C_RED=""
	C_GREEN=""
	C_YELLOW=""
	C_BLUE=""
fi

log_info() { printf '%s==>%s %s\n' "${C_BLUE}${C_BOLD}" "${C_RESET}" "$*" >&2; }
log_ok() { printf '%s ok%s %s\n' "${C_GREEN}${C_BOLD}" "${C_RESET}" "$*" >&2; }
log_warn() { printf '%swarn%s %s\n' "${C_YELLOW}${C_BOLD}" "${C_RESET}" "$*" >&2; }
log_error() { printf '%serror%s %s\n' "${C_RED}${C_BOLD}" "${C_RESET}" "$*" >&2; }
die() {
	log_error "$*"
	exit 1
}

# confirm "Question?" [default y|n]. Honours HELIUM_ASSUME_YES=1.
confirm() {
	local question="$1" default="${2:-n}" answer prompt
	if [[ "${HELIUM_ASSUME_YES:-0}" == "1" ]]; then
		return 0
	fi
	if [[ ! -t 0 ]]; then
		[[ "$default" == "y" ]]
		return
	fi
	if [[ "$default" == "y" ]]; then prompt="[Y/n]"; else prompt="[y/N]"; fi
	read -r -p "${question} ${prompt} " answer || answer=""
	answer="${answer:-$default}"
	[[ "$answer" =~ ^[YyJj] ]]
}

# -----------------------------------------------------------------------------
# Preconditions
# -----------------------------------------------------------------------------

require_command() {
	local cmd
	for cmd in "$@"; do
		command -v "$cmd" >/dev/null 2>&1 || die "Required command '$cmd' not found."
	done
}

# Root, or a user that can talk to the Docker daemon.
require_docker_access() {
	require_command docker
	if ! docker info >/dev/null 2>&1; then
		if [[ "${EUID}" -ne 0 ]]; then
			die "Cannot access the Docker daemon. Run with sudo or as a member of the 'docker' group."
		fi
		die "The Docker daemon is not running. Start it with: systemctl start docker"
	fi
	docker compose version >/dev/null 2>&1 || die "The Docker Compose plugin ('docker compose') is not installed."
}

require_root() {
	[[ "${EUID}" -eq 0 ]] || die "This script must be run as root (use sudo)."
}

require_helium_checkout() {
	[[ -f "${HELIUM_ROOT}/docker-compose.yml" ]] || die "${HELIUM_ROOT} does not look like a Helium installation (docker-compose.yml missing)."
	[[ -f "${HELIUM_ROOT}/.env" ]] || die "${HELIUM_ROOT}/.env not found. Run scripts/install.sh first."
}

# Serialises maintenance operations (update, backup, restore).
acquire_lock() {
	local name="${1:-maintenance}" lock_file
	lock_file="${HELIUM_ROOT}/.helium-${name}.lock"
	if command -v flock >/dev/null 2>&1; then
		exec 9>"$lock_file"
		flock -n 9 || die "Another Helium maintenance task is running (lock: ${lock_file})."
	fi
}

# -----------------------------------------------------------------------------
# .env handling (parsed, never sourced: values are data, not shell code)
# -----------------------------------------------------------------------------

env_get() {
	local key="$1" default="${2:-}" file="${3:-${HELIUM_ROOT}/.env}" line value
	line="$(grep -E "^[[:space:]]*${key}=" "$file" 2>/dev/null | tail -n 1 || true)"
	if [[ -z "$line" ]]; then
		printf '%s' "$default"
		return 0
	fi
	value="${line#*=}"
	# Strip one level of matching quotes.
	if [[ "$value" =~ ^\"(.*)\"$ ]] || [[ "$value" =~ ^\'(.*)\'$ ]]; then
		value="${BASH_REMATCH[1]}"
	fi
	if [[ -z "$value" ]]; then
		value="$default"
	fi
	printf '%s' "$value"
}

# env_set KEY VALUE [file]: replaces or appends KEY, keeps file mode 0600.
env_set() {
	local key="$1" value="$2" file="${3:-${HELIUM_ROOT}/.env}" tmp
	tmp="$(mktemp "${file}.XXXXXX")"
	chmod 600 "$tmp"
	if [[ -f "$file" ]] && grep -qE "^[[:space:]]*${key}=" "$file"; then
		awk -v k="$key" -v v="$value" '
			BEGIN { done = 0 }
			$0 ~ "^[[:space:]]*" k "=" { if (!done) { print k "=" v; done = 1 }; next }
			{ print }
		' "$file" >"$tmp"
	else
		[[ -f "$file" ]] && cat "$file" >"$tmp"
		printf '%s=%s\n' "$key" "$value" >>"$tmp"
	fi
	mv -f "$tmp" "$file"
}

# -----------------------------------------------------------------------------
# Docker Compose
# -----------------------------------------------------------------------------

compose() {
	(cd "$HELIUM_ROOT" && docker compose "$@")
}

# Files that are bind-mounted into containers whose processes do not run as
# root (postgres, coturn) must be readable by everyone. The scripts run with
# a restrictive umask, which git applies to the files it checks out.
fix_mount_permissions() {
	local root="$1"
	chmod 0755 "${root}/deploy" "${root}/deploy/postgres" "${root}/deploy/postgres/initdb" "${root}/deploy/coturn"
	find "${root}/deploy/postgres/initdb" -type f -name '*.sh' -exec chmod 0755 {} +
	chmod 0644 "${root}/deploy/coturn/turnserver.conf" "${root}/Caddyfile"
}

# Builds one image at a time: building the web app and the Go server in
# parallel needs more memory than small servers have.
build_images() {
	compose build --pull server && compose build --pull caddy
}

# -----------------------------------------------------------------------------
# Images: published release images (HELIUM_IMAGES=registry, the default) or
# built from the checkout (HELIUM_IMAGES=build). The choice is recorded in
# .env (HELIUM_SERVER_IMAGE, HELIUM_CADDY_IMAGE, HELIUM_PULL_POLICY) so that
# a plain "docker compose up -d" runs the same images.
# -----------------------------------------------------------------------------

# The server image compose runs (also used for one-off containers).
server_image() {
	env_get HELIUM_SERVER_IMAGE helium/server:local
}

# release_image NAME TAG -> registry reference, e.g. ghcr.io/argonhc/helium-server:0.2.0
release_image() {
	local registry
	registry="$(env_get HELIUM_IMAGE_REGISTRY ghcr.io/argonhc)"
	printf '%s/%s:%s' "${registry%/}" "$1" "${2#v}"
}

is_release_tag() {
	[[ "$1" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]
}

# pull_release_images TAG COMMIT: pulls the published images of a release and
# checks that they were built from COMMIT. Fails when they are not available
# (older release, private package, registry unreachable).
pull_release_images() {
	local tag="$1" commit="$2" name ref revision
	for name in helium-server helium-caddy; do
		ref="$(release_image "$name" "$tag")"
		if ! docker pull --quiet "$ref" >/dev/null 2>&1; then
			log_warn "Image ${ref} is not available."
			return 1
		fi
		revision="$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$ref" 2>/dev/null || true)"
		if [[ -n "$commit" && "$revision" != "${commit:0:12}" ]]; then
			log_warn "Image ${ref} was built from ${revision:-an unknown commit}, expected ${commit:0:12}."
			return 1
		fi
	done
}

# prepare_images REF COMMIT: uses the release images when REF is a release
# tag and HELIUM_IMAGES is "registry"; otherwise, or when they cannot be
# pulled, builds the images from the checkout.
prepare_images() {
	local ref="$1" commit="$2"
	if [[ "$(env_get HELIUM_IMAGES registry)" == registry ]] && is_release_tag "$ref"; then
		log_info "Pulling the release images for ${ref}..."
		if pull_release_images "$ref" "$commit"; then
			env_set HELIUM_SERVER_IMAGE "$(release_image helium-server "$ref")"
			env_set HELIUM_CADDY_IMAGE "$(release_image helium-caddy "$ref")"
			env_set HELIUM_PULL_POLICY missing
			return 0
		fi
		log_warn "Building the images from source instead."
	fi
	env_set HELIUM_SERVER_IMAGE helium/server:local
	env_set HELIUM_CADDY_IMAGE helium/caddy:local
	env_set HELIUM_PULL_POLICY build
	log_info "Building Helium images (this takes a few minutes)..."
	build_images
}

# remove_release_images KEEP...: deletes downloaded release images except
# the given references (the running and the previous version).
remove_release_images() {
	local registry ref keep
	registry="$(env_get HELIUM_IMAGE_REGISTRY ghcr.io/argonhc)"
	while IFS= read -r ref; do
		[[ -n "$ref" && "$ref" != *"<none>"* ]] || continue
		for keep in "$@"; do
			[[ "$ref" == "$keep" ]] && continue 2
		done
		docker image rm "$ref" >/dev/null 2>&1 || true
	done < <(docker image ls --format '{{.Repository}}:{{.Tag}}' "${registry%/}/helium-server" 2>/dev/null
		docker image ls --format '{{.Repository}}:{{.Tag}}' "${registry%/}/helium-caddy" 2>/dev/null)
}

container_id() {
	compose ps -a -q "$1" 2>/dev/null | awk 'NR == 1'
}

# wait_healthy SERVICE TIMEOUT_SECONDS
wait_healthy() {
	local service="$1" timeout="${2:-180}" elapsed=0 cid status
	while ((elapsed < timeout)); do
		cid="$(container_id "$service")"
		if [[ -n "$cid" ]]; then
			status="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$cid" 2>/dev/null || echo unknown)"
			case "$status" in
				healthy) return 0 ;;
				exited | dead)
					log_error "Service '${service}' stopped unexpectedly."
					return 1
					;;
			esac
		fi
		sleep 3
		elapsed=$((elapsed + 3))
	done
	log_error "Service '${service}' did not become healthy within ${timeout}s."
	return 1
}

# Fails if the one-shot migration job exited with a non-zero code.
check_migrations() {
	local cid code
	cid="$(container_id migrate)"
	[[ -n "$cid" ]] || return 0
	code="$(docker inspect -f '{{.State.ExitCode}}' "$cid" 2>/dev/null || echo 1)"
	if [[ "$code" != "0" ]]; then
		log_error "Database migrations failed (exit code ${code}). Logs:"
		compose logs --no-color --tail 50 migrate >&2 || true
		return 1
	fi
}

# End-to-end health check through Caddy: https://<domain>/api/health,
# resolved to the local host so that it works before DNS propagation too.
# The certificate is not checked: it may be self-signed, uploaded, or still
# being requested from Let's Encrypt (the server serves a temporary
# self-signed one until then).
http_health_check() {
	local domain port url
	domain="$(env_get HELIUM_DOMAIN)"
	port="$(env_get HELIUM_HTTPS_PORT 443)"
	if is_ip_literal "$domain"; then
		url="https://${domain}:${port}/api/health"
		curl -fsS --max-time 10 --insecure "$url" >/dev/null
	else
		url="https://${domain}:${port}/api/health"
		curl -fsS --max-time 10 --insecure --resolve "${domain}:${port}:127.0.0.1" "$url" >/dev/null
	fi
}

# sync_domain_env writes a domain changed in Admin > Domain & certificate
# into .env (HELIUM_DOMAIN), so that the health checks, coturn and the
# messages of these scripts use it. Versions before 0.5.0 have no
# "helium domain" command; then nothing changes.
sync_domain_env() {
	local current effective
	current="$(env_get HELIUM_DOMAIN)"
	effective="$(compose exec -T server /usr/local/bin/helium domain 2>/dev/null | tr -d '\r' | tail -n 1)" || return 0
	[[ -n "$effective" && "$effective" != "$current" ]] || return 0
	[[ "$effective" =~ ^[a-z0-9.-]+$ ]] || return 0
	env_set HELIUM_DOMAIN "$effective"
	log_info "HELIUM_DOMAIN in .env set to ${effective} (changed in the admin panel)."
}

# wait_http_healthy TIMEOUT_SECONDS
wait_http_healthy() {
	local timeout="${1:-120}" elapsed=0
	while ((elapsed < timeout)); do
		if http_health_check 2>/dev/null; then
			return 0
		fi
		sleep 3
		elapsed=$((elapsed + 3))
	done
	return 1
}

is_ip_literal() {
	[[ "$1" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || [[ "$1" =~ ^\[?[0-9A-Fa-f:]+\]?$ ]]
}

is_local_name() {
	case "$1" in
		localhost | *.localhost | *.local | *.internal | *.lan | *.home.arpa | *.test) return 0 ;;
	esac
	is_ip_literal "$1"
}

# -----------------------------------------------------------------------------
# Versions
# -----------------------------------------------------------------------------

git_repo() {
	git -C "$HELIUM_ROOT" -c safe.directory="$HELIUM_ROOT" "$@"
}

local_version() {
	local v
	v="$(tr -d '[:space:]' <"${HELIUM_ROOT}/VERSION" 2>/dev/null || true)"
	printf 'v%s' "${v:-0.0.0}"
}

local_commit() {
	git_repo rev-parse --short=12 HEAD 2>/dev/null || echo unknown
}

# semver_gt A B: true if A > B (leading "v" optional, pre-release aware).
semver_gt() {
	local a="${1#v}" b="${2#v}" a_core b_core a_pre b_pre i
	a_core="${a%%-*}"
	b_core="${b%%-*}"
	[[ "$a" == *-* ]] && a_pre="${a#*-}" || a_pre=""
	[[ "$b" == *-* ]] && b_pre="${b#*-}" || b_pre=""
	local -a av bv
	IFS=. read -r -a av <<<"$a_core"
	IFS=. read -r -a bv <<<"$b_core"
	for i in 0 1 2; do
		local x="${av[i]:-0}" y="${bv[i]:-0}"
		x="${x//[^0-9]/}"
		y="${y//[^0-9]/}"
		((10#${x:-0} > 10#${y:-0})) && return 0
		((10#${x:-0} < 10#${y:-0})) && return 1
	done
	# Equal core: a release is newer than any pre-release of it.
	if [[ -z "$a_pre" && -n "$b_pre" ]]; then return 0; fi
	if [[ -n "$a_pre" && -z "$b_pre" ]]; then return 1; fi
	[[ -n "$a_pre" && "$a_pre" > "$b_pre" ]]
}

# Latest release tag from the GitHub Releases API, falling back to the
# highest semver tag from git if the API is unreachable or rate-limited.
latest_release_tag() {
	local api="https://api.github.com/repos/${HELIUM_GITHUB_REPO}/releases/latest" body tag="" token
	token="$(env_get HELIUM_GITHUB_TOKEN)"
	local -a auth=()
	[[ -n "$token" ]] && auth=(-H "Authorization: Bearer ${token}")
	if body="$(curl -fsSL --max-time 15 -H 'Accept: application/vnd.github+json' -H 'X-GitHub-Api-Version: 2022-11-28' "${auth[@]}" "$api" 2>/dev/null)"; then
		tag="$(printf '%s' "$body" | grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"[^"]+"' | awk 'NR == 1' | sed -E 's/.*"([^"]+)"$/\1/')"
	fi
	if [[ -z "$tag" ]]; then
		tag="$(git_repo ls-remote --tags --refs origin 'v*' 2>/dev/null |
			awk -F/ '{print $3}' | grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n 1 || true)"
	fi
	[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || return 1
	printf '%s' "$tag"
}

# -----------------------------------------------------------------------------
# Backups
#
# Layout: backups/<kind>-<YYYYmmdd-HHMMSS>/
#   database.dump   pg_dump custom format (compressed)
#   env             copy of .env (mode 0600, root only)
#   config/         Caddyfile, coturn config, compose override
#   uploads.tar.gz  optional: uploaded files volume
#   manifest.json   metadata (version, commit, kind, timestamp)
#   SHA256SUMS      checksums of all files above
# -----------------------------------------------------------------------------

compose_project_name() {
	local name
	name="$(compose config --format json 2>/dev/null | grep -oE '"name"[[:space:]]*:[[:space:]]*"[^"]+"' | awk 'NR == 1' | sed -E 's/.*"([^"]+)"$/\1/')"
	printf '%s' "${name:-helium}"
}

ensure_backup_dir() {
	mkdir -p "$HELIUM_BACKUP_DIR"
	chmod 0700 "$HELIUM_BACKUP_DIR"
	# The server container (uid 10001) lists and creates backups for the admin panel.
	chown "${HELIUM_SERVER_UID}:${HELIUM_SERVER_UID}" "$HELIUM_BACKUP_DIR" 2>/dev/null || true
}

# backup_create KIND WITH_UPLOADS(0|1) -> prints the backup directory path.
backup_create() {
	local kind="$1" with_uploads="${2:-0}" stamp dir db_user db_name project
	[[ "$kind" =~ ^(manual|scheduled|pre-update)$ ]] || die "Invalid backup kind: ${kind}"
	ensure_backup_dir
	stamp="$(date -u +%Y%m%d-%H%M%S)"
	dir="${HELIUM_BACKUP_DIR}/${kind}-${stamp}"
	mkdir -m 0700 "$dir" || die "Backup directory ${dir} already exists."

	db_user="$(env_get POSTGRES_USER helium)"
	db_name="$(env_get POSTGRES_DB helium)"

	log_info "Dumping PostgreSQL database '${db_name}'..."
	if [[ -z "$(compose ps -q --status running postgres 2>/dev/null)" ]]; then
		compose up -d postgres >/dev/null
		wait_healthy postgres 120 || {
			rm -rf "$dir"
			die "PostgreSQL is not available."
		}
	fi
	if ! compose exec -T postgres pg_dump --username "$db_user" --dbname "$db_name" \
		--format custom --compress 6 --no-password >"${dir}/database.dump"; then
		rm -rf "$dir"
		die "pg_dump failed."
	fi
	# Verify the archive is readable.
	if ! compose exec -T postgres pg_restore --list >/dev/null <"${dir}/database.dump"; then
		rm -rf "$dir"
		die "The database dump is not readable (pg_restore --list failed)."
	fi

	log_info "Saving configuration..."
	install -m 0600 "${HELIUM_ROOT}/.env" "${dir}/env"
	mkdir -m 0700 "${dir}/config"
	local f
	for f in Caddyfile docker-compose.yml docker-compose.override.yml deploy/coturn/turnserver.conf VERSION; do
		if [[ -f "${HELIUM_ROOT}/${f}" ]]; then
			mkdir -p "${dir}/config/$(dirname "$f")"
			cp -p "${HELIUM_ROOT}/${f}" "${dir}/config/${f}"
		fi
	done

	if [[ "$with_uploads" == "1" ]]; then
		project="$(compose_project_name)"
		log_info "Archiving uploaded files (volume ${project}_uploads)..."
		if ! docker run --rm --network none --entrypoint tar \
			-v "${project}_uploads:/data:ro" "$(server_image)" \
			-C /data -czf - . >"${dir}/uploads.tar.gz"; then
			rm -rf "$dir"
			die "Archiving uploads failed."
		fi
	fi

	cat >"${dir}/manifest.json" <<EOF
{
  "format": 1,
  "kind": "${kind}",
  "created_at": "$(date -u +%Y-%m-%dT%H:%M:%SZ)",
  "version": "$(local_version)",
  "commit": "$(local_commit)",
  "database": "${db_name}",
  "includes_uploads": $([[ "$with_uploads" == "1" ]] && echo true || echo false)
}
EOF
	local sums
	sums="$(cd "$dir" && find . -type f -print0 | sort -z | xargs -0 sha256sum)"
	printf '%s\n' "$sums" >"${dir}/SHA256SUMS"

	# Readable by the server container for the admin panel, except the
	# secrets (env), which stay root-only.
	chown -R "${HELIUM_SERVER_UID}:${HELIUM_SERVER_UID}" "$dir" 2>/dev/null || true
	chown 0:0 "${dir}/env" 2>/dev/null || true
	chmod 0600 "${dir}/env"

	log_ok "Backup written to ${dir} ($(du -sh "$dir" | cut -f1))"
	printf '%s\n' "$dir"
}

backup_verify() {
	local dir="$1"
	[[ -f "${dir}/database.dump" && -f "${dir}/manifest.json" ]] || die "${dir} is not a Helium backup."
	if [[ -f "${dir}/SHA256SUMS" ]]; then
		(cd "$dir" && sha256sum --quiet -c SHA256SUMS) || die "Checksum verification failed for ${dir}."
	fi
}

# backup_prune KIND KEEP: keeps the newest KEEP backups of KIND. Backups
# made by the server's own schedule follow the retention set in the admin
# panel and are skipped here.
backup_prune() {
	local kind="$1" keep="$2" old
	[[ "$keep" =~ ^[0-9]+$ ]] && ((keep > 0)) || return 0
	while IFS= read -r old; do
		[[ -n "$old" ]] || continue
		log_info "Removing old backup ${old}"
		rm -rf -- "$old"
	done < <(backup_dirs "$kind" | sort -r | tail -n "+$((keep + 1))")
}

# backup_dirs KIND: lists backup directories of KIND not made by the
# server's schedule.
backup_dirs() {
	local dir
	while IFS= read -r dir; do
		grep -qs '"source": *"schedule"' "${dir}/manifest.json" || printf '%s\n' "$dir"
	done < <(find "$HELIUM_BACKUP_DIR" -mindepth 1 -maxdepth 1 -type d -name "${1}-*")
}

# backup_restore_database DIR: replaces the database with the dump in DIR.
# The server must be stopped by the caller.
backup_restore_database() {
	local dir="$1" db_user db_name
	db_user="$(env_get POSTGRES_USER helium)"
	db_name="$(env_get POSTGRES_DB helium)"
	compose up -d postgres >/dev/null
	wait_healthy postgres 120 || die "PostgreSQL is not available."
	log_info "Recreating database '${db_name}'..."
	compose exec -T postgres dropdb --username "$db_user" --if-exists --force "$db_name" ||
		die "Could not drop database ${db_name}."
	compose exec -T postgres createdb --username "$db_user" --owner "$db_user" "$db_name" ||
		die "Could not create database ${db_name}."
	log_info "Restoring database dump..."
	compose exec -T postgres pg_restore --username "$db_user" --dbname "$db_name" \
		--exit-on-error --single-transaction <"${dir}/database.dump" ||
		die "pg_restore failed."
	# Re-apply database-level privileges for the runtime role.
	compose exec -T postgres psql --username "$db_user" --dbname "$db_name" -v ON_ERROR_STOP=1 -q \
		-c "REVOKE ALL ON DATABASE \"${db_name}\" FROM PUBLIC; GRANT CONNECT, TEMPORARY ON DATABASE \"${db_name}\" TO helium_app;" ||
		die "Could not restore database privileges."
}

# backup_restore_uploads DIR
backup_restore_uploads() {
	local dir="$1" project
	[[ -f "${dir}/uploads.tar.gz" ]] || die "Backup ${dir} contains no uploads archive."
	project="$(compose_project_name)"
	log_info "Restoring uploaded files into volume ${project}_uploads..."
	docker volume create "${project}_uploads" >/dev/null
	docker run --rm -i --network none --user 0 --entrypoint sh \
		-v "${project}_uploads:/data" "$(server_image)" \
		-c 'find /data -mindepth 1 -delete && tar -C /data -xzf - && chown -R 10001:10001 /data && chmod 0700 /data' \
		<"${dir}/uploads.tar.gz" || die "Restoring uploads failed."
}
