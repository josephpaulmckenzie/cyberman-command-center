# Cyberman Command Center — Design

Joseph approved 2026-12-14: "everything I can do on my phone I'll be able
to do on Mac." Command Center is the Mac face of the Cyberman empire:
phone battery/bridge, lights, texts, photo, music, clipboard history,
talk to Spark — from the Mac menu bar / one window.

## Architecture decision: phone-side LAN HTTP API (recommended)

Two ways for the Mac to drive the phone:

| | A. Phone LAN HTTP API in CybermanWatch | B. Telegram bot commands from Mac |
|---|---|---|
| Latency | Direct LAN, <100 ms typical | Telegram round-trip, seconds |
| Rich data | JSON + photo bytes, structured errors | Text parsing, photo via bot chat |
| Confirmation flows | Real request/response | Async yes/no state, racy |
| Works if Telegram down | Yes (home LAN) | No |
| New attack surface | LAN port on phone, token-auth | Bot token on Mac (full bot control) |
| Reuses existing code | Mirrors CybermanMac agent patterns | Reuses bot, but Mac needs bot token — worse secret sprawl |

**Decision: A.** CybermanWatch gains a small token-authenticated HTTP
server (v1.9, after v1.8 clipboard history ships). Command Center (this
repo) is already built against the spec below and degrades gracefully
until the phone side exists. Telegram remains the watch path; the Mac
never holds the bot token.

```
┌─────────────┐   LAN HTTP + Bearer token   ┌──────────────────┐
│ Command     │ ───────────────────────────▶ │ CybermanWatch    │
│ Center (Mac)│                              │ phone API :8770  │
│ 127.0.0.1 UI│ ◀─────────────────────────── │ (v1.9)           │
└──────┬──────┘                              └────────┬─────────┘
       │ localhost, Bearer token                      │ existing paths
       ▼                                              ▼
┌─────────────┐                              lights / SMS / music /
│ CybermanMac │                              photo / Spark relay
│ agent :8765 │
└─────────────┘
```

## Phone API (CybermanWatch v1.9 — implemented 2026-12-14)

Base: `http://<phone-LAN-IP>:8770`, JSON, `Authorization: Bearer <token>`
on every request. Server binds LAN interface only while bridge running;
toggleable in app settings, default **off** until Joseph enables it.

### Pairing / auth
- App settings card "Command Center": Enable toggle, shows phone LAN IP,
  **Generate token** button (32-byte SecureRandom, shown once, stored
  encrypted like bot token; only SHA-256 hash kept for comparison —
  same pattern as CybermanMac agent `tokenHash`).
- Joseph pastes IP + token into Command Center Settings once.
- Constant-time token compare; 401 on mismatch; rate-limit failed auth
  (e.g. 10/min then 5-min lockout) and surface lockout in app status.
- Regenerate = revoke. No token in logs, URLs, or screenshots guidance.
- LAN only: never port-forward; README warning mirrors Mac agent's.
  Tailscale address works too if both devices run it (future option).

### Endpoints
| Method | Path | Body → Response |
|---|---|---|
| GET | `/api/status` | → `{ok, battery:{percent,charging}, bridgeRunning, notificationAccess, cameraGranted, smsGranted, version}` |
| GET | `/api/battery` | → `{ok, percent, charging, macBattery?}` |
| POST | `/api/ring` | `{}` → `{ok}` (ring phone, existing logic) |
| POST | `/api/photo` | `{front?:bool}` → JPEG bytes (`image/jpeg`); `{format:"json"}` → `{ok,photoBase64}` (what Command Center uses so its JSON client can display it) |
| GET | `/api/lights/status` | → `{ok, on, percent, kelvin, scene, timer}` |
| POST | `/api/lights` | `{action:"on\|off\|movie\|night\|focus\|sunrise\|party\|warm\|cool", percent?, kelvin?}` → `{ok, state}` |
| POST | `/api/music` | `{action:"playpause\|play\|pause\|next\|previous\|volumeUp\|volumeDown\|playSearch", query?}` → `{ok, nowPlaying?}` |
| GET | `/api/texts?limit=5` | → `{ok, messages:[{from, at, body}]}` |
| GET | `/api/texts/thread?name=` | → `{ok, messages:[…]}` |
| POST | `/api/texts/send` | `{to, message, confirmed:true}` → `{ok, sentTo}` — server **refuses** without `confirmed:true`; contact ambiguity returns `{ok:false, choices:[…]}` and nothing sends |
| POST | `/api/clipboard` | `{text}` → set phone clipboard, record in v1.8 history |
| GET | `/api/clips?q=` | → v1.8 history entries (sync to Mac) |
| POST | `/api/spark` | `{message}` → `{ok, id}`; reply polled via `GET|POST /api/spark/reply` (`?id=` or `{id}`) → `{ok,ready,text}`; also pushed to watch as today |

