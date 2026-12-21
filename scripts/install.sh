#!/usr/bin/env bash
# Helium installer for Debian, Ubuntu, Fedora, RHEL/Rocky/AlmaLinux, Arch Linux
# and openSUSE (plus most of their derivatives).
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/ArgonHC/Helium/main/scripts/install.sh -o install.sh
#   sudo bash install.sh [options]
# or, from a checkout:
#   sudo ./scripts/install.sh [options]
#
# Options:
#   --domain NAME              public domain (or "localhost" / LAN IP for testing)
#   --email ADDRESS            Let's Encrypt account e-mail
#   --public-ip IP             public IPv4 address used for WebRTC media / TURN
#   --admin-user NAME          initial administrator user name
#   --admin-email ADDRESS      initial administrator e-mail (optional)
#   --admin-password-file F    read the administrator password from file F
#                              (or set HELIUM_ADMIN_PASSWORD in the environment)
#   --registration MODE        closed | invite | open (default: invite)
#   --dir PATH                 installation directory (default: /opt/helium)
#   --version vX.Y.Z           install a specific release (default: latest release)
#   --channel stable|main      follow releases (default) or the main branch
#   --configure-firewall       open the required ports in ufw/firewalld
#   --no-firewall              never touch the host firewall
#   --skip-docker-install      fail instead of installing Docker
#   --tls-mode auto|acme|internal
#   -y, --unattended           non-interactive; missing values are generated or defaulted
#   -h, --help                 show this help
set -Eeuo pipefail
umask 027

REPO_URL="${HELIUM_REPO_URL:-https://github.com/ArgonHC/Helium.git}"
GITHUB_REPO="${HELIUM_GITHUB_REPO:-ArgonHC/Helium}"
SERVER_UID=10001
MIN_DOCKER_MAJOR=24

# -----------------------------------------------------------------------------
# Output helpers
# -----------------------------------------------------------------------------

if [[ -t 2 && -z "${NO_COLOR:-}" ]]; then
	C_RESET=$'\033[0m' C_BOLD=$'\033[1m' C_RED=$'\033[31m' C_GREEN=$'\033[32m' C_YELLOW=$'\033[33m' C_BLUE=$'\033[34m'
else
	C_RESET="" C_BOLD="" C_RED="" C_GREEN="" C_YELLOW="" C_BLUE=""
fi
log_info() { printf '%s==>%s %s\n' "${C_BLUE}${C_BOLD}" "${C_RESET}" "$*" >&2; }
log_ok() { printf '%s ok%s %s\n' "${C_GREEN}${C_BOLD}" "${C_RESET}" "$*" >&2; }
log_warn() { printf '%swarn%s %s\n' "${C_YELLOW}${C_BOLD}" "${C_RESET}" "$*" >&2; }
log_error() { printf '%serror%s %s\n' "${C_RED}${C_BOLD}" "${C_RESET}" "$*" >&2; }
die() {
	log_error "$*"
	exit 1
}
trap 'log_error "Installation failed at line ${LINENO}: ${BASH_COMMAND}"' ERR

usage() {
	sed -n '2,29p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'
}

# -----------------------------------------------------------------------------
# Options
# -----------------------------------------------------------------------------

OPT_DOMAIN=""
OPT_EMAIL=""
OPT_PUBLIC_IP=""
OPT_ADMIN_USER=""
OPT_ADMIN_EMAIL=""
OPT_ADMIN_PASSWORD_FILE=""
OPT_REGISTRATION=""
OPT_DIR=""
OPT_VERSION=""
OPT_CHANNEL="stable"
OPT_FIREWALL="ask"
OPT_SKIP_DOCKER=0
OPT_TLS_MODE="auto"
UNATTENDED=0

parse_args() {
	while (($#)); do
		case "$1" in
			--domain) OPT_DOMAIN="${2:?}"; shift 2 ;;
			--email) OPT_EMAIL="${2:?}"; shift 2 ;;
			--public-ip) OPT_PUBLIC_IP="${2:?}"; shift 2 ;;
			--admin-user) OPT_ADMIN_USER="${2:?}"; shift 2 ;;
			--admin-email) OPT_ADMIN_EMAIL="${2:?}"; shift 2 ;;
			--admin-password-file) OPT_ADMIN_PASSWORD_FILE="${2:?}"; shift 2 ;;
			--registration) OPT_REGISTRATION="${2:?}"; shift 2 ;;
			--dir) OPT_DIR="${2:?}"; shift 2 ;;
			--version) OPT_VERSION="${2:?}"; shift 2 ;;
			--channel) OPT_CHANNEL="${2:?}"; shift 2 ;;
			--configure-firewall) OPT_FIREWALL="yes"; shift ;;
			--no-firewall) OPT_FIREWALL="no"; shift ;;
			--skip-docker-install) OPT_SKIP_DOCKER=1; shift ;;
			--tls-mode) OPT_TLS_MODE="${2:?}"; shift 2 ;;
			-y | --unattended | --yes) UNATTENDED=1; shift ;;
			-h | --help) usage; exit 0 ;;
			*) die "Unknown option: $1 (see --help)" ;;
		esac
	done
	[[ "$OPT_CHANNEL" =~ ^(stable|main)$ ]] || die "--channel must be stable or main."
	[[ "$OPT_TLS_MODE" =~ ^(auto|acme|internal)$ ]] || die "--tls-mode must be auto, acme or internal."
	[[ -z "$OPT_REGISTRATION" || "$OPT_REGISTRATION" =~ ^(closed|invite|open)$ ]] || die "--registration must be closed, invite or open."
	if [[ ! -t 0 ]]; then
		UNATTENDED=1
	fi
}

