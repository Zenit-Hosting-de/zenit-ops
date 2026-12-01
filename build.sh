#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
FRONTEND_DIR="$ROOT_DIR/frontend"
EMBED_DIST="$ROOT_DIR/internal/webui/dist"
OUT_BIN="$ROOT_DIR/zenit-ops"

echo "[1/4] Building Angular frontend (zenit-ui)..."
(
  cd "$FRONTEND_DIR"
  npm ci
  npm run build
)

echo "[2/4] Copying frontend build artifacts into Go embed directory..."
rm -rf "$EMBED_DIST"
mkdir -p "$EMBED_DIST"
cp -R "$FRONTEND_DIR/dist/zenit-ops/." "$EMBED_DIST/"
touch "$EMBED_DIST/.gitkeep"

echo "[3/4] Running Go test suite..."
(
  cd "$ROOT_DIR"
  go test -race ./...
)

echo "[4/4] Compiling single-binary zenit-ops..."
(
  cd "$ROOT_DIR"
  go build -trimpath -ldflags="-s -w" -o "$OUT_BIN" ./cmd/zenit-ops
)

echo ""
echo "Build complete: $OUT_BIN"
echo "Start with: ./zenit-ops --port 3333"
