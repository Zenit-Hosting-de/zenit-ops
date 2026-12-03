#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

TARGET=""
SKIP_TESTS=0
FAST_MODE=0
PORT="3333"
NO_RESTART=0
NEW_BIN=""

usage() {
  cat <<'EOF'
Usage: ./scripts/self-promote.sh [options]

Safely verifies, builds, atomically installs, restarts, and health-checks a new
local zenit-ops binary, with automatic rollback to <target>.prev on failure.

Options:
  --target <path>  Destination binary path (default: `command -v zenit-ops` or ~/.local/bin/zenit-ops)
  --port <port>    Daemon HTTP port for restart & health check (default: 3333)
  --skip-tests     Skip `go test` (still runs CSS audit, Angular build, embed, go vet & smoke checks)
  --fast           Pass `--fast` to self-verify.sh (runs `go test ./...` without `-race`)
  --no-restart     Install binary without restarting a running daemon
  -h, --help       Show this help message
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --target)
      if [ "$#" -lt 2 ]; then
        echo "ERROR: --target requires a file path." >&2
        exit 2
      fi
      TARGET="$2"
      shift
      ;;
    --target=*)
      TARGET="${1#--target=}"
      ;;
    --port)
      if [ "$#" -lt 2 ]; then
        echo "ERROR: --port requires a port number." >&2
        exit 2
      fi
      PORT="$2"
      shift
      ;;
    --port=*)
      PORT="${1#--port=}"
      ;;
    --skip-tests)
      SKIP_TESTS=1
      ;;
    --fast)
      FAST_MODE=1
      ;;
    --no-restart)
      NO_RESTART=1
      ;;
    -h|--help)
      usage
      exit 0
      ;;
    *)
      echo "ERROR: Unknown option: $1" >&2
      usage >&2
      exit 2
      ;;
  esac
  shift
done

if ! printf '%s' "$PORT" | grep -Eq '^[0-9]+$' || [ "$PORT" -lt 1 ] || [ "$PORT" -gt 65535 ]; then
  echo "ERROR: Invalid port: ${PORT} (expected 1-65535)." >&2
  exit 2
fi

if [ -z "$TARGET" ]; then
  if EXISTING_BIN="$(command -v zenit-ops 2>/dev/null)"; then
    TARGET="$EXISTING_BIN"
  else
    TARGET="${HOME}/.local/bin/zenit-ops"
  fi
fi

TARGET_DIR="$(dirname "$TARGET")"
mkdir -p "$TARGET_DIR"
if [ ! -w "$TARGET_DIR" ]; then
  echo "ERROR: Target directory '${TARGET_DIR}' is not writable. Pass --target \"\$HOME/.local/bin/zenit-ops\" or check permissions." >&2
  exit 1
fi

DATA_DIR="${ZENIT_OPS_HOME:-${HOME}/.zenit-ops}"
BACKUP="${TARGET}.prev"
NEW_BIN="${TARGET}.new"

cleanup() {
  if [ -n "$NEW_BIN" ] && [ -f "$NEW_BIN" ]; then
    rm -f "$NEW_BIN"
  fi
}
trap cleanup EXIT

wait_for_health() {
  local port="$1"
  local attempts=24
  local i=0
  while [ "$i" -lt "$attempts" ]; do
    if curl -fsS --max-time 2 "http://127.0.0.1:${port}/api/health" >/dev/null 2>&1; then
      return 0
    fi
    sleep 0.5
    i=$((i + 1))
  done
  return 1
}

is_daemon_running() {
  local probe_bin="$1"
  local status_json=""
  if status_json="$("$probe_bin" daemon status --port "$PORT" --json 2>/dev/null)"; then
    if printf '%s\n' "$status_json" | grep -Eq '"backgroundRunning"[[:space:]]*:[[:space:]]*true'; then
      return 0
    fi
    if printf '%s\n' "$status_json" | grep -Eq '"running"[[:space:]]*:[[:space:]]*true' && \
       printf '%s\n' "$status_json" | grep -Eq '"reachable"[[:space:]]*:[[:space:]]*true'; then
      return 0
    fi
    return 1
  fi

  if [ -f "${DATA_DIR}/zenit-ops.pid" ]; then
    local pid
    pid="$(tr -d '[:space:]' < "${DATA_DIR}/zenit-ops.pid" 2>/dev/null || true)"
    if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
      return 0
    fi
  fi
  return 1
}