# -----------------------------------------------------------------------------
# Prompts
# -----------------------------------------------------------------------------

# ask VAR_NAME "Question" DEFAULT [validator]
ask() {
	local __var="$1" question="$2" default="${3:-}" validator="${4:-}" answer
	while true; do
		if ((UNATTENDED)); then
			answer="$default"
		else
			if [[ -n "$default" ]]; then
				read -r -p "${question} [${default}]: " answer </dev/tty || answer=""
				answer="${answer:-$default}"
			else
				read -r -p "${question}: " answer </dev/tty || answer=""
			fi
		fi
		if [[ -z "$validator" ]] || "$validator" "$answer"; then
			printf -v "$__var" '%s' "$answer"
			return 0
		fi
		((UNATTENDED)) && die "Invalid value for '${question}': '${answer}'"
		log_warn "Invalid value, please try again."
	done
}

confirm() {
	local question="$1" default="${2:-n}" answer prompt
	if ((UNATTENDED)); then
		[[ "$default" == "y" ]]
		return
	fi
	if [[ "$default" == "y" ]]; then prompt="[Y/n]"; else prompt="[y/N]"; fi
	read -r -p "${question} ${prompt} " answer </dev/tty || answer=""
	answer="${answer:-$default}"
	[[ "$answer" =~ ^[YyJj] ]]
}

valid_domain() {
	local d="$1"
	[[ "$d" == "localhost" ]] && return 0
	is_ipv4 "$d" && return 0
	[[ ${#d} -le 253 && "$d" =~ ^([A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?\.)+[A-Za-z]{2,63}$ ]]
}
valid_email() { [[ -z "$1" || "$1" =~ ^[^@[:space:]]+@[^@[:space:]]+\.[^@[:space:]]+$ ]]; }
valid_username() { [[ "$1" =~ ^[A-Za-z0-9_.-]{3,32}$ ]]; }
valid_registration() { [[ "$1" =~ ^(closed|invite|open)$ ]]; }
is_ipv4() {
	local ip="$1" IFS=. part
	[[ "$ip" =~ ^[0-9]{1,3}(\.[0-9]{1,3}){3}$ ]] || return 1
	for part in $ip; do ((10#$part <= 255)) || return 1; done
}
is_private_ipv4() {
	[[ "$1" =~ ^(10\.|127\.|169\.254\.|192\.168\.|172\.(1[6-9]|2[0-9]|3[01])\.|100\.(6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])\.) ]]
}
is_local_domain() {
	case "$1" in
		localhost | *.localhost | *.local | *.internal | *.lan | *.home.arpa | *.test) return 0 ;;
	esac
	is_ipv4 "$1"
}

read_password() {
	local __var="$1" pw1 pw2
	while true; do
		read -r -s -p "Administrator password (min. 12 characters): " pw1 </dev/tty || pw1=""
		printf '\n' >&2
		if ((${#pw1} < 12)); then
			log_warn "The password must be at least 12 characters long."
			continue
		fi
		read -r -s -p "Repeat password: " pw2 </dev/tty || pw2=""
		printf '\n' >&2
		if [[ "$pw1" != "$pw2" ]]; then
			log_warn "Passwords do not match."
			continue
		fi
		printf -v "$__var" '%s' "$pw1"
		return 0
	done
}

# -----------------------------------------------------------------------------
# Secrets
# -----------------------------------------------------------------------------

# random_alnum LENGTH: URL/.env safe random string from the kernel CSPRNG.
random_alnum() {
	local len="${1:-48}" out=""
	while ((${#out} < len)); do
		out+="$(head -c 256 /dev/urandom | LC_ALL=C tr -dc 'A-Za-z0-9')"
	done
	printf '%s' "${out:0:len}"
}

random_base64_32() {
	head -c 32 /dev/urandom | base64 | tr -d '\n'
}

# -----------------------------------------------------------------------------
# System detection
# -----------------------------------------------------------------------------

OS_ID=""
OS_ID_LIKE=""
OS_CODENAME=""
OS_PRETTY=""
PKG=""

detect_os() {
	[[ -r /etc/os-release ]] || die "/etc/os-release not found: unsupported operating system."
	# shellcheck disable=SC1091
	OS_ID="$(. /etc/os-release && printf '%s' "${ID:-}")"
	OS_ID_LIKE="$(. /etc/os-release && printf '%s' "${ID_LIKE:-}")"
	OS_CODENAME="$(. /etc/os-release && printf '%s' "${UBUNTU_CODENAME:-${VERSION_CODENAME:-}}")"
	OS_PRETTY="$(. /etc/os-release && printf '%s' "${PRETTY_NAME:-$ID}")"

	if command -v apt-get >/dev/null 2>&1; then
		PKG="apt"
	elif command -v dnf >/dev/null 2>&1; then
		PKG="dnf"
	elif command -v yum >/dev/null 2>&1; then
		PKG="yum"
	elif command -v pacman >/dev/null 2>&1; then
		PKG="pacman"
	elif command -v zypper >/dev/null 2>&1; then
		PKG="zypper"
	else
		die "No supported package manager found (apt, dnf, yum, pacman, zypper)."
	fi
	log_info "Detected ${OS_PRETTY} (package manager: ${PKG}, arch: $(uname -m))"
	case "$(uname -m)" in
		x86_64 | aarch64 | arm64) ;;
		*) log_warn "Architecture $(uname -m) is not officially supported." ;;
	esac
}

os_is() {
	local want
	for want in "$@"; do
		[[ "$OS_ID" == "$want" || " ${OS_ID_LIKE} " == *" ${want} "* ]] && return 0
	done
	return 1
}

pkg_install() {
	case "$PKG" in
		apt) DEBIAN_FRONTEND=noninteractive apt-get install -y -qq "$@" ;;
		dnf) dnf install -y -q "$@" ;;
		yum) yum install -y -q "$@" ;;
		pacman) pacman -S --noconfirm --needed "$@" ;;
		zypper) zypper --non-interactive --quiet install --no-recommends "$@" ;;
	esac
}

pkg_refresh() {
	case "$PKG" in
		apt) DEBIAN_FRONTEND=noninteractive apt-get update -qq ;;
		dnf) dnf makecache -q ;;
		yum) yum makecache -q ;;
		pacman) pacman -Sy --noconfirm ;;
		zypper) zypper --non-interactive --quiet refresh ;;
	esac
}

