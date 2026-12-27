#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

DEV_HOST="${DEV_HOST:-127.0.0.1}"
DEV_PORT="${DEV_PORT:-3334}"
UI_PORT="${UI_PORT:-4200}"
ZENIT_OPS_HOME="${ZENIT_OPS_HOME:-${REPO_ROOT}/.zenit-dev-home}"

BACKEND_PID=""
UI_PID=""
SLEEP_PID=""
CLEANED_UP=0

usage() {
  cat <<'EOF'
Usage: ./scripts/self-dev.sh

Starts an isolated local Zenit Ops self-development environment (Go backend + Angular live-reload)
without touching your production ~/.zenit-ops state or default daemon port 3333.

Environment variables:
  DEV_PORT        Isolated Go backend HTTP port (default: 3334)
  DEV_HOST        Isolated Go backend bind address (default: 127.0.0.1)
  UI_PORT         Angular live-reload dev server port (default: 4200)
  ZENIT_OPS_HOME  Isolated data directory (default: <repo>/.zenit-dev-home)
EOF
}

if [ "${1:-}" = "-h" ] || [ "${1:-}" = "--help" ]; then
  usage
  exit 0
fi

terminate_tree() {
  local pid="$1"
  if [ -z "$pid" ]; then
    return 0
  fi
  if command -v pkill >/dev/null 2>&1; then
    pkill -TERM -P "$pid" 2>/dev/null || true
  fi
  if kill -0 "$pid" 2>/dev/null; then
    kill -TERM "$pid" 2>/dev/null || true
  fi
}

force_kill_tree() {
  local pid="$1"
  if [ -z "$pid" ]; then
    return 0
  fi
  if command -v pkill >/dev/null 2>&1; then
    pkill -KILL -P "$pid" 2>/dev/null || true
  fi
  if kill -0 "$pid" 2>/dev/null; then
    kill -KILL "$pid" 2>/dev/null || true
  fi
}

cleanup() {
  if [ "$CLEANED_UP" -eq 1 ]; then
    return 0
  fi
  CLEANED_UP=1

  echo ""
  echo "[self-dev] Stopping isolated backend and Angular dev server..."

  if [ -n "$SLEEP_PID" ] && kill -0 "$SLEEP_PID" 2>/dev/null; then
    kill -TERM "$SLEEP_PID" 2>/dev/null || true
  fi

  local server_pid=""
  if [ -f "$ZENIT_OPS_HOME/zenit-ops.pid" ]; then
    server_pid="$(tr -d '[:space:]' < "$ZENIT_OPS_HOME/zenit-ops.pid" 2>/dev/null || true)"
  fi

  terminate_tree "$UI_PID"
  if [ -n "$server_pid" ] && kill -0 "$server_pid" 2>/dev/null; then
    kill -TERM "$server_pid" 2>/dev/null || true
  fi
  terminate_tree "$BACKEND_PID"

  local i=0
  while [ "$i" -lt 12 ]; do
    local alive=0
    if [ -n "$UI_PID" ] && kill -0 "$UI_PID" 2>/dev/null; then alive=1; fi
    if [ -n "$BACKEND_PID" ] && kill -0 "$BACKEND_PID" 2>/dev/null; then alive=1; fi
    if [ -n "$server_pid" ] && kill -0 "$server_pid" 2>/dev/null; then alive=1; fi
    if [ "$alive" -eq 0 ]; then
      break
    fi
    sleep 0.25
    i=$((i + 1))
  done

  force_kill_tree "$UI_PID"
  if [ -n "$server_pid" ] && kill -0 "$server_pid" 2>/dev/null; then
    kill -KILL "$server_pid" 2>/dev/null || true
  fi
  force_kill_tree "$BACKEND_PID"

  if [ -n "$UI_PID" ]; then wait "$UI_PID" 2>/dev/null || true; fi
  if [ -n "$BACKEND_PID" ]; then wait "$BACKEND_PID" 2>/dev/null || true; fi
}

trap cleanup EXIT
trap 'cleanup; exit 130' INT
trap 'cleanup; exit 143' TERM

# 1. Ensure frontend dependencies exist
if [ ! -d "$REPO_ROOT/frontend/node_modules" ]; then
  echo "[self-dev] frontend/node_modules missing; running npm ci..."
  (
    cd "$REPO_ROOT/frontend"
    npm ci
  )
fi

