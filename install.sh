#!/usr/bin/env bash
set -euo pipefail

REPO="Zenit-Hosting-de/zenit-ops"
INSTALL_DIR="${ZENIT_OPS_INSTALL_DIR:-$HOME/.local/bin}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$OS" in
  linux)  GOOS="linux" ;;
  darwin) GOOS="darwin" ;;
  *)
    echo "Nicht unterstütztes Betriebssystem: $OS" >&2
    exit 1
    ;;
esac

case "$ARCH" in
  x86_64|amd64)  GOARCH="amd64" ;;
  arm64|aarch64) GOARCH="arm64" ;;
  *)
    echo "Nicht unterstützte Architektur: $ARCH" >&2
    exit 1
    ;;
esac

ASSET="zenit-ops-${GOOS}-${GOARCH}"
BASE_URL="https://github.com/${REPO}/releases/latest/download"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Lade neuestes Zenit Ops Release (${ASSET}) herunter..."
curl -fLsS "${BASE_URL}/${ASSET}" -o "${TMP_DIR}/${ASSET}"
curl -fLsS "${BASE_URL}/checksums.txt" -o "${TMP_DIR}/checksums.txt"

echo "Prüfe SHA256-Prüfsumme..."
EXPECTED="$(awk -v f="$ASSET" '$2 == f || $2 == "*"f { print $1 }' "${TMP_DIR}/checksums.txt")"
if [ -z "$EXPECTED" ]; then
  echo "Kein SHA256-Eintrag für ${ASSET} gefunden." >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TMP_DIR}/${ASSET}" | awk '{print $1}')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ASSET}" | awk '{print $1}')"
else
  echo "Weder sha256sum noch shasum gefunden." >&2
  exit 1
fi

if [ "$EXPECTED" != "$ACTUAL" ]; then
  echo "SHA256-Prüfung fehlgeschlagen! Erwartet: ${EXPECTED}, Erhalten: ${ACTUAL}" >&2
  exit 1
fi

mkdir -p "$INSTALL_DIR"
chmod +x "${TMP_DIR}/${ASSET}"
mv "${TMP_DIR}/${ASSET}" "${INSTALL_DIR}/zenit-ops"

echo ""
echo "Zenit Ops erfolgreich installiert: ${INSTALL_DIR}/zenit-ops"
if [[ ":$PATH:" != *":${INSTALL_DIR}:"* ]]; then
  echo "Hinweis: Füge '${INSTALL_DIR}' zu deinem PATH hinzu:"
  echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
fi
echo ""
echo "Direkt starten:       zenit-ops"
echo "Im Hintergrund:       zenit-ops --daemon"
echo "Autostart aktivieren: zenit-ops --install-autostart"
echo "Updates:              zenit-ops --update  (oder 1-Klick in der WebUI)"