install_base_packages() {
	local -a missing=()
	command -v curl >/dev/null 2>&1 || missing+=(curl)
	command -v git >/dev/null 2>&1 || missing+=(git)
	command -v tar >/dev/null 2>&1 || missing+=(tar)
	command -v gzip >/dev/null 2>&1 || missing+=(gzip)
	command -v sha256sum >/dev/null 2>&1 || missing+=(coreutils)
	command -v flock >/dev/null 2>&1 || missing+=(util-linux)
	[[ -e /etc/ssl/certs/ca-certificates.crt || -e /etc/pki/tls/certs/ca-bundle.crt || -e /etc/ssl/ca-bundle.pem ]] || missing+=(ca-certificates)
	if ((${#missing[@]})); then
		log_info "Installing base packages: ${missing[*]}"
		pkg_refresh
		pkg_install "${missing[@]}"
	fi
}

# -----------------------------------------------------------------------------
# Docker installation (official repositories where available)
# -----------------------------------------------------------------------------

docker_ok() {
	command -v docker >/dev/null 2>&1 && docker compose version >/dev/null 2>&1
}

install_docker_apt() {
	local distro codename
	if os_is ubuntu; then
		distro="ubuntu"
	elif os_is debian raspbian; then
		distro="debian"
	else
		die "Unsupported apt-based distribution: ${OS_ID}"
	fi
	codename="$OS_CODENAME"
	[[ -n "$codename" ]] || die "Could not determine the distribution codename."
	pkg_refresh
	pkg_install ca-certificates curl gnupg
	install -m 0755 -d /etc/apt/keyrings
	curl -fsSL "https://download.docker.com/linux/${distro}/gpg" -o /etc/apt/keyrings/docker.asc
	chmod a+r /etc/apt/keyrings/docker.asc
	printf 'deb [arch=%s signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/%s %s stable\n' \
		"$(dpkg --print-architecture)" "$distro" "$codename" >/etc/apt/sources.list.d/docker.list
	pkg_refresh
	pkg_install docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
}

install_docker_rpm() {
	local repo_distro repo_url
	if [[ "$OS_ID" == "fedora" ]]; then
		repo_distro="fedora"
	elif [[ "$OS_ID" == "rhel" ]]; then
		repo_distro="rhel"
	elif os_is rhel centos rocky almalinux ol; then
		repo_distro="centos"
	else
		die "Unsupported dnf/yum-based distribution: ${OS_ID}"
	fi
	repo_url="https://download.docker.com/linux/${repo_distro}/docker-ce.repo"
	# Podman's Docker compatibility shims conflict with docker-ce.
	"$PKG" remove -y -q podman-docker docker docker-client docker-common docker-latest docker-engine >/dev/null 2>&1 || true
	if [[ "$PKG" == "dnf" ]]; then
		dnf install -y -q dnf-plugins-core
		if grep -qE '^dnf5|^5\.' <<<"$(dnf --version 2>/dev/null)"; then
			dnf config-manager addrepo --overwrite --from-repofile="$repo_url"
		else
			dnf config-manager --add-repo "$repo_url"
		fi
	else
		yum install -y -q yum-utils
		yum-config-manager --add-repo "$repo_url"
	fi
	pkg_install docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
}

install_docker_pacman() {
	pkg_refresh
	pkg_install docker docker-compose docker-buildx
}

install_docker_zypper() {
	pkg_refresh
	pkg_install docker docker-compose
	pkg_install docker-buildx || log_warn "docker-buildx is not available in your repositories; using the classic builder."
}

ensure_docker() {
	if docker_ok; then
		log_ok "Docker $(docker version --format '{{.Server.Version}}' 2>/dev/null || echo '?') and $(docker compose version --short 2>/dev/null | sed 's/^/Compose /') found."
	else
		((OPT_SKIP_DOCKER)) && die "Docker with the Compose plugin is required (--skip-docker-install was given)."
		log_info "Installing Docker Engine and the Compose plugin..."
		case "$PKG" in
			apt) install_docker_apt ;;
			dnf | yum) install_docker_rpm ;;
			pacman) install_docker_pacman ;;
			zypper) install_docker_zypper ;;
		esac
	fi

	if command -v systemctl >/dev/null 2>&1; then
		systemctl enable --now docker >/dev/null 2>&1 || systemctl start docker || true
	fi
	local i
	for i in $(seq 1 30); do
		docker info >/dev/null 2>&1 && break
		sleep 1
		((i == 30)) && die "The Docker daemon did not start. Check: journalctl -u docker"
	done
	docker compose version >/dev/null 2>&1 || die "The Docker Compose plugin is missing ('docker compose' does not work)."

	local version major
	version="$(docker version --format '{{.Server.Version}}' 2>/dev/null || echo 0)"
	major="${version%%.*}"
	if [[ "$major" =~ ^[0-9]+$ ]] && ((major < MIN_DOCKER_MAJOR)); then
		die "Docker ${version} is too old; Helium needs Docker ${MIN_DOCKER_MAJOR} or newer."
	fi
	log_ok "Docker ${version} is ready."
}

