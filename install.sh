#!/bin/sh
set -eu

REPO="ezjones/GOlaga"
BIN_NAME="golaga"
VERSION="${VERSION:-}"
INSTALL_DIR="${INSTALL_DIR:-}"

need_cmd() {
	if ! command -v "$1" >/dev/null 2>&1; then
		printf 'error: required command not found: %s\n' "$1" >&2
		exit 1
	fi
}

need_cmd curl
need_cmd tar
need_cmd uname

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
	linux|darwin) ;;
	*)
		printf 'error: unsupported OS: %s (download binaries from https://github.com/%s/releases)\n' "$OS" "$REPO" >&2
		exit 1
		;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
	x86_64|amd64) ARCH="amd64" ;;
	aarch64|arm64) ARCH="arm64" ;;
	*)
		printf 'error: unsupported architecture: %s\n' "$ARCH" >&2
		exit 1
		;;
esac

if [ -z "$VERSION" ]; then
	LATEST_URL="$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest")"
	VERSION="${LATEST_URL##*/}"
	if [ -z "$VERSION" ] || [ "$VERSION" = "releases" ] || [ "$VERSION" = "latest" ]; then
		printf 'error: could not determine latest release version for %s\n' "$REPO" >&2
		exit 1
	fi
fi

ARCHIVE="${BIN_NAME}_${VERSION}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT INT TERM

printf 'Downloading %s (%s %s/%s)...\n' "$BIN_NAME" "$VERSION" "$OS" "$ARCH"
curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TMP_DIR}/${ARCHIVE}"

if curl -fsSL "${BASE_URL}/checksums.txt" -o "${TMP_DIR}/checksums.txt" 2>/dev/null; then
	EXPECTED="$(grep "  ${ARCHIVE}\$" "${TMP_DIR}/checksums.txt" | awk '{print $1}')"
	if [ -n "$EXPECTED" ]; then
		if command -v sha256sum >/dev/null 2>&1; then
			ACTUAL="$(sha256sum "${TMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
		elif command -v shasum >/dev/null 2>&1; then
			ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ARCHIVE}" | awk '{print $1}')"
		else
			ACTUAL=""
		fi
		if [ -n "$ACTUAL" ] && [ "$ACTUAL" != "$EXPECTED" ]; then
			printf 'error: checksum mismatch for %s\n' "$ARCHIVE" >&2
			exit 1
		fi
	fi
fi

tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "$TMP_DIR"

if [ -z "$INSTALL_DIR" ]; then
	if [ -d "/usr/local/bin" ] && [ -w "/usr/local/bin" ]; then
		INSTALL_DIR="/usr/local/bin"
	else
		INSTALL_DIR="${HOME}/.local/bin"
	fi
fi

mkdir -p "$INSTALL_DIR"
install -m 0755 "${TMP_DIR}/${BIN_NAME}" "${INSTALL_DIR}/${BIN_NAME}"

printf 'Installed %s %s to %s/%s\n' "$BIN_NAME" "$VERSION" "$INSTALL_DIR" "$BIN_NAME"

case ":${PATH}:" in
	*":${INSTALL_DIR}:"*) ;;
	*)
		printf '\nAdd %s to your PATH to run "%s" from anywhere:\n' "$INSTALL_DIR" "$BIN_NAME"
		printf '  export PATH="%s:$PATH"\n' "$INSTALL_DIR"
		;;
esac