echo "================================================================"
echo "  Zenit Ops Safe Self-Promote"
echo "================================================================"
echo "  Target binary: ${TARGET}"
echo "  Backup path:   ${BACKUP}"
echo "  Daemon port:   ${PORT}"
echo "================================================================"

# Step 1: Verify codebase (CSS audit, Angular build, embed, go vet, tests)
echo "[1/5] Running verification gate..."
if [ "$SKIP_TESTS" -eq 1 ]; then
  "$REPO_ROOT/scripts/self-verify.sh" --skip-tests
elif [ "$FAST_MODE" -eq 1 ]; then
  "$REPO_ROOT/scripts/self-verify.sh" --fast
else
  "$REPO_ROOT/scripts/self-verify.sh"
fi

# Step 2: Build final production binary
VERSION="$(git -C "$REPO_ROOT" describe --tags --always --dirty 2>/dev/null || echo dev)"
echo "[2/5] Building final production binary (version=${VERSION}) -> ${NEW_BIN}..."
go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o "$NEW_BIN" ./cmd/zenit-ops
chmod +x "$NEW_BIN"
NEW_VER="$("$NEW_BIN" version)"
if [ -z "$NEW_VER" ]; then
  echo "ERROR: Newly built binary '${NEW_BIN}' failed version check; aborting before swap." >&2
  exit 1
fi

WAS_RUNNING=0
if [ "$NO_RESTART" -eq 0 ] && is_daemon_running "$NEW_BIN"; then
  WAS_RUNNING=1
fi

# Step 3: Backup existing binary and atomically swap into place
echo "[3/5] Installing binary atomically -> ${TARGET}..."
HAS_BACKUP=0
if [ -f "$TARGET" ]; then
  cp -p "$TARGET" "$BACKUP"
  HAS_BACKUP=1
  echo "      Backed up previous binary to ${BACKUP}"
fi
mv -f "$NEW_BIN" "$TARGET"
chmod +x "$TARGET"
echo "      Installed: ${NEW_VER}"

# Step 4: Restart daemon (if previously running and --no-restart not set) & health check
if [ "$NO_RESTART" -eq 1 ]; then
  echo "[4/5] Skipping daemon restart (--no-restart)."
  echo "[5/5] Self-promote complete: ${TARGET}"
  exit 0
fi

if [ "$WAS_RUNNING" -ne 1 ]; then
  echo "[4/5] No running daemon detected on port ${PORT}; skipping restart."
  echo "[5/5] Self-promote complete: ${TARGET}"
  echo "      Start daemon with: ${TARGET} daemon start --port ${PORT}"
  exit 0
fi

echo "[4/5] Restarting daemon on port ${PORT} and verifying /api/health (timeout 12s)..."
RESTART_OK=1
if ! "$TARGET" daemon restart --port "$PORT"; then
  RESTART_OK=0
fi

HEALTH_OK=0
if [ "$RESTART_OK" -eq 1 ] && wait_for_health "$PORT"; then
  HEALTH_OK=1
fi

if [ "$HEALTH_OK" -eq 1 ]; then
  echo "[5/5] Health check passed at http://127.0.0.1:${PORT}/api/health!"
  echo "      Self-promote succeeded: ${TARGET} (backup preserved at ${BACKUP})"
  exit 0
fi

# Step 5: Automatic rollback on failure
echo "" >&2
echo "ERROR: Promoted binary failed daemon restart or /api/health check on port ${PORT}!" >&2
if [ -f "${DATA_DIR}/daemon.log" ]; then
  echo "--- Recent daemon.log ---" >&2
  tail -n 25 "${DATA_DIR}/daemon.log" >&2 || true
  echo "-------------------------" >&2
fi

"$TARGET" daemon stop >/dev/null 2>&1 || true

if [ "$HAS_BACKUP" -eq 1 ] && [ -f "$BACKUP" ]; then
  echo "[5/5] ROLLBACK: Restoring ${BACKUP} -> ${TARGET} and restarting previous healthy binary..." >&2
  mv -f "$BACKUP" "$TARGET"
  chmod +x "$TARGET"
  if "$TARGET" daemon restart --port "$PORT" && wait_for_health "$PORT"; then
    echo "ROLLBACK SUCCEEDED: Previous healthy binary restored and verified on http://127.0.0.1:${PORT}/api/health." >&2
  else
    echo "ROLLBACK WARNING: Previous binary restored to ${TARGET}, but daemon did not respond healthy on port ${PORT}." >&2
  fi
  exit 1
fi

echo "ERROR: Promotion failed and no previous backup (${BACKUP}) existed for rollback." >&2
exit 1