# -----------------------------------------------------------------------------
# Source checkout
# -----------------------------------------------------------------------------

INSTALL_DIR=""

git_in() {
	git -C "$INSTALL_DIR" -c safe.directory="$INSTALL_DIR" "$@"
}

latest_release_tag() {
	local body tag=""
	if body="$(curl -fsSL --max-time 15 -H 'Accept: application/vnd.github+json' "https://api.github.com/repos/${GITHUB_REPO}/releases/latest" 2>/dev/null)"; then
		tag="$(printf '%s' "$body" | grep -oE '"tag_name"[[:space:]]*:[[:space:]]*"[^"]+"' | awk 'NR == 1' | sed -E 's/.*"([^"]+)"$/\1/')"
	fi
	if [[ -z "$tag" ]]; then
		tag="$(git ls-remote --tags --refs "$REPO_URL" 'v*' 2>/dev/null | awk -F/ '{print $3}' |
			grep -E '^v[0-9]+\.[0-9]+\.[0-9]+$' | sort -V | tail -n 1 || true)"
	fi
	printf '%s' "$tag"
}

prepare_source() {
	local script_dir candidate
	script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
	candidate="$(cd "${script_dir}/.." && pwd)"

	if [[ -z "$OPT_DIR" && -f "${candidate}/docker-compose.yml" && -f "${candidate}/Caddyfile" ]]; then
		INSTALL_DIR="$candidate"
		log_info "Using the existing checkout in ${INSTALL_DIR}"
		return 0
	fi

	INSTALL_DIR="${OPT_DIR:-/opt/helium}"
	if [[ -d "${INSTALL_DIR}/.git" ]]; then
		log_info "Using the existing installation in ${INSTALL_DIR}"
		return 0
	fi
	if [[ -e "$INSTALL_DIR" && -n "$(ls -A "$INSTALL_DIR" 2>/dev/null)" ]]; then
		die "${INSTALL_DIR} exists and is not empty."
	fi

	local ref="$OPT_VERSION"
	if [[ -z "$ref" && "$OPT_CHANNEL" == "stable" ]]; then
		ref="$(latest_release_tag)"
		[[ -n "$ref" ]] || log_warn "No release published yet; installing the main branch."
	fi
	[[ -z "$ref" || "$ref" == v* ]] || ref="v${ref}"

	log_info "Cloning ${REPO_URL} ${ref:+(${ref}) }into ${INSTALL_DIR}..."
	mkdir -p "$(dirname "$INSTALL_DIR")"
	if [[ -n "$ref" ]]; then
		git clone --quiet --branch "$ref" "$REPO_URL" "$INSTALL_DIR" 2>/dev/null ||
			git clone --quiet "$REPO_URL" "$INSTALL_DIR"
		git_in checkout --quiet --detach "$ref" 2>/dev/null || die "Release ${ref} not found."
	else
		git clone --quiet --branch main "$REPO_URL" "$INSTALL_DIR"
	fi
	chmod 0750 "$INSTALL_DIR"
}

