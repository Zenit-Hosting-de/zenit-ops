#!/usr/bin/env bash
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

FAST_MODE=0
BROWSER_AUDIT=0
SKIP_TESTS=0
CSS_ONLY=0
TMP_BIN="${VERIFY_TMP_BIN:-/tmp/zenit-ops-self-verify}"
VERIFY_BROWSER_PORT="${VERIFY_BROWSER_PORT:-13339}"

SMOKE_HOME=""
BROWSER_HOME=""
BROWSER_SERVER_PID=""
BUILT_TMP_BIN=0

CSS_FORBIDDEN_REGEX='#[0-9a-fA-F]{3,8}|rgba?\(|hsla?\(|linear-gradient|radial-gradient|backdrop-filter|text-shadow|!important|@angular/material|::ng-deep'
UNDEFINED_TOKEN_REGEX='var\(--(border-subtle|surface-1|surface-2|font-sans|text-2xl|text-lg|text-xs)([,[:space:])]|$)'

usage() {
  cat <<'EOF'
Usage: ./scripts/self-verify.sh [options]

Full local compiler & CI verification gate matching .github/workflows/ci.yml 1:1.

Options:
  --fast        Run `go test ./...` without `-race` (default: `go test -count=1 -race ./...`)
  --browser     Start ephemeral binary and run live headless browser audits on /cockpit & /chats
  --skip-tests  Skip Go test suite (still runs CSS audit, Angular build, embed, go vet & smoke checks)
  --css-only    Run only Step 1 (strict CSS & zenit-ui token compliance audit) and exit
  -h, --help    Show this help message
EOF
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --fast)
      FAST_MODE=1
      ;;
    --browser)
      BROWSER_AUDIT=1
      ;;
    --skip-tests)
      SKIP_TESTS=1
      ;;
    --css-only)
      CSS_ONLY=1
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

stop_browser_server() {
  if [ -n "$BROWSER_SERVER_PID" ] && kill -0 "$BROWSER_SERVER_PID" 2>/dev/null; then
    kill -TERM "$BROWSER_SERVER_PID" 2>/dev/null || true
    for _ in 1 2 3 4 5 6; do
      if ! kill -0 "$BROWSER_SERVER_PID" 2>/dev/null; then
        break
      fi
      sleep 0.25
    done
    if kill -0 "$BROWSER_SERVER_PID" 2>/dev/null; then
      kill -KILL "$BROWSER_SERVER_PID" 2>/dev/null || true
    fi
    wait "$BROWSER_SERVER_PID" 2>/dev/null || true
  fi
  BROWSER_SERVER_PID=""
  if [ -n "$BROWSER_HOME" ] && [ -d "$BROWSER_HOME" ]; then
    rm -rf "$BROWSER_HOME"
  fi
  BROWSER_HOME=""
}

cleanup() {
  stop_browser_server
  if [ -n "$SMOKE_HOME" ] && [ -d "$SMOKE_HOME" ]; then
    rm -rf "$SMOKE_HOME"
  fi
  if [ "$BUILT_TMP_BIN" -eq 1 ] && [ -f "$TMP_BIN" ]; then
    rm -f "$TMP_BIN"
  fi
}

trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

run_css_audit() {
  echo "[1/7] Strict CSS & zenit-ui Token Audit..."
  local failed=0
  local rc=0

  if grep -rnE "$CSS_FORBIDDEN_REGEX" "$REPO_ROOT/frontend/src/styles.css" "$REPO_ROOT/frontend/src/app/"; then
    echo "ERROR: CSS & zenit-ui token compliance violation detected. Use zenit-ui semantic tokens only." >&2
    failed=1
  else
    rc=$?
    if [ "$rc" -ne 1 ]; then
      echo "ERROR: CSS compliance audit grep failed with exit code ${rc}." >&2
      exit "$rc"
    fi
  fi

  if grep -rnE "$UNDEFINED_TOKEN_REGEX" "$REPO_ROOT/frontend/src/styles.css" "$REPO_ROOT/frontend/src/app/"; then
    echo "ERROR: Undefined zenit-ui CSS token detected (border-subtle/surface-1/surface-2/font-sans/text-2xl/text-lg/text-xs)." >&2
    failed=1
  else
    rc=$?
    if [ "$rc" -ne 1 ]; then
      echo "ERROR: Undefined token audit grep failed with exit code ${rc}." >&2
      exit "$rc"
    fi
  fi

  if [ "$failed" -ne 0 ]; then
    exit 1
  fi
  echo "      CSS & zenit-ui token compliance audit passed."
}