Read endpoints accept GET **and** POST (Command Center POSTs every
action through its allowlisted proxy, including battery/texts reads);
state-changing endpoints are POST-only. Unknown paths — `/api/shell`
included — 404. Auth failures: 401, lockout 429 after 10 failed
logins in a minute (5-minute lockout, surfaced in app/watch status).
Errors: `{ok:false, error:"plain language"}` with 400/401/404/413/429/500.
Every handler reuses existing CommandHandler logic — the API is a new
transport for proven commands, not new behavior. SMS send keeps the
confirmation rule: Command Center shows a confirm dialog, and the
server independently requires `confirmed:true`.

### Security notes
- Same trust model as CybermanMac agent: LAN + bearer token, no TLS
  (documented honestly; Tailscale gives encryption if wanted later).
- No shell/terminal endpoint, ever — same rule as watch Mac control.
- Photo/texts endpoints only act on authenticated requests; no
  background capture. History/clip contents never leave LAN.

## What works today (v1.9 phone side shipped)
- Dark Cyberman web UI on `127.0.0.1:8771` (localhost only), auto-opens.
- **Mac agent card + Mac clipboard fetch/set** via existing CybermanMac
  agent API (`/api/status`, `/api/clipboard`, Bearer token from Settings).
- **Local clipboard history** for clips passing through Command Center
  (fetch/set/send), capped 50, deduped, stored `0600`.
- Settings persisted `~/.cyberman-command-center/config.json` (`0600`),
  tokens never echoed back to UI.
- Phone/lights/texts/music/photo/clips/Spark cards drive the v1.9
  phone API through the allowlisted proxy (photo displayed inline via
  `format:"json"`, Spark replies polled by id, texts/clips rendered).
  Until Joseph enables the API + pastes IP/token, cards show honest
  not-connected states.

## Menu-bar shell
A true native menu-bar item needs cgo + Cocoa (e.g. getlantern/systray),
which cannot cross-compile from Linux without the macOS SDK — and Joseph
has no Xcode build step in his flow today. Options, in order:
1. **Now:** `.app` wrapper (install script) launching the Go binary +
   browser window; pin to Dock. Feels like an app, zero build deps.
2. **Later, on-Mac build:** add systray shell behind a build tag,
   compiled on Joseph's Mac with Go + Xcode Command Line Tools only.
   Core (clients/settings/UI) is already shell-agnostic.
3. SwiftUI rewrite — only if a Mac build machine enters the picture.

Mockup: `command-center-mockup.png` (menu-bar dropdown + card window).


## v1.3 security cameras (implemented)

- Phone: CybermanWatch v2.0.0 adds `/api/camera/arm|disarm|start|
  stop|frame|status` (token auth + lockout, same as the rest of the
  phone API) and `POST /api/notify {text, photoBase64?, caption?}`
  (rate-limited 6/min, ~5MB body cap for the snapshot; every other
  route stays 64KB). `/api/status` gains a `camera` object. Motion
  alerts go phone -> Telegram -> watch directly, snapshot saved to
  CybermanServer `/files/upload` best-effort. Armed state persists
  across bridge restarts by design; live view does not and
  auto-stops after ~60s unpolled. One Camera2 session/facing is
  shared by armed + live; one-shot `photo` snaps from it.
- Command Center: Phone Security Camera card (arm/live/status/
  save .jpg; `/api/camera` added to the proxy allowlist, `/api/
  notify` deliberately NOT proxyable from the UI) and Mac Camera
  card. Mac capture = external ffmpeg AVFoundation MJPEG stream
  (~2fps, stdlib-only Go, no cgo), detected in PATH +
  `/opt/local/bin` (MacPorts) + `/opt/homebrew/bin` +
  `/usr/local/bin`, with a looser-args retry and honest
  permission/missing-ffmpeg errors. Motion = same mean-normalized
  32x24 grid diff + 2-sample/60s gate as the phone. On motion:
  local snapshot (`~/.cyberman-command-center/snapshots`, 0600),
  CybermanServer upload, phone `/api/notify` watch alert.
  Settings gain `serverHost`/`serverPort`/`macCameraDevice`.

- Music player: phone `GET/POST /api/music/nowplaying` (MediaSession
  title/artist/album/app/playing/position/duration/volume; album
  art downscaled <=256px JPEG, omitted honestly when absent or
  >~160KB base64; `/api/status` carries nowPlaying without art).
  `replay` action/command = seekTo(0) when ACTION_SEEK_TO, else
  skipToPrevious. `setVolume {level}` / wrist `volume 50`.
  Lyrics: Command Center server-side LRCLIB client
  (`/api/ui/lyrics`), /api/get then /api/search best-duration
  match, per-track cache, LRC parse + current-line highlight;
  only title/artist/album/duration leave the Mac.
