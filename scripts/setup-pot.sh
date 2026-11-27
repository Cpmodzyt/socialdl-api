#!/usr/bin/env bash
# ============================================================
# setup-pot.sh — install & start the bgutil PO token server
#
# This is the community-standard GitHub fix for YouTube's
# "Sign in to confirm you're not a bot" error:
#   https://github.com/Brainicism/bgutil-ytdlp-pot-provider
#
# It runs a small local HTTP server that mints YouTube proof-of-origin
# tokens, and yt-dlp's plugin attaches them to each request.
#
# Usage:  bash scripts/setup-pot.sh [--stop]
# ============================================================
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_DIR="$(dirname "$SCRIPT_DIR")"

POT_VERSION="${POT_VERSION:-2.0.0}"
POT_PORT="${POT_PORT:-4416}"
# Default: install INSIDE the project, so the bot and its token provider ship
# and run as one unit (the bot auto-starts it — see POT_AUTO_START).
INSTALL_DIR="${POT_DIR:-$PROJECT_DIR/third_party/bgutil-ytdlp-pot-provider}"
LOG="$INSTALL_DIR/server.log"
PING="http://127.0.0.1:$POT_PORT/ping"

say() { printf '%s\n' "$*"; }

if [ "${1:-}" = "--stop" ]; then
  pkill -f "node build/main.js" 2>/dev/null && say "PO token server stopped." || say "Nothing to stop."
  exit 0
fi

for tool in git node npm; do
  command -v "$tool" >/dev/null || { say "ERROR: '$tool' is required."; exit 1; }
done

# 1. Source ---------------------------------------------------
if [ ! -d "$INSTALL_DIR/.git" ]; then
  say "Cloning bgutil-ytdlp-pot-provider (v$POT_VERSION) ..."
  git clone --depth 1 --branch "$POT_VERSION" \
    https://github.com/Brainicism/bgutil-ytdlp-pot-provider.git "$INSTALL_DIR"
else
  say "Already cloned at $INSTALL_DIR"
fi

# 2. Build ----------------------------------------------------
if [ ! -f "$INSTALL_DIR/server/build/main.js" ]; then
  say "Installing dependencies + compiling TypeScript ..."
  ( cd "$INSTALL_DIR/server" && npm ci --no-audit --no-fund && npx tsc )
else
  say "Already built."
fi

# 3. Keep Go tooling out of the clone (nested module boundary) ---------------
GUARD="$PROJECT_DIR/third_party/go.mod"
if [ ! -f "$GUARD" ]; then
  mkdir -p "$(dirname "$GUARD")"
  cat > "$GUARD" <<'GOMOD'
// Keeps `go build ./...` / `go test ./...` from walking the third-party clone.
module tsuki-wabot/third_party

go 1.24
GOMOD
  say "Added Go module guard: $GUARD"
fi

# 4. Start ----------------------------------------------------
if curl -sf --max-time 3 "$PING" >/dev/null 2>&1; then
  say "PO token server already running on port $POT_PORT."
else
  say "Starting PO token server on port $POT_PORT ..."
  ( cd "$INSTALL_DIR/server" && nohup node build/main.js --port "$POT_PORT" >"$LOG" 2>&1 & )
  sleep 5
fi

if curl -sf --max-time 3 "$PING" >/dev/null 2>&1; then
  say "OK: $(curl -s --max-time 3 "$PING")"
else
  say "ERROR: server did not start. See $LOG"
  exit 1
fi

cat <<EOF

============================================================
Done — the provider now lives INSIDE the project:

  $INSTALL_DIR

The bot auto-starts it on boot (POT_AUTO_START=true, the default), so
usually you need NO .env changes at all. Just run ./tsuki-wabot.

If you installed to a custom location or run the server yourself:

  POT_DIR=$INSTALL_DIR
  POT_PORT=$POT_PORT
  YTDLP_POT_URL=http://127.0.0.1:$POT_PORT

NOTE: yt-dlp's --plugin-dirs wants the repo ROOT (the bot passes
$INSTALL_DIR automatically) — never the plugin/ subfolder,
which silently loads nothing.

Verify with:
  yt-dlp -v --plugin-dirs $INSTALL_DIR --js-runtimes node \\
    --extractor-args youtubepot-bgutilhttp:base_url=http://127.0.0.1:$POT_PORT \\
    --skip-download "https://www.youtube.com/watch?v=jNQXAC9IVRw"

Look for:  [pot:bgutil:http] Generating a ... PO Token
Stop later with:  bash scripts/setup-pot.sh --stop
============================================================
EOF