find_browser_binary() {
  if [ -n "${ZENIT_BROWSER_BIN:-}" ]; then
    if [ -x "$ZENIT_BROWSER_BIN" ] && [ ! -d "$ZENIT_BROWSER_BIN" ]; then
      printf '%s\n' "$ZENIT_BROWSER_BIN"
      return 0
    fi
    if command -v "$ZENIT_BROWSER_BIN" >/dev/null 2>&1; then
      command -v "$ZENIT_BROWSER_BIN"
      return 0
    fi
  fi

  local name path
  for name in google-chrome google-chrome-stable chromium chromium-browser msedge brave-browser; do
    if command -v "$name" >/dev/null 2>&1; then
      command -v "$name"
      return 0
    fi
  done

  for path in \
    "/usr/bin/google-chrome" \
    "/usr/bin/google-chrome-stable" \
    "/usr/bin/chromium" \
    "/usr/bin/chromium-browser" \
    "/snap/bin/chromium" \
    "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
    "/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge" \
    "/Applications/Brave Browser.app/Contents/MacOS/Brave Browser" \
    "/Applications/Chromium.app/Contents/MacOS/Chromium"; do
    if [ -x "$path" ] && [ ! -d "$path" ]; then
      printf '%s\n' "$path"
      return 0
    fi
  done

  return 1
}

pick_free_port() {
  local base="$1"
  local port="$base"
  local max=$((base + 20))
  while [ "$port" -le "$max" ]; do
    if ! (exec 3<>"/dev/tcp/127.0.0.1/${port}") >/dev/null 2>&1; then
      printf '%s\n' "$port"
      return 0
    fi
    port=$((port + 1))
  done
  echo "ERROR: No free local port found in range ${base}-${max}." >&2
  return 1
}

run_browser_audit() {
  local browser_bin=""
  if ! browser_bin="$(find_browser_binary)"; then
    echo "      [SKIP] No Chrome/Chromium/Edge/Brave binary detected; skipping --browser audit (non-fatal)."
    return 0
  fi

  local port
  port="$(pick_free_port "$VERIFY_BROWSER_PORT")"
  BROWSER_HOME="$(mktemp -d)"

  echo "      Browser detected (${browser_bin}). Starting ephemeral server on http://127.0.0.1:${port}..."
  ZENIT_OPS_HOME="$BROWSER_HOME" "$TMP_BIN" --headless --host 127.0.0.1 --port "$port" >"$BROWSER_HOME/server.log" 2>&1 &
  BROWSER_SERVER_PID=$!

  local ready=0
  local attempt=0
  while [ "$attempt" -lt 30 ]; do
    if ! kill -0 "$BROWSER_SERVER_PID" 2>/dev/null; then
      echo "ERROR: Ephemeral Zenit Ops server exited prematurely during --browser audit." >&2
      tail -n 40 "$BROWSER_HOME/server.log" >&2 || true
      exit 1
    fi
    if curl -fsS --max-time 2 "http://127.0.0.1:${port}/api/health" >/dev/null 2>&1; then
      ready=1
      break
    fi
    sleep 0.5
    attempt=$((attempt + 1))
  done

  if [ "$ready" -ne 1 ]; then
    echo "ERROR: Ephemeral Zenit Ops server did not become healthy on port ${port} within 15s." >&2
    tail -n 40 "$BROWSER_HOME/server.log" >&2 || true
    exit 1
  fi

  echo "      Auditing http://127.0.0.1:${port}/cockpit (--min-score 75)..."
  ZENIT_OPS_HOME="$BROWSER_HOME" "$TMP_BIN" audit "http://127.0.0.1:${port}/cockpit" --min-score 75

  echo "      Auditing http://127.0.0.1:${port}/chats (--min-score 75)..."
  ZENIT_OPS_HOME="$BROWSER_HOME" "$TMP_BIN" audit "http://127.0.0.1:${port}/chats" --min-score 75

  echo "      Auditing http://127.0.0.1:${port}/self-dev (--min-score 75)..."
  ZENIT_OPS_HOME="$BROWSER_HOME" "$TMP_BIN" audit "http://127.0.0.1:${port}/self-dev" --min-score 75

  stop_browser_server
  echo "      Live browser audit passed."
}

