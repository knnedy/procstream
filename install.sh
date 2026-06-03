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

# detect OS
OS="$(uname -s)"
case "$OS" in
  Linux) OS="linux" ;;
  *)     error "unsupported OS: $OS. ProcStream only supports Linux." ;;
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

# fetch latest release version from github api
info "fetching latest release..."
VERSION="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" \
  | grep '"tag_name"' \
  | sed 's/.*"tag_name": *"\(.*\)".*/\1/')"

if [ -z "$VERSION" ]; then
  error "could not determine latest version. check your internet connection."
fi

info "latest version: ${VERSION}"

# build download URL
# strip leading 'v' for the filename e.g. v0.1.0 → 0.1.0
VERSION_NUM="${VERSION#v}"
FILENAME="${BIN_NAME}_${VERSION_NUM}_${OS}_${ARCH}.tar.gz"
URL="https://github.com/${REPO}/releases/download/${VERSION}/${FILENAME}"

info "downloading ${FILENAME}..."

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

curl -fsSL "$URL" -o "${TMP_DIR}/${FILENAME}" || error "download failed: $URL"

info "extracting..."
tar -xzf "${TMP_DIR}/${FILENAME}" -C "$TMP_DIR"

# check if we need sudo to write to install dir
if [ -w "$INSTALL_DIR" ]; then
  mv "${TMP_DIR}/${BIN_NAME}" "${INSTALL_DIR}/${BIN_NAME}"
else
  info "requesting sudo to install to ${INSTALL_DIR}..."
  sudo mv "${TMP_DIR}/${BIN_NAME}" "${INSTALL_DIR}/${BIN_NAME}"
fi

chmod +x "${INSTALL_DIR}/${BIN_NAME}"

# verify installation
if command -v "$BIN_NAME" > /dev/null 2>&1; then
  INSTALLED_VERSION="$("$BIN_NAME" -version)"
  success "installed: ${INSTALLED_VERSION}"
  success "run ${CYAN}procstream${RESET} to start"
  printf "\n  ${DIM}to uninstall: sudo rm ${INSTALL_DIR}/${BIN_NAME}${RESET}\n\n"
else
  error "installation failed — ${INSTALL_DIR} may not be in your PATH"
fi