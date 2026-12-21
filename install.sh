#!/usr/bin/env sh
set -eu

REPO="wildandhya/devrun"
BINARY="devrun"
INSTALL_DIR="${DEVRUN_INSTALL_DIR:-$HOME/.local/bin}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$OS" in
  darwin|linux) ;;
  *)
    echo "Unsupported OS: $OS" >&2
    exit 1
    ;;
esac

case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *)
    echo "Unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

mkdir -p "$INSTALL_DIR"

VERSION="${DEVRUN_VERSION:-}"
if [ -z "$VERSION" ]; then
  VERSION="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null \
    | grep '"tag_name":' | head -n 1 | sed -E 's/.*"([^"]+)".*/\1/' || true)"
fi

if [ -n "$VERSION" ]; then
  ARCHIVE="${BINARY}_${OS}_${ARCH}.tar.gz"
  URL="https://github.com/${REPO}/releases/download/${VERSION}/${ARCHIVE}"
  TMP_DIR="$(mktemp -d)"
  trap 'rm -rf "$TMP_DIR"' EXIT

  echo "Downloading ${BINARY} ${VERSION} (${OS}/${ARCH})..."
  if curl -fsSL "$URL" -o "${TMP_DIR}/${ARCHIVE}"; then
    tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "$TMP_DIR"
    install -m 755 "${TMP_DIR}/${BINARY}" "${INSTALL_DIR}/${BINARY}"
    echo "✓ Installed ${BINARY} ${VERSION} to ${INSTALL_DIR}/${BINARY}"
    case ":$PATH:" in
      *":${INSTALL_DIR}:"*) ;;
      *) echo "Add to PATH: export PATH=\"${INSTALL_DIR}:\$PATH\"" ;;
    esac
    exit 0
  fi
fi

# Fallback to `go install` if no prebuilt GitHub Release is published yet.
if command -v go >/dev/null 2>&1; then
  echo "No prebuilt release found; building from source via 'go install'..."
  GOBIN="$INSTALL_DIR" go install "github.com/${REPO}/cmd/${BINARY}@latest"
  echo "✓ Installed ${BINARY} to ${INSTALL_DIR}/${BINARY}"
  case ":$PATH:" in
    *":${INSTALL_DIR}:"*) ;;
    *) echo "Add to PATH: export PATH=\"${INSTALL_DIR}:\$PATH\"" ;;
  esac
  exit 0
fi

echo "Error: no prebuilt release found for ${OS}/${ARCH} and Go is not installed." >&2
exit 1
