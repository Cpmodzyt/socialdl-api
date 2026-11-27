# socialdl-api

A tiny, self-hosted HTTP API in front of `yt-dlp` for downloading media from
**YouTube, TikTok, Facebook, Instagram, Twitter/X, Reddit, Twitch, Snapchat,
Pinterest, Vimeo, SoundCloud** and ~1000 more sites. Built to back a Telegram
bot (or anything else that needs a download URL).

- **Bring your own session** — no cookies or `.env` files are committed.
  Point `YTDLP_COOKIES` at your own Netscape-format cookies file.
- **PO token provider** support (`bgutil-ytdlp-pot-provider`) so YouTube's
  "confirm you're not a bot" check passes on datacenter IPs.
- The `player_client` workaround for the current yt-dlp YouTube bug
  ([yt-dlp#17389](https://github.com/yt-dlp/yt-dlp/issues/17389)) is on by
  default.
- **No media is ever kept** — each download lands in a per-request temp dir
  that is deleted the moment the response is written.
- Single static Go binary, no CGO, no database.

---

## Endpoints

| Method | Path | Auth | Purpose |
|--------|------|------|---------|
| GET | `/health` | no | liveness + yt-dlp availability |
| GET | `/info?url=…` | yes | metadata JSON (title, author, duration, thumbnail, available heights) |
| GET | `/download?url=…&height=720` | yes | streams the media file (mp4 when ffmpeg is present) |
| `/audio?url=…` | yes | streams audio only (mp3 when ffmpeg is present) |

### Auth

Every endpoint except `/health` requires the key, sent either way:

```bash
curl -H "X-API-Key: $API_KEY"            "http://HOST/info?url=…"
curl -H "Authorization: Bearer $API_KEY" "http://HOST/info?url=…"
```

If `API_KEY` is empty the API is **open** — never do that on a public host.

### Examples

```bash
# metadata
curl -s -H "X-API-Key: $API_KEY" \
  "http://HOST/info?url=https://www.youtube.com/watch?v=jNQXAC9IVRw"

# 720p video, saved as title.mp4
curl -L -H "X-API-Key: $API_KEY" \
  "http://HOST/download?url=https://www.youtube.com/watch?v=jNQXAC9IVRw&height=720" \
  -o video.mp4

# audio only
curl -L -H "X-API-Key: $API_KEY" \
  "http://HOST/audio?url=https://www.tiktok.com/@user/video/1234" -o song.mp3
```

`/info` response:

```json
{
  "title": "Me at the zoo",
  "author": "jawed",
  "uploader": "jawed",
  "views": 444362478,
  "duration_seconds": 19,
  "upload_date": "20050424",
  "thumbnail": "https://i.ytimg.com/vi/jNQXAC9IVRw/hqdefault.jpg…",
  "url": "https://www.youtube.com/watch?v=jNQXAC9IVRw",
  "extractor": "youtube",
  "is_short": false,
  "heights": [240, 144]
}
```

Errors are JSON with an appropriate status: `400` bad URL, `401` bad key,
`413` too large/long, `422` unsupported link, `424` the site is blocking this
IP, `429` server busy.

---

## Quick start

```bash
# 1. requirements: yt-dlp + ffmpeg (and node if you want PO tokens)
yt-dlp --version && ffmpeg -version

# 2. configure
cp .env.example .env        # edit API_KEY!

# 3. run
make run                    # or: go run .
```

`cookies.txt` (your signed-in Google session) ships with this repo. Point
`YTDLP_COOKIES` at it — it is loaded automatically when present.

### Using it from a Telegram bot

```python
# python pseudo-code
r = requests.get(f"{API}/info", params={"url": msg.text},
                 headers={"X-API-Key": KEY}, timeout=60)
info = r.json()
if r.ok:
    bot.reply(f"🎬 {info['title']} ({info['duration_seconds']}s)")
    with requests.get(f"{API}/download",
                      params={"url": msg.text, "height": 720},
                      headers={"X-API-Key": KEY}, stream=True, timeout=600) as d:
        bot.send_video(d.content)
```

---

## YouTube on a datacenter IP

YouTube bot-checks datacenter IPs. This repo is pre-tuned:

1. **`cookies.txt`** — a signed-in (throwaway) Google account. Cookies are
   the single strongest signal; they override IP reputation.
2. **`YTDLP_PLAYER_CLIENT=default,-tv_downgraded,web_embedded`** — the current
   documented workaround for
   [yt-dlp#17389](https://github.com/yt-dlp/yt-dlp/issues/17389) ("The page
   needs to be reloaded"), which hits logged-in cookie sessions.
3. **PO token server (optional but recommended)** —
   `scripts/setup-pot.sh` clones + builds
   [bgutil-ytdlp-pot-provider](https://github.com/Brainicism/bgutil-ytdlp-pot-provider)
   into `third_party/`, then set `YTDLP_POT_URL=http://127.0.0.1:4416`.

Still blocked? Re-export fresh cookies (see below) or set `YTDLP_PROXY` to a
residential proxy.

### Refreshing the Google session (browser at a URL)

If Google flags the session ("unusual login") and you must sign in again,
use the bundled VNC helper — a browser served over HTTPS:

```bash
./scripts/vnc-login.sh start     # prints an https://…trycloudflare.com URL
# open it in YOUR browser, sign into Google inside the remote Chrome
./scripts/vnc-login.sh stop      # frees all RAM when you are done
```

It is **on demand only** (never auto-starts at boot) and **memory capped**
(`MemoryMax=650M`, tunable via `VNC_MEM_MAX`). Then re-export:

```bash
yt-dlp --cookies-from-browser chrome --cookies cookies.txt \
  --skip-download "https://www.youtube.com/watch?v=jNQXAC9IVRw"
```

### Why you should NOT have to re-login often

Google challenges a login from a new IP/device **once**. Keep three habits
and it stays quiet:

- **Do not sign in repeatedly.** Every fresh login from a datacenter IP is a
  fresh risk signal. The session in `cookies.txt` lasts months if untouched.
- **Tick "Don't ask again on this computer"** when Google offers it during
  the VNC sign-in.
- **Export, don't re-login.** Refreshing `cookies.txt` from the existing
  Chrome profile is free of risk signals; a new interactive login is not.

There is no way to make Google *never* challenge a datacenter IP — that is
their anti-abuse design, not a bug we can patch. Cookies + session reuse is
the correct answer.

---


### Auto-warm — no repeated logins (VPS only)

On **this VPS**, a systemd timer keeps the session fresh automatically so you
never re-login:

```bash
# every 12h: headless-Chrome touches the signed-in profile -> Google refreshes
# session cookies -> cookies.txt re-exported -> verified. No GUI, no VNC.
systemctl enable --now tsuki-cookie-warm.timer
journalctl -u tsuki-cookie-warm.service -n 5 --no-pager   # "OK — session verified"
./scripts/warm-cookies.sh                                  # run manually anytime
```

This timer is **VPS-only** (it needs the local Chrome profile). On Koyeb/Render
on a hosted platform, mount your own cookies file as a secret/volume and point
`YTDLP_COOKIES` at it. No session is committed to this repository.

### Platform support (verified from a datacenter IP, Oct 2026)

| Platform | Metadata | Download | Notes |
|----------|:-------:|:--------:|-------|
| YouTube (watch + Shorts) | ✅ | ✅ MP4 | needs cookies + PO token (default) |
| TikTok | ✅ | ✅ MP4 | |
| X / Twitter | ✅ | ✅ MP4 | |
| SoundCloud | ✅ | ✅ audio | |
| Instagram | ⚠️ | ⚠️ | anonymous datacenter IP is rate-limited; supply IG cookies to enable |

## Configuration (`.env`)

| Var | Default | Meaning |
|-----|---------|---------|
| `PORT` | `:8080` | listen address |
| `API_KEY` | — | **required** on public hosts |
| `YTDLP_PATH` | `yt-dlp` | yt-dlp binary |
| `FFMPEG_PATH` | — | enables mp4 merge + mp3 export |
| `YTDLP_COOKIES` | — | your own Netscape cookies file (signed-in session) |
| `YTDLP_POT_URL` | — | bgutil PO token server URL |
| `YTDLP_PLUGIN_DIRS` | — | extra yt-dlp plugin roots |
| `YTDLP_JS_RUNTIMES` | `node` | JS runtime for player challenges |
| `YTDLP_PLAYER_CLIENT` | `default,-tv_downgraded,web_embedded` | YouTube client list |
| `YTDLP_PROXY` | — | e.g. `socks5://host:port` |
| `YTDLP_EXTRA_ARGS` | — | raw extra yt-dlp args |
| `MAX_MB` | `256` | max download size |
| `MAX_DURATION_SECONDS` | `900` | max duration |
| `TIMEOUT_SECONDS` | `600` | per-request timeout |
| `TEMP_DIR` | OS temp | where downloads land before streaming |

---

## Development

```bash
make test     # go test ./...
make build    # static binary -> bin/socialdl-api
make vet      # go vet
```

## ⚠️ Security notes

- This repository contains **no credentials**: no `.env`, no `cookies.txt`,
  no tokens. Keep it that way — store your own session and key outside git.
- If a session ever leaks, sign out all sessions at
  [myaccount.google.com/connections](https://myaccount.google.com/connections)
  and export fresh cookies.
- Never commit `.env` (it holds `API_KEY`). `.gitignore` covers it.
- Run behind a reverse proxy with TLS in production.

MIT.


## Quick start (local)

```bash
git clone https://github.com/Cpmodzyt/socialdl-api.git
cd socialdl-api

# 1. install yt-dlp + ffmpeg (see README above for platform notes)
# 2. copy the template and fill in your own values
cp .env.example .env
#    set API_KEY to a long random string
#    set YTDLP_COOKIES=/path/to/your/own/cookies.txt   (optional, outside this repo)

make build          # -> bin/socialdl-api
./bin/socialdl-api  # or: go run .
```

Try it:

```bash
curl 'http://127.0.0.1:8080/health'
curl -H "X-API-Key: $API_KEY" \
  'http://127.0.0.1:8080/info?url=https://www.youtube.com/watch?v=jNQXAC9IVRw'
curl -L -H "X-API-Key: $API_KEY" \
  'http://127.0.0.1:8080/download?url=https://www.youtube.com/watch?v=jNQXAC9IVRw&height=720' \
  -o video.mp4
```

Set `API_KEY` on any public deployment. Keep `.env` and every cookies file
outside the repository — this repo contains **no** credentials or sessions.
