#!/usr/bin/env bash
# vnc-login.sh — on-demand browser-in-a-URL for signing into Google.
#
#   ./scripts/vnc-login.sh start     # boot the desktop + public URL, print link
#   ./scripts/vnc-login.sh url       # print the current link
#   ./scripts/vnc-login.sh stop      # tear it down (frees all RAM)
#   ./scripts/vnc-login.sh status    # is it up?
#
# Design notes:
#  * ON DEMAND ONLY — nothing is enabled at boot; RAM is only used while you
#    are signing in. Stop it when done.
#  * Memory-capped via systemd (MemoryMax) so Chrome can never eat the box.
#  * vm.swappiness=10 is set in /etc/sysctl.d/95-tsuki-memory.conf so the
#    kernel prefers RAM over swap.
#  * The Google session lives in the Chrome profile; cookies are exported to
#    cookies.txt afterwards (see README). No password ever touches this script.
set -euo pipefail

DISPLAY_NUM=:99
GEOM=1280x800x24          # smaller than 1440x900 -> less RAM for Xvfb
NOVNC=/usr/share/novnc
VNC_PORT=5900
WEB_PORT=6080
PROFILE="${VNC_PROFILE:-$HOME/.config/google-chrome}"
MEM_MAX="${VNC_MEM_MAX:-650M}"   # cap for the whole desktop (Xvfb+WM+VNC+Chrome)
UNIT=tsuki-webtop
URL_UNIT=tsuki-webtop-url

need() { command -v "$1" >/dev/null || { echo "missing $1 — install it first"; exit 1; }; }

write_units() {
  cat > /etc/systemd/system/$UNIT.service <<EOF
[Unit]
Description=On-demand browser desktop (Google sign-in via noVNC)
After=network-online.target

[Service]
Type=simple
Environment=DISPLAY=$DISPLAY_NUM
Environment=HOME=$HOME
# Chrome must go DIRECT: the shell proxy routes through Tor and Google
# blocks Tor exits. Clear every proxy var for this unit.
Environment=http_proxy= Environment=https_proxy= Environment=all_proxy=
Environment=HTTP_PROXY= Environment=HTTPS_PROXY= Environment=ALL_PROXY=
ExecStart=/usr/local/bin/$UNIT-start.sh
Restart=no
KillMode=control-group
TimeoutStopSec=10
# --- RAM balance ---
MemoryMax=$MEM_MAX
MemoryHigh=$(( ${MEM_MAX%M} * 85 / 100 ))M
OOMScoreAdjust=-200
EOF
  cat > /etc/systemd/system/$URL_UNIT.service <<EOF
[Unit]
Description=Public URL (cloudflared quick tunnel -> noVNC $WEB_PORT)
After=network-online.target $UNIT.service
Requires=$UNIT.service

[Service]
Type=simple
ExecStart=/usr/local/bin/cloudflared tunnel --no-autoupdate --url http://127.0.0.1:$WEB_PORT
Restart=always
RestartSec=5
StandardOutput=journal
StandardError=journal
MemoryMax=150M

[Install]
WantedBy=multi-user.target
EOF

  cat > /usr/local/bin/$UNIT-start.sh <<EOF
#!/usr/bin/env bash
set -u
export DISPLAY=$DISPLAY_NUM HOME=$HOME
unset http_proxy https_proxy all_proxy HTTP_PROXY HTTPS_PROXY ALL_PROXY
mkdir -p "$PROFILE"
rm -f /tmp/.X99-lock /tmp/.X11-unix/X99 2>/dev/null || true
Xvfb \$DISPLAY -screen 0 $GEOM -ac +extension RANDR &
for _ in \$(seq 1 50); do [ -S /tmp/.X11-unix/X99 ] && break; sleep 0.2; done
[ -S /tmp/.X11-unix/X99 ] || { echo "Xvfb failed"; exit 1; }
fluxbox >/tmp/fluxbox.log 2>&1 &
x11vnc -display \$DISPLAY -nopw -listen 127.0.0.1 -rfbport $VNC_PORT \\
       -shared -forever -quiet -noclipboard >/tmp/x11vnc.log 2>&1 &
for _ in \$(seq 1 50); do ss -ltn 2>/dev/null | grep -q ":$VNC_PORT " && break; sleep 0.2; done
( sleep 2
  google-chrome --no-sandbox --no-first-run --no-default-browser-check \\
    --disable-session-crashed-bubble --disable-infobars --disable-dev-shm-usage \\
    --disable-gpu --disable-background-networking --disk-cache-size=1 \\
    --renderer-process-limit=2 --user-data-dir="$PROFILE" \\
    --new-window "https://accounts.google.com/ServiceLogin?service=youtube" \\
    >/tmp/chrome.log 2>&1 ) &
exec websockify --web $NOVNC 0.0.0.0:$WEB_PORT 127.0.0.1:$VNC_PORT
EOF
  chmod +x /usr/local/bin/$UNIT-start.sh
  systemctl daemon-reload
}

case "${1:-help}" in
  start)
    need Xvfb; need x11vnc; need websockify; need fluxbox; need google-chrome
    need cloudflared
    [ -d "$NOVNC" ] || { echo "novnc missing"; exit 1; }
    write_units
    systemctl start $UNIT
    systemctl start $URL_UNIT
    echo "desktop starting (memory cap $MEM_MAX)…"
    for i in $(seq 1 25); do
      sleep 2
      U=$(journalctl -u $URL_UNIT --no-pager -o cat 2>/dev/null | grep -oE 'https://[a-z0-9-]+\.trycloudflare\.com' | tail -1)
      [ -n "$U" ] && { echo "URL: $U/vnc.html?autoconnect=true&resize=scale"; exit 0; }
    done
    echo "URL not ready yet — run: $0 url"
    ;;
  url)
    U=$(journalctl -u $URL_UNIT --no-pager -o cat 2>/dev/null | grep -oE 'https://[a-z0-9-]+\.trycloudflare\.com' | tail -1)
    if [ -n "$U" ]; then echo "$U/vnc.html?autoconnect=true&resize=scale"; else echo "not running — start it first"; fi
    ;;
  stop)
    systemctl stop $URL_UNIT 2>/dev/null || true
    systemctl stop $UNIT 2>/dev/null || true
    # Units stay installed but are NOT enabled -> never auto-start on boot.
    systemctl disable $UNIT $URL_UNIT 2>/dev/null || true
    echo "stopped. All desktop RAM freed."
    ;;
  status)
    echo "desktop: $(systemctl is-active $UNIT 2>/dev/null || echo inactive)"
    echo "tunnel:  $(systemctl is-active $URL_UNIT 2>/dev/null || echo inactive)"
    free -h | sed -n 2,3p
    ;;
  *)
    grep '^#' "$0" | head -14 | sed 's/^# \{0,1\}//'
    ;;
esac
