#!/usr/bin/env sh
set -e

REPO="knnedy/procstream"
BIN_NAME="procstream"
INSTALL_DIR="/usr/local/bin"

# colors
RED='\033[0;31m'
GREEN='\033[0;32m'
CYAN='\033[0;36m'
DIM='\033[2m'
RESET='\033[0m'

info()    { printf "${CYAN}  ➜${RESET}  %s\n" "$1"; }
success() { printf "${GREEN}  ✓${RESET}  %s\n" "$1"; }
error()   { printf "${RED}  ✗${RESET}  %s\n" "$1"; exit 1; }

printf "\n  ${CYAN}ProcStream${RESET} installer\n\n"

# Verify required tools exist
for cmd in curl tar; do
  if ! command -v "$cmd" >/dev/null 2>&1; then
    error "Missing required dependency: $cmd"
  fi
done

# detect OS
OS="$(uname -s)"
case "$OS" in
  Linux)  OS="linux" ;;
  Darwin) OS="darwin" ;;  # curl downloads carry no quarantine flag, so the unsigned binary runs
  *)      error "unsupported OS: $OS. On Windows, download the zip from the releases page." ;;
esac

# detect architecture
ARCH="$(uname -m)"
case "$ARCH" in
  x86_64)  ARCH="amd64" ;;
  aarch64) ARCH="arm64" ;;
  arm64)   ARCH="arm64" ;;
  *)       error "unsupported architecture: $ARCH" ;;
esac

info "detected platform: ${OS}/${ARCH}"

# Robust Version Fetching (Handles GitHub API response safer)
info "fetching latest release..."
VERSION=$(curl -sI "https://github.com/${REPO}/releases/latest" | grep -Fi 'location:' | tr -d '\r' | awk -F/ '{print $NF}')

# Fallback to API if location redirect parsing fails
if [ -z "$VERSION" ]; then
  VERSION="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" | grep '"tag_name":' | sed -E 's/.*"tag_name":[[:space:]]*"([^"]+)".*/\1/')"
fi

if [ -z "$VERSION" ]; then
  error "could not determine latest version. check your internet connection."
fi

info "latest version: ${VERSION}"

# build download URL
VERSION_NUM="${VERSION#v}"
FILENAME="${BIN_NAME}_${VERSION_NUM}_${OS}_${ARCH}.tar.gz"
URL="https://github.com/${REPO}/releases/download/${VERSION}/${FILENAME}"

info "downloading ${FILENAME}..."

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

curl -fsSL "$URL" -o "${TMP_DIR}/${FILENAME}" || error "download failed: $URL"

info "extracting..."
tar -xzf "${TMP_DIR}/${FILENAME}" -C "$TMP_DIR"

# Ensure target directory exists before testing write permissions
if [ ! -d "$INSTALL_DIR" ]; then
  info "Creating installation directory ${INSTALL_DIR}..."
  sudo mkdir -p "$INSTALL_DIR"
fi

# check if we need sudo to write to install dir
if [ -w "$INSTALL_DIR" ]; then
  mv "${TMP_DIR}/${BIN_NAME}" "${INSTALL_DIR}/${BIN_NAME}"
  chmod +x "${INSTALL_DIR}/${BIN_NAME}"
else
  info "requesting sudo to install to ${INSTALL_DIR}..."
  sudo mv "${TMP_DIR}/${BIN_NAME}" "${INSTALL_DIR}/${BIN_NAME}"
  sudo chmod +x "${INSTALL_DIR}/${BIN_NAME}"
fi

# Clear shell path hash and verify installation using absolute path
if [ -x "${INSTALL_DIR}/${BIN_NAME}" ]; then
  # Try to run version check from absolute path
  INSTALLED_VERSION=$("${INSTALL_DIR}/${BIN_NAME}" -version 2>/dev/null || echo "$VERSION")
  
  success "installed: ${INSTALLED_VERSION}"
  success "run ${CYAN}procstream${RESET} to start"
  printf "\n  ${DIM}to uninstall: sudo rm ${INSTALL_DIR}/${BIN_NAME}${RESET}\n\n"
  
  # Friendly warning if directory isn't in user's PATH
  case ":$PATH:" in
    *:"$INSTALL_DIR":*) ;;
    *) printf "\n  ${RED}  ⚠  ${RESET}${INSTALL_DIR} is not in your PATH. Add it to your shell profile.\n\n" ;;
  esac
else
  error "installation failed — could not execute binary."
fi