#!/usr/bin/env bash
# warm-cookies.sh — keep the Google session alive WITHOUT logging in again.
#
# The Chrome profile (~/.config/google-chrome) holds the signed-in session.
# This script:
#   1. Runs Chrome HEADLESS (no VNC/Xvfb, no GUI, just a few seconds of RAM)
#      against that same profile -> loads YouTube -> Google refreshes the
#      session cookies inside Chrome's own cookie database.
#   2. Re-exports cookies.txt from the profile with yt-dlp.
#   3. Verifies the exported session really works (fetches a known video).
#
# Scheduled by tsuki-cookie-warm.timer (every 12h). Safe to run manually.
# If verification fails, the session is truly dead -> run scripts/vnc-login.sh
# and sign in once; the timer keeps it alive from then on.
set -uo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_DIR="$(dirname "$SCRIPT_DIR")"
PROFILE="${WARM_PROFILE:-${HOME:-/root}/.config/google-chrome}"
OUT="${COOKIES_OUT:-$REPO_DIR/cookies.txt}"
PROBE="https://www.youtube.com/watch?v=jNQXAC9IVRw"
PLAYER_ARGS="youtube:player_client=default,-tv_downgraded,web_embedded"

log() { echo "[$(date '+%F %T')] $*"; }

# Never go through Tor/Privoxy — Google blocks it.
unset http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY

[ -d "$PROFILE/Default" ] || { log "no Chrome profile at $PROFILE — sign in once via vnc-login.sh"; exit 1; }

# If Chrome is already running (user has VNC open for login), skip this round.
# Their live session is refreshing the profile anyway.
if pgrep -f 'google-chrome|chrome --' >/dev/null 2>&1; then
  log "Chrome already running (VNC in use?) — skipping this warm, nothing to do."
  exit 0
fi

# Clear stale singletons so headless can open the profile.
rm -f "$PROFILE/SingletonLock" "$PROFILE/SingletonSocket" "$PROFILE/SingletonPipe" 2>/dev/null || true

# 1. Warm: load YouTube signed-in. Google responds with refreshed session
#    cookies, which Chrome writes back into its own DB on exit.
log "warming session in headless Chrome (no GUI)..."
timeout 60 google-chrome --headless=new --no-sandbox --disable-gpu \
  --disable-dev-shm-usage --no-first-run --no-default-browser-check \
  --disable-background-networking --user-data-dir="$PROFILE" \
  --virtual-time-budget=15000 "https://www.youtube.com/" >/dev/null 2>&1
case $? in
  0)   log "headless warm ok" ;;
  124) log "headless warm timed out (continuing to export)" ;;
  *)   log "headless warm exited non-zero (continuing to export)" ;;
esac
sleep 1

# 2. Export fresh cookies.txt from the (now-refreshed) profile.
before=$(grep -c google "$OUT" 2>/dev/null || echo 0)
log "exporting cookies.txt ..."
if ! yt-dlp --cookies-from-browser chrome --cookies "$OUT" --skip-download \
      --extractor-args "$PLAYER_ARGS" --js-runtimes node "$PROBE" >/dev/null 2>&1; then
  log "EXPORT FAILED — session may be dead. Run scripts/vnc-login.sh and sign in once."
  exit 1
fi
after=$(grep -c google "$OUT" 2>/dev/null || echo 0)

# Mirror to the sibling repo if it exists on this machine.
for sib in tsuki-wabot socialdl-api; do
  p="$(dirname "$REPO_DIR")/$sib/cookies.txt"
  if [ "$sib" != "$(basename "$REPO_DIR")" ] && [ -d "$(dirname "$p")" ]; then
    cp "$OUT" "$p" && log "mirrored -> $p"
  fi
done
log "cookies refreshed ($before -> $after google lines)"

# 3. Verify the exported session actually works.
if yt-dlp --cookies "$OUT" --skip-download --print '%(title)s' \
      --extractor-args "$PLAYER_ARGS" --js-runtimes node "$PROBE" >/dev/null 2>&1; then
  log "OK — session verified working. No login needed."
else
  log "WARN — cookies exported but verify failed; sign in via vnc-login.sh"
  exit 1
fi