# Step 1: Strict CSS & zenit-ui Token Audit
run_css_audit
if [ "$CSS_ONLY" -eq 1 ]; then
  exit 0
fi

# Step 2: Auto-install frontend/node_modules if missing
echo "[2/7] Checking frontend dependencies..."
if [ ! -d "$REPO_ROOT/frontend/node_modules" ]; then
  echo "      frontend/node_modules missing; running npm ci..."
  (
    cd "$REPO_ROOT/frontend"
    npm ci
  )
else
  echo "      frontend/node_modules present."
fi

# Step 3: Angular compiler typecheck + production build
echo "[3/7] Running Angular typecheck (ngc) & production build..."
(
  cd "$REPO_ROOT/frontend"
  npx ngc -p tsconfig.app.json --noEmit
  npm run build
)

# Step 4: Copy built frontend into internal/webui/dist
echo "[4/7] Embedding built frontend into internal/webui/dist..."
if [ -d "$REPO_ROOT/frontend/dist/zenit-ops/browser" ]; then
  DIST_SRC="$REPO_ROOT/frontend/dist/zenit-ops/browser"
elif [ -d "$REPO_ROOT/frontend/dist/zenit-ops" ]; then
  DIST_SRC="$REPO_ROOT/frontend/dist/zenit-ops"
else
  echo "ERROR: Frontend build output not found under frontend/dist/zenit-ops." >&2
  exit 1
fi

rm -rf "$REPO_ROOT/internal/webui/dist"
mkdir -p "$REPO_ROOT/internal/webui/dist"
cp -R "$DIST_SRC/." "$REPO_ROOT/internal/webui/dist/"
touch "$REPO_ROOT/internal/webui/dist/.gitkeep"

if [ ! -f "$REPO_ROOT/internal/webui/dist/index.html" ]; then
  echo "ERROR: Embedded frontend is missing internal/webui/dist/index.html." >&2
  exit 1
fi

# Step 5: go vet
echo "[5/7] Running go vet ./..."
go vet ./...

# Step 6: Go tests
if [ "$SKIP_TESTS" -eq 1 ]; then
  echo "[6/7] Skipping Go test suite (--skip-tests)."
elif [ "$FAST_MODE" -eq 1 ]; then
  echo "[6/7] Running Go test suite (fast mode, without -race)..."
  go test ./...
else
  echo "[6/7] Running full Go test suite with race detector (go test -count=1 -race ./...)..."
  go test -count=1 -race ./...
fi

# Step 7: Single-binary compile + smoke checks + optional --browser audit
echo "[7/7] Compiling single binary & running smoke checks..."
go build -trimpath -ldflags="-s -w" -o "$TMP_BIN" ./cmd/zenit-ops
BUILT_TMP_BIN=1

SMOKE_HOME="$(mktemp -d)"

VER_OUT="$("$TMP_BIN" version)"
if [ -z "$VER_OUT" ]; then
  echo "ERROR: 'zenit-ops version' returned empty output." >&2
  exit 1
fi
echo "      version: ${VER_OUT}"

DOCTOR_OUT="$(ZENIT_OPS_HOME="$SMOKE_HOME" "$TMP_BIN" doctor --json)"
if [ -z "$DOCTOR_OUT" ]; then
  echo "ERROR: 'zenit-ops doctor --json' returned empty output." >&2
  exit 1
fi
if command -v jq >/dev/null 2>&1; then
  printf '%s\n' "$DOCTOR_OUT" | jq -e 'type == "object"' >/dev/null
else
  printf '%s\n' "$DOCTOR_OUT" | grep -q '{'
fi
echo "      doctor --json: OK"

COMP_OUT="$("$TMP_BIN" completion bash)"
if [ -z "$COMP_OUT" ]; then
  echo "ERROR: 'zenit-ops completion bash' returned empty output." >&2
  exit 1
fi
echo "      completion bash: OK"

if [ "$BROWSER_AUDIT" -eq 1 ]; then
  run_browser_audit
fi

echo ""
echo "Self-verification passed cleanly."
