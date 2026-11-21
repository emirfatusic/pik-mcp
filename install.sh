#!/bin/sh
set -eu

REPO="mustafaGlobal/pik-mcp"
BIN="pik"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"

need_cmd() {
	if ! command -v "$1" >/dev/null 2>&1; then
		echo "error: required command '$1' not found" >&2
		exit 1
	fi
}

need_cmd curl
need_cmd tar

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$OS" in
	linux|darwin) ;;
	*)
		echo "error: unsupported OS '$OS' (use 'go install' or download from GitHub Releases)" >&2
		exit 1
		;;
esac

ARCH="$(uname -m)"
case "$ARCH" in
	x86_64|amd64) ARCH="amd64" ;;
	aarch64|arm64) ARCH="arm64" ;;
	*)
		echo "error: unsupported architecture '$ARCH'" >&2
		exit 1
		;;
esac

if [ -z "${VERSION:-}" ]; then
	VERSION="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" \
		| sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' \
		| head -n 1)"
	if [ -z "$VERSION" ]; then
		echo "error: failed to resolve latest release tag from GitHub" >&2
		exit 1
	fi
fi

ARCHIVE="${BIN}_${VERSION}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Downloading ${ARCHIVE}..."
curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TMP_DIR}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/checksums.txt" -o "${TMP_DIR}/checksums.txt"

EXPECTED="$(awk -v f="$ARCHIVE" '$2 == f || $2 == "*"f { print $1; exit }' "${TMP_DIR}/checksums.txt")"
if [ -z "$EXPECTED" ]; then
	echo "error: checksum for ${ARCHIVE} not found in checksums.txt" >&2
	exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
	ACTUAL="$(sha256sum "${TMP_DIR}/${ARCHIVE}" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
	ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ARCHIVE}" | awk '{ print $1 }')"
else
	echo "error: neither sha256sum nor shasum found for SHA-256 verification" >&2
	exit 1
fi

if [ "$ACTUAL" != "$EXPECTED" ]; then
	echo "error: SHA-256 checksum mismatch for ${ARCHIVE}" >&2
	echo "  expected: ${EXPECTED}" >&2
	echo "  actual:   ${ACTUAL}" >&2
	exit 1
fi

tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "${TMP_DIR}" "${BIN}"
mkdir -p "$INSTALL_DIR"
install -m 0755 "${TMP_DIR}/${BIN}" "${INSTALL_DIR}/${BIN}"

echo "Installed ${BIN} ${VERSION} to ${INSTALL_DIR}/${BIN}"
case ":${PATH}:" in
	*":${INSTALL_DIR}:"*) ;;
	*)
		echo "Note: add ${INSTALL_DIR} to your PATH, e.g.:"
		echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
		;;
esac
