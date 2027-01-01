#!/usr/bin/env bash
# codex-audio installer for macOS and Linux.
#
# Downloads the latest GitHub release archive for this machine, verifies its
# sha256 against the release checksums.txt and installs the `codex-audio` binary.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/Lucas-vdr-a11y/codex-audio-cli/main/scripts/install.sh | bash
#   ./scripts/install.sh [--version <tag>] [--dir <directory>] [--help]
#
# Environment:
#   CODEX_AUDIO_VERSION      release tag to install, e.g. v0.1.0 (default: latest release)
#   CODEX_AUDIO_INSTALL_DIR  where to put the binary (default: ~/.local/bin)
#   CODEX_AUDIO_REPO         owner/repo to download from (default: Lucas-vdr-a11y/codex-audio-cli)
#   GITHUB_TOKEN             optional token, only needed while the repository is private
#
# Windows: use scripts/install.ps1 instead.

set -euo pipefail

REPO="${CODEX_AUDIO_REPO:-Lucas-vdr-a11y/codex-audio-cli}"
BINARY="codex-audio"
VERSION="${CODEX_AUDIO_VERSION:-}"
INSTALL_DIR="${CODEX_AUDIO_INSTALL_DIR:-${HOME}/.local/bin}"

die() {
	printf 'codex-audio install: %s\n' "$*" >&2
	exit 1
}

info() {
	printf '%s\n' "$*"
}

usage() {
	cat <<'EOF'
codex-audio installer for macOS and Linux.

Usage:
  curl -fsSL https://raw.githubusercontent.com/Lucas-vdr-a11y/codex-audio-cli/main/scripts/install.sh | bash
  ./scripts/install.sh [--version <tag>] [--dir <directory>]

Options:
  -v, --version <tag>  install this release tag, e.g. v0.1.0 (default: latest release)
  -d, --dir <path>     install directory (default: ~/.local/bin)
  -h, --help           show this help

Environment:
  CODEX_AUDIO_VERSION      same as --version
  CODEX_AUDIO_INSTALL_DIR  same as --dir
  CODEX_AUDIO_REPO         owner/repo (default: Lucas-vdr-a11y/codex-audio-cli)
  GITHUB_TOKEN             optional token, only needed while the repository is private

Windows: use scripts/install.ps1 instead.
EOF
}

while [ "$#" -gt 0 ]; do
	case "$1" in
	-h | --help)
		usage
		exit 0
		;;
	-v | --version)
		[ "$#" -ge 2 ] || die "--version needs a value"
		VERSION="$2"
		shift 2
		;;
	-d | --dir)
		[ "$#" -ge 2 ] || die "--dir needs a value"
		INSTALL_DIR="$2"
		shift 2
		;;
	*)
		die "unknown argument: $1 (try --help)"
		;;
	esac
done

case "$(uname -s)" in
Darwin) os=darwin ;;
Linux) os=linux ;;
*) die "unsupported operating system '$(uname -s)'; on Windows run scripts/install.ps1, otherwise build from source with 'make dist'" ;;
esac

case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
arm64 | aarch64) arch=arm64 ;;
*) die "unsupported architecture '$(uname -m)'; supported: x86_64/amd64, arm64/aarch64" ;;
esac

if command -v curl >/dev/null 2>&1; then
	api_get() {
		if [ -n "${GITHUB_TOKEN:-}" ]; then
			curl -fsSL -H "Authorization: Bearer ${GITHUB_TOKEN}" -H "Accept: application/vnd.github+json" "$1"
		else
			curl -fsSL -H "Accept: application/vnd.github+json" "$1"
		fi
	}
	api_download() {
		if [ -n "${GITHUB_TOKEN:-}" ]; then
			curl -fsSL -H "Authorization: Bearer ${GITHUB_TOKEN}" -H "Accept: application/octet-stream" -o "$2" "$1"
		else
			curl -fsSL -H "Accept: application/octet-stream" -o "$2" "$1"
		fi
	}
elif command -v wget >/dev/null 2>&1; then
	api_get() {
		if [ -n "${GITHUB_TOKEN:-}" ]; then
			wget -qO- --header="Authorization: Bearer ${GITHUB_TOKEN}" --header="Accept: application/vnd.github+json" "$1"
		else
			wget -qO- --header="Accept: application/vnd.github+json" "$1"
		fi
	}
	api_download() {
		if [ -n "${GITHUB_TOKEN:-}" ]; then
			wget -qO "$2" --header="Authorization: Bearer ${GITHUB_TOKEN}" --header="Accept: application/octet-stream" "$1"
		else
			wget -qO "$2" --header="Accept: application/octet-stream" "$1"
		fi
	}