# -----------------------------------------------------------------------------
# Configuration (.env)
# -----------------------------------------------------------------------------

ENV_FILE=""
ADMIN_USER=""
ADMIN_EMAIL=""
ADMIN_PASSWORD=""
ADMIN_PASSWORD_GENERATED=0

env_get() {
	local key="$1" line value
	line="$(grep -E "^[[:space:]]*${key}=" "$ENV_FILE" 2>/dev/null | tail -n 1 || true)"
	value="${line#*=}"
	if [[ "$value" =~ ^\"(.*)\"$ ]] || [[ "$value" =~ ^\'(.*)\'$ ]]; then
		value="${BASH_REMATCH[1]}"
	fi
	printf '%s' "$value"
}

env_set() {
	local key="$1" value="$2" tmp
	tmp="$(mktemp "${ENV_FILE}.XXXXXX")"
	chmod 600 "$tmp"
	if grep -qE "^[[:space:]]*#?[[:space:]]*${key}=" "$ENV_FILE"; then
		awk -v k="$key" -v v="$value" '
			BEGIN { done = 0 }
			$0 ~ "^[[:space:]]*" k "=" { if (!done) { print k "=" v; done = 1 }; next }
			{ print }
			END { if (!done) print k "=" v }
		' "$ENV_FILE" >"$tmp"
	else
		cat "$ENV_FILE" >"$tmp"
		printf '%s=%s\n' "$key" "$value" >>"$tmp"
	fi
	mv -f "$tmp" "$ENV_FILE"
}

detect_public_ip() {
	local domain="$1" ip=""
	if ! is_local_domain "$domain"; then
		ip="$(getent ahostsv4 "$domain" 2>/dev/null | awk 'NR==1 {print $1}' || true)"
	elif is_ipv4 "$domain" && [[ "$domain" != 127.* ]]; then
		ip="$domain"
	fi
	if [[ -z "$ip" ]] && command -v ip >/dev/null 2>&1; then
		ip="$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for (i = 1; i < NF; i++) if ($i == "src") {print $(i + 1); exit}}' || true)"
	fi
	if [[ -z "$ip" ]] && command -v hostname >/dev/null 2>&1; then
		ip="$(hostname -I 2>/dev/null | awk '{print $1}' || true)"
	fi
	printf '%s' "$ip"
}

configure_env() {
	ENV_FILE="${INSTALL_DIR}/.env"
	if [[ -f "$ENV_FILE" ]]; then
		log_info "Found existing configuration ${ENV_FILE}"
		if confirm "Keep the existing configuration (recommended)?" y; then
			chmod 600 "$ENV_FILE"
			return 0
		fi
		cp -p "$ENV_FILE" "${ENV_FILE}.bak.$(date +%Y%m%d%H%M%S)"
		log_warn "Existing .env backed up. Note: database passwords of an existing installation do not change by editing .env."
	fi
	install -m 0600 "${INSTALL_DIR}/.env.example" "$ENV_FILE"

	local domain email public_ip registration tls_mode="$OPT_TLS_MODE" default_domain="$OPT_DOMAIN"
	if [[ -z "$default_domain" ]] && ((UNATTENDED)); then
		default_domain="localhost"
	fi
	printf '\n%sHelium configuration%s\n\n' "$C_BOLD" "$C_RESET" >&2
	ask domain "Domain name (e.g. chat.example.com, or localhost for testing)" "$default_domain" valid_domain
	if is_local_domain "$domain"; then
		log_info "Local name or IP detected: Helium creates a self-signed certificate."
		log_info "You can switch to a public domain with Let's Encrypt later in Admin > Domain & certificate."
		ask email "Contact e-mail for Let's Encrypt (optional)" "$OPT_EMAIL" valid_email
	else
		ask email "Contact e-mail for the Let's Encrypt account (optional)" "$OPT_EMAIL" valid_email
	fi
	ask public_ip "Public IPv4 address of this server (WebRTC media)" "${OPT_PUBLIC_IP:-$(detect_public_ip "$domain")}" is_ipv4
	ask registration "Registration mode (closed / invite / open)" "${OPT_REGISTRATION:-invite}" valid_registration

	env_set HELIUM_DOMAIN "$domain"
	env_set LETSENCRYPT_EMAIL "$email"
	env_set HELIUM_PUBLIC_IP "$public_ip"
	env_set HELIUM_TLS_MODE "$tls_mode"
	env_set HELIUM_REGISTRATION_MODE "$registration"
	env_set HELIUM_UPDATE_CHANNEL "$OPT_CHANNEL"

	log_info "Generating secrets..."
	env_set JWT_SECRET "$(random_alnum 64)"
	env_set TURN_SECRET "$(random_alnum 48)"
	env_set ENCRYPTION_KEY "$(random_base64_32)"
	env_set POSTGRES_PASSWORD "$(random_alnum 40)"
	env_set POSTGRES_APP_PASSWORD "$(random_alnum 40)"
	env_set REDIS_PASSWORD "$(random_alnum 40)"
	log_ok "Configuration written to ${ENV_FILE} (mode 0600)."

	if is_private_ipv4 "$public_ip" && ! is_local_domain "$domain"; then
		log_warn "${public_ip} is a private address. If this server is behind NAT, set HELIUM_PUBLIC_IP"
		log_warn "to the router's public IP and forward the ports listed below to this machine."
	fi
}

collect_admin() {
	ADMIN_USER="${OPT_ADMIN_USER:-}"
	ADMIN_EMAIL="${OPT_ADMIN_EMAIL:-}"
	ask ADMIN_USER "Administrator user name" "${ADMIN_USER:-admin}" valid_username
	ask ADMIN_EMAIL "Administrator e-mail (optional)" "$ADMIN_EMAIL" valid_email

	if [[ -n "$OPT_ADMIN_PASSWORD_FILE" ]]; then
		[[ -r "$OPT_ADMIN_PASSWORD_FILE" ]] || die "Cannot read ${OPT_ADMIN_PASSWORD_FILE}."
		ADMIN_PASSWORD="$(head -n 1 "$OPT_ADMIN_PASSWORD_FILE")"
	elif [[ -n "${HELIUM_ADMIN_PASSWORD:-}" ]]; then
		ADMIN_PASSWORD="$HELIUM_ADMIN_PASSWORD"
	elif ((UNATTENDED)); then
		ADMIN_PASSWORD="$(random_alnum 24)"
		ADMIN_PASSWORD_GENERATED=1
	else
		read_password ADMIN_PASSWORD
	fi
	((${#ADMIN_PASSWORD} >= 12)) || die "The administrator password must be at least 12 characters long."
}

# -----------------------------------------------------------------------------
# Host checks: DNS, ports, firewall
# -----------------------------------------------------------------------------

check_dns() {
	local domain public_ip resolved
	domain="$(env_get HELIUM_DOMAIN)"
	public_ip="$(env_get HELIUM_PUBLIC_IP)"
	is_local_domain "$domain" && return 0
	resolved="$(getent ahostsv4 "$domain" 2>/dev/null | awk '{print $1}' | sort -u | tr '\n' ' ' || true)"
	if [[ -z "$resolved" ]]; then
		log_warn "${domain} does not resolve yet. Let's Encrypt needs an A record pointing to ${public_ip}."
	elif [[ " ${resolved}" != *" ${public_ip} "* ]]; then
		log_warn "${domain} resolves to ${resolved}but HELIUM_PUBLIC_IP is ${public_ip}."
		log_warn "Certificates can only be issued if the domain points to this server (directly or via port forwarding)."
	else
		log_ok "DNS: ${domain} -> ${public_ip}"
	fi
}

check_ports() {
	command -v ss >/dev/null 2>&1 || return 0
	local -a busy=()
	local spec proto port
	for spec in "tcp:$(env_get HELIUM_HTTP_PORT)" "tcp:$(env_get HELIUM_HTTPS_PORT)" "tcp:$(env_get TURN_PORT)" "udp:$(env_get TURN_PORT)" "udp:$(env_get SFU_UDP_PORT)"; do
		proto="${spec%%:*}"
		port="${spec#*:}"
		[[ -n "$port" ]] || continue
		if [[ -n "$(ss -H -ln "--${proto}" "sport = :${port}" 2>/dev/null)" ]]; then
			# Ports held by an already running Helium stack are fine.
			if ! grep -q ":${port}->" <<<"$(docker ps --filter "label=com.docker.compose.project=helium" --format '{{.Ports}}')"; then
				busy+=("${port}/${proto}")
			fi
		fi
	done
	if ((${#busy[@]})); then
		log_warn "These ports are already in use by another program: ${busy[*]}"
		confirm "Continue anyway?" n || die "Free the ports (e.g. stop an existing web server) and run the installer again."
	fi
}

configure_firewall() {
	local http https turn sfu relay_min relay_max
	http="$(env_get HELIUM_HTTP_PORT)"
	https="$(env_get HELIUM_HTTPS_PORT)"
	turn="$(env_get TURN_PORT)"
	sfu="$(env_get SFU_UDP_PORT)"
	relay_min="$(env_get TURN_RELAY_MIN_PORT)"
	relay_max="$(env_get TURN_RELAY_MAX_PORT)"

	local fw=""
	if command -v ufw >/dev/null 2>&1 && grep -q "Status: active" <<<"$(ufw status 2>/dev/null)"; then
		fw="ufw"
	elif command -v firewall-cmd >/dev/null 2>&1 && firewall-cmd --state >/dev/null 2>&1; then
		fw="firewalld"
	fi

	if [[ -z "$fw" ]]; then
		log_info "No active host firewall (ufw/firewalld) detected."
		return 0
	fi
	log_info "Active firewall: ${fw}"
	if [[ "$OPT_FIREWALL" == "no" ]]; then
		log_warn "Skipping firewall configuration (--no-firewall). Open the ports listed below manually."
		return 0
	fi
	if [[ "$OPT_FIREWALL" == "ask" ]] && ! confirm "Open the required Helium ports in ${fw}?" y; then
		log_warn "Firewall left unchanged. Open the ports listed below manually."
		return 0
	fi
	case "$fw" in
		ufw)
			ufw allow "${http}/tcp" comment 'Helium HTTP (ACME)' >/dev/null
			ufw allow "${https}/tcp" comment 'Helium HTTPS' >/dev/null
			ufw allow "${https}/udp" comment 'Helium HTTP/3' >/dev/null
			ufw allow "${turn}/tcp" comment 'Helium STUN/TURN' >/dev/null
			ufw allow "${turn}/udp" comment 'Helium STUN/TURN' >/dev/null
			ufw allow "${sfu}/udp" comment 'Helium WebRTC SFU' >/dev/null
			ufw allow "${relay_min}:${relay_max}/udp" comment 'Helium TURN relay' >/dev/null
			;;
		firewalld)
			firewall-cmd --quiet --permanent --add-port="${http}/tcp" --add-port="${https}/tcp" --add-port="${https}/udp" \
				--add-port="${turn}/tcp" --add-port="${turn}/udp" --add-port="${sfu}/udp" \
				--add-port="${relay_min}-${relay_max}/udp"
			firewall-cmd --quiet --reload
			;;
	esac
	log_ok "Firewall rules added."
}

# -----------------------------------------------------------------------------
# Deployment
# -----------------------------------------------------------------------------

compose() {
	(cd "$INSTALL_DIR" && docker compose "$@")
}

# Files that are bind-mounted into containers whose processes do not run as
# root (postgres, coturn) must be readable by everyone. This script runs with
# a restrictive umask, which git applies to the files it checks out (same as
# fix_mount_permissions in lib/common.sh).
fix_mount_permissions() {
	chmod 0755 "${INSTALL_DIR}/deploy" "${INSTALL_DIR}/deploy/postgres" "${INSTALL_DIR}/deploy/postgres/initdb" "${INSTALL_DIR}/deploy/coturn"
	find "${INSTALL_DIR}/deploy/postgres/initdb" -type f -name '*.sh' -exec chmod 0755 {} +
	chmod 0644 "${INSTALL_DIR}/deploy/coturn/turnserver.conf" "${INSTALL_DIR}/Caddyfile"
}

wait_healthy() {
	local service="$1" timeout="$2" elapsed=0 cid status
	while ((elapsed < timeout)); do
		cid="$(compose ps -a -q "$service" 2>/dev/null | awk 'NR == 1')"
		if [[ -n "$cid" ]]; then
			status="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$cid" 2>/dev/null || echo unknown)"
			[[ "$status" == "healthy" ]] && return 0
			[[ "$status" == "exited" || "$status" == "dead" ]] && return 1
		fi
		sleep 3
		elapsed=$((elapsed + 3))
	done
	return 1
}

# use_release_images TAG COMMIT: pulls the published images of a release
# (built from COMMIT) and records them in .env. Fails for other checkouts,
# with HELIUM_IMAGES=build, or when the images cannot be pulled.
use_release_images() {
	local tag="$1" commit="$2" registry name ref revision
	[[ "$(env_get HELIUM_IMAGES)" != build ]] || return 1
	[[ "$tag" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || return 1
	registry="$(env_get HELIUM_IMAGE_REGISTRY)"
	registry="${registry:-ghcr.io/argonhc}"
	log_info "Pulling the release images for ${tag}..."
	for name in helium-server helium-caddy; do
		ref="${registry%/}/${name}:${tag#v}"
		if ! docker pull --quiet "$ref" >/dev/null 2>&1; then
			log_warn "Image ${ref} is not available; building from source instead."
			return 1
		fi
		revision="$(docker image inspect -f '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$ref" 2>/dev/null || true)"
		if [[ "$revision" != "${commit:0:12}" ]]; then
			log_warn "Image ${ref} does not match ${commit:0:12}; building from source instead."
			return 1
		fi
	done
	env_set HELIUM_SERVER_IMAGE "${registry%/}/helium-server:${tag#v}"
	env_set HELIUM_CADDY_IMAGE "${registry%/}/helium-caddy:${tag#v}"
	env_set HELIUM_PULL_POLICY missing
}

deploy() {
	mkdir -p "${INSTALL_DIR}/backups"
	chown "${SERVER_UID}:${SERVER_UID}" "${INSTALL_DIR}/backups"
	chmod 0700 "${INSTALL_DIR}/backups"

	HELIUM_COMMIT="$(git_in rev-parse --short=12 HEAD 2>/dev/null || echo unknown)"
	export HELIUM_COMMIT

	log_info "Pulling third-party images..."
	local -a services=()
	local svc
	while IFS= read -r svc; do
		case "$svc" in caddy | server | migrate | "") ;; *) services+=("$svc") ;; esac
	done < <(compose config --services)
	compose pull --quiet "${services[@]}"

	fix_mount_permissions

	local tag commit
	tag="$(git_in describe --tags --exact-match HEAD 2>/dev/null || true)"
	commit="$(git_in rev-parse HEAD 2>/dev/null || true)"
	if use_release_images "$tag" "$commit"; then
		log_ok "Using the published images for ${tag}."
	else
		env_set HELIUM_SERVER_IMAGE helium/server:local
		env_set HELIUM_CADDY_IMAGE helium/caddy:local
		env_set HELIUM_PULL_POLICY build
		# One image at a time: building the web app and the Go server in
		# parallel needs more memory than small servers have.
		log_info "Building Helium images (this takes a few minutes on the first run)..."
		compose build --pull server
		compose build --pull caddy
	fi

	log_info "Starting Helium..."
	if ! compose up -d --no-build --remove-orphans; then
		compose logs --no-color --tail 40 postgres redis migrate server >&2 || true
		die "Starting the containers failed. See the logs above or run: cd ${INSTALL_DIR} && docker compose logs"
	fi

	log_info "Waiting for the server to become healthy..."
	if ! wait_healthy server 300; then
		compose logs --no-color --tail 80 migrate server >&2 || true
		die "Helium did not start. See the logs above or run: cd ${INSTALL_DIR} && docker compose logs"
	fi
	wait_healthy caddy 120 || log_warn "Caddy is not healthy yet. Check: docker compose logs caddy"
	log_ok "All services are running."
}

create_admin() {
	log_info "Creating administrator account '${ADMIN_USER}'..."
	local -a args=(admin create --username "$ADMIN_USER" --role administrator --password-stdin)
	[[ -n "$ADMIN_EMAIL" ]] && args+=(--email "$ADMIN_EMAIL")
	local status=0
	printf '%s\n' "$ADMIN_PASSWORD" | compose exec -T server /usr/local/bin/helium "${args[@]}" || status=$?
	case "$status" in
		0) log_ok "Administrator '${ADMIN_USER}' created." ;;
		# Exit code 3: the user already exists (re-run of the installer).
		3)
			log_warn "User '${ADMIN_USER}' already exists; password unchanged."
			ADMIN_PASSWORD_GENERATED=0
			;;
		*) die "Creating the administrator failed (exit code ${status})." ;;
	esac
}

print_summary() {
	local domain https url
	domain="$(env_get HELIUM_DOMAIN)"
	https="$(env_get HELIUM_HTTPS_PORT)"
	url="https://${domain}"
	[[ "$https" != "443" ]] && url="${url}:${https}"

	printf '\n%s%sHelium is installed.%s\n\n' "$C_GREEN" "$C_BOLD" "$C_RESET"
	printf '  URL:             %s\n' "$url"
	printf '  Administrator:   %s\n' "$ADMIN_USER"
	if ((ADMIN_PASSWORD_GENERATED)); then
		printf '  Password:        %s   %s(shown only once - store it now)%s\n' "$ADMIN_PASSWORD" "$C_YELLOW" "$C_RESET"
	fi
	printf '  Install dir:     %s\n' "$INSTALL_DIR"
	printf '\n  Required inbound ports (host firewall AND cloud security group / router):\n'
	printf '    %s/tcp            HTTP (Let'"'"'s Encrypt challenge, redirect to HTTPS)\n' "$(env_get HELIUM_HTTP_PORT)"
	printf '    %s/tcp, %s/udp   HTTPS, HTTP/3\n' "$https" "$https"
	printf '    %s/tcp+udp       STUN/TURN\n' "$(env_get TURN_PORT)"
	printf '    %s-%s/udp  WebRTC media (SFU + TURN relay)\n' "$(env_get SFU_UDP_PORT)" "$(env_get TURN_RELAY_MAX_PORT)"
	printf '\n  Next steps:\n'
	printf '    1. Sign in as %s and set up two-factor authentication (required for admins).\n' "$ADMIN_USER"
	printf '    2. Back up %s/.env (contains ENCRYPTION_KEY) to a safe place.\n' "$INSTALL_DIR"
	printf '    3. Schedule backups:  echo "30 3 * * * root %s/scripts/backup.sh --kind scheduled --quiet" > /etc/cron.d/helium-backup\n' "$INSTALL_DIR"
	printf '    4. Update later with: sudo %s/scripts/update.sh\n\n' "$INSTALL_DIR"
	if is_local_domain "$domain"; then
		printf '  %sThis installation uses a self-signed certificate: your browser will show a warning.%s\n\n' "$C_YELLOW" "$C_RESET"
	fi
}

main() {
	parse_args "$@"
	[[ "${EUID}" -eq 0 ]] || die "Please run the installer as root (sudo bash install.sh)."
	printf '%s%sHelium installer%s\n\n' "$C_BLUE" "$C_BOLD" "$C_RESET" >&2

	detect_os
	install_base_packages
	ensure_docker
	prepare_source
	configure_env
	collect_admin
	check_dns
	check_ports
	configure_firewall
	deploy
	create_admin
	print_summary
}

main "$@"