# 2. Ensure internal/webui/dist contains index.html so //go:embed always succeeds
if [ ! -f "$REPO_ROOT/internal/webui/dist/index.html" ]; then
  echo "[self-dev] internal/webui/dist/index.html missing; running initial frontend embed build..."
  (
    cd "$REPO_ROOT/frontend"
    npm run build
  )
  DIST_SRC="$REPO_ROOT/frontend/dist/zenit-ops"
  if [ ! -d "$DIST_SRC" ]; then
    echo "ERROR: Frontend build output not found under frontend/dist/zenit-ops." >&2
    exit 1
  fi
  rm -rf "$REPO_ROOT/internal/webui/dist"
  mkdir -p "$REPO_ROOT/internal/webui/dist"
  cp -R "$DIST_SRC/." "$REPO_ROOT/internal/webui/dist/"
  touch "$REPO_ROOT/internal/webui/dist/.gitkeep"
fi

mkdir -p "$ZENIT_OPS_HOME"
ABS_ZENIT_OPS_HOME="$(cd "$ZENIT_OPS_HOME" && pwd)"
HEALTH_HOST="$DEV_HOST"
if [ "$HEALTH_HOST" = "0.0.0.0" ] || [ "$HEALTH_HOST" = "::" ] || [ -z "$HEALTH_HOST" ]; then
  HEALTH_HOST="127.0.0.1"
elif echo "$HEALTH_HOST" | grep -q ':'; then
  HEALTH_HOST="[${HEALTH_HOST}]"
fi

# 3. Start isolated Go Dev-Backend
echo "[self-dev] Starting Go dev backend on http://${HEALTH_HOST}:${DEV_PORT} (ZENIT_OPS_HOME=${ABS_ZENIT_OPS_HOME})..."
(
  cd "$REPO_ROOT"
  ZENIT_OPS_HOME="$ABS_ZENIT_OPS_HOME" go run ./cmd/zenit-ops --headless --host "$DEV_HOST" --port "$DEV_PORT"
) &
BACKEND_PID=$!

# 4. Wait for /api/health
echo "[self-dev] Waiting for http://${HEALTH_HOST}:${DEV_PORT}/api/health ..."
READY=0
ATTEMPT=0
while [ "$ATTEMPT" -lt 120 ]; do
  if ! kill -0 "$BACKEND_PID" 2>/dev/null; then
    echo "ERROR: Go dev backend exited before becoming healthy." >&2
    exit 1
  fi
  if curl -fsS --max-time 2 "http://${HEALTH_HOST}:${DEV_PORT}/api/health" >/dev/null 2>&1; then
    READY=1
    break
  fi
  sleep 0.5
  ATTEMPT=$((ATTEMPT + 1))
done

if [ "$READY" -ne 1 ]; then
  echo "ERROR: Timed out waiting for Go dev backend at http://${HEALTH_HOST}:${DEV_PORT}/api/health." >&2
  exit 1
fi

echo ""
echo "================================================================"
echo "  Zenit Ops Isolated Self-Dev Environment Ready"
echo "================================================================"
echo "  Angular Live-Reload UI:  http://127.0.0.1:${UI_PORT}"
echo "  Go Dev Backend API:      http://${HEALTH_HOST}:${DEV_PORT}"
echo "  Isolated Data Home:      ${ABS_ZENIT_OPS_HOME}"
echo "  Press Ctrl+C to stop both processes cleanly."
echo "================================================================"
echo ""

# 5. Start Angular Live-Reload dev server
if [ "$DEV_PORT" = "3334" ] && [ "$UI_PORT" = "4200" ] && [ "$HEALTH_HOST" = "127.0.0.1" ]; then
  (
    cd "$REPO_ROOT/frontend"
    npm run start:dev
  ) &
  UI_PID=$!
else
  CUSTOM_PROXY="$ABS_ZENIT_OPS_HOME/proxy.dev.json"
  cat >"$CUSTOM_PROXY" <<EOF
{
  "/api": {
    "target": "http://${HEALTH_HOST}:${DEV_PORT}",
    "secure": false,
    "ws": true
  }
}
EOF
  (
    cd "$REPO_ROOT/frontend"
    npx ng serve --port "$UI_PORT" --proxy-config "$CUSTOM_PROXY"
  ) &
  UI_PID=$!
fi

# 6. Monitor both child processes until either exits or signal is received
while kill -0 "$BACKEND_PID" 2>/dev/null && kill -0 "$UI_PID" 2>/dev/null; do
  sleep 1 &
  SLEEP_PID=$!
  wait "$SLEEP_PID" 2>/dev/null || true
  SLEEP_PID=""
done

if ! kill -0 "$BACKEND_PID" 2>/dev/null; then
  echo "[self-dev] Go dev backend exited." >&2
  exit 1
fi

echo "[self-dev] Angular live-reload server exited." >&2
exit 1