else
	die "neither curl nor wget is available"
fi

tmp="$(mktemp -d)"
cleanup() { rm -rf "${tmp}"; }
trap cleanup EXIT

if [ -z "${VERSION}" ]; then
	info "resolving the latest codex-audio release from ${REPO}"
	api_get "https://api.github.com/repos/${REPO}/releases/latest" >"${tmp}/release.json" ||
		die "no published release found for ${REPO}; while the repository is private set GITHUB_TOKEN, or pass --version <tag>"
else
	api_get "https://api.github.com/repos/${REPO}/releases/tags/${VERSION}" >"${tmp}/release.json" ||
		die "could not read release ${VERSION} of ${REPO}; check the tag name, or set GITHUB_TOKEN while the repository is private"
fi

VERSION="$(sed -n 's/^[[:space:]]*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' "${tmp}/release.json" | head -n 1)"
[ -n "${VERSION}" ] || die "no published release found for ${REPO}; releases are created from a v* tag"

# Asset download URLs point at the API asset endpoint, which works for both
# public and private repositories (the plain github.com download URL does not
# accept a bearer token for private repositories).
asset_url() {
	awk -v want="$2" '
		/"url":/ { line = $0; sub(/^.*"url": *"/, "", line); sub(/".*$/, "", line); last = line }
		/"name":/ { line = $0; sub(/^.*"name": *"/, "", line); sub(/".*$/, "", line); if (line == want) { print last; exit } }
	' "$1"
}

archive="${BINARY}_${os}_${arch}.tar.gz"
archive_url="$(asset_url "${tmp}/release.json" "${archive}")"
checksums_url="$(asset_url "${tmp}/release.json" "checksums.txt")"
[ -n "${archive_url}" ] || die "release ${VERSION} has no asset named ${archive} (assets: $(sed -n 's/^[[:space:]]*"name":[[:space:]]*"\([^"]*\)".*/\1/p' "${tmp}/release.json" | paste -sd' ' -))"
[ -n "${checksums_url}" ] || die "release ${VERSION} has no checksums.txt asset"

info "downloading ${BINARY} ${VERSION} (${os}/${arch})"
api_download "${archive_url}" "${tmp}/${archive}" ||
	die "could not download ${archive} from release ${VERSION}; while the repository is private set GITHUB_TOKEN"
api_download "${checksums_url}" "${tmp}/checksums.txt" ||
	die "could not download checksums.txt from release ${VERSION}"

expected="$(awk -v f="${archive}" '$2 == f { print tolower($1) }' "${tmp}/checksums.txt" | head -n 1)"
[ -n "${expected}" ] || die "checksums.txt for ${VERSION} has no entry for ${archive}"

if command -v sha256sum >/dev/null 2>&1; then
	actual="$(sha256sum "${tmp}/${archive}" | awk '{ print tolower($1) }')"
elif command -v shasum >/dev/null 2>&1; then
	actual="$(shasum -a 256 "${tmp}/${archive}" | awk '{ print tolower($1) }')"
elif command -v openssl >/dev/null 2>&1; then
	actual="$(openssl dgst -sha256 -r "${tmp}/${archive}" | awk '{ print tolower($1) }')"
else
	die "no sha256 tool available (need sha256sum, shasum or openssl)"
fi

[ "${actual}" = "${expected}" ] || die "checksum mismatch for ${archive}: expected ${expected}, got ${actual}"
info "sha256 ok (${actual})"

tar -xzf "${tmp}/${archive}" -C "${tmp}" || die "could not unpack ${archive}"
[ -f "${tmp}/${BINARY}" ] || die "${archive} does not contain a ${BINARY} binary"

mkdir -p "${INSTALL_DIR}"
install -m 0755 "${tmp}/${BINARY}" "${INSTALL_DIR}/${BINARY}" ||
	die "could not install into ${INSTALL_DIR}"

info "installed $("${INSTALL_DIR}/${BINARY}" --version) -> ${INSTALL_DIR}/${BINARY}"
case ":${PATH}:" in
*":${INSTALL_DIR}:"*) ;;
*) info "note: ${INSTALL_DIR} is not on your PATH; add: export PATH=\"${INSTALL_DIR}:\$PATH\"" ;;
esac
