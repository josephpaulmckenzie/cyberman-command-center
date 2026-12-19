# Cyberman Command Center

Mac control panel for Joseph's Cyberman setup: phone, watch bridge,
lights, texts, music, clipboard history, Spark, and security
cameras (phone + Mac webcam). Dark navy/teal dashboard
(v1.6.0 layout: strict 3-column mockup grid, sidebar nav, status strip, live
activity log, real Mac CPU/RAM/disk gauges), matching
CybermanWatch v1.5+.

See `DESIGN.md` for architecture + the CybermanWatch phone-API spec
this app is built against.

## Run it (Intel Mac)

```bash
bash scripts/install-command-center.sh   # installs binary + .app wrapper, launches it
```

Or manually:

```bash
xattr -d com.apple.quarantine ./cyberman-command-center-mac-intel 2>/dev/null
./cyberman-command-center-mac-intel
```

It serves the UI at http://127.0.0.1:8771/ (localhost only) and opens
your browser. Settings live in `~/.cyberman-command-center/config.json`.

## Code layout

```
cmd/command-center/   entry point (main -> internal/app.Run)
internal/app/         server, routes, HTTP handlers, dashboard UI, LAN endpoint
internal/camera/      Mac webcam via ffmpeg: preview, motion, clips
internal/config/      settings (~/.cyberman-command-center/config.json)
internal/apiclient/   JSON client for phone API + CybermanMac agent
internal/music/       lyrics (LRCLIB) + album artwork lookup
internal/system/      Mac CPU/RAM/disk/uptime status
internal/security/    loopback Host/Origin guard + method allowlists
internal/clipboard/   local clipboard history store
internal/version/     the single version string (cc-update bumps it here)
assets/               embedded icon.jpg/favicon.png + AppIcon.icns
scripts/              build/install/fix scripts + mockup.py (design history)
```

Build from source:

```bash
go test ./...
go build -o cyberman-command-center-mac-intel ./cmd/command-center
```

On Joseph's Mac, `cc-update` (in `~/bin`) does pull + version bump +
test + build + install into the .app in one command; it reads/bumps
the version in `internal/version/version.go` and builds
`./cmd/command-center`.

## First setup
1. Open Command Center → **Settings** card.
2. Paste your **CybermanMac agent token** (same one in CybermanWatch's
   Mac card) → Save. Mac Agent card + Mac clipboard should go green —
   that part works today.
3. Phone cards need CybermanWatch **v1.9**: on the phone open the
   **Command Center** card, enable the phone API, tap **Generate
   token** (shown once), then paste the phone IP shown there + token
   into Settings here → Save. Phone/lights/texts/music/photo/clips/
   Spark cards light up. The API only runs while the bridge runs;
   regenerating the token revokes the old one.

## Security cameras (v1.3)

**Phone Security Camera card** (needs CybermanWatch v2.0.0): Arm
rear / Arm front / Disarm the phone's motion alerts, Live view
(~2-3 fps polling over home Wi-Fi), motion status + last alert,
Save snapshot (.jpg) of the live frame. Same wrist commands exist:
`camera arm`, `camera arm front`, `camera off`, `camera status`.

**Mac Camera card**: the MacBook webcam watches the room. Arm =
motion detection (max 1 alert/min); motion saves a snapshot in
`~/.cyberman-command-center/snapshots/`, uploads it to
CybermanServer `/files/` (Settings: CybermanServer IP, default
192.168.254.82:8000), and buzzes your watch with the photo through
the phone (`POST /api/notify` — phone IP/token must be set above).
Live view shows the live webcam; Save snapshot (.jpg) downloads the
current frame and saves it on the Mac.

**Motion sensitivity (v1.8.7):** both camera cards show
**Sensitivity: Low / Medium / High** buttons (current value
highlighted). Phone buttons set the phone camera via
`POST /api/camera/sensitivity` (needs CybermanWatch v2.1.7; applies
immediately, no re-arm). Mac buttons set the Mac camera
(low 40/0.06, medium 28/0.025 — the previous hardcoded behavior,
high 18/0.01, same thresholds as the phone), apply live, and
persist in `~/.cyberman-command-center/config.json`. The Android
dashboard Security Cameras card has the same controls for both
cameras (Mac via the LAN endpoint on :8772).

**Capture mode (v1.8.8):** both camera cards show **Capture:
Photo / Photo+Video / Video** buttons (current value highlighted;
default **Photo+Video**, remembered per camera — Mac in
`config.json`, phone on the phone). On motion the watch buzzes
immediately with a snapshot frame in every mode. Photo+Video
also records a ~12s clip; Video records the clip only (no photo
is saved — just a local thumbnail for the clip). Mac clips are
`mac-motion-….mp4` (H.264, no audio) in the snapshots folder,
encoded from the live frame stream (now 6 fps; motion sampling
unchanged), uploaded to CybermanServer best-effort after
encoding, and kept to the newest 50 clips (older clip +
thumbnail deleted; paired photos are never deleted). Disarming
mid-clip keeps the partial clip if at least ~2s was captured.
If ffmpeg lacks libx264 the clip fails honestly in the card's
Details (**Last video**) and the photo/watch alert still works.

**Website video (v1.8.9):** the Music card has a **WEBSITE VIDEO**
row: **Phone ▶/❚❚ Vol− Vol+** drives the phone's media session
(`POST /api/video`, needs the matching CybermanWatch build) and
**Mac ▶/❚❚ Vol− Vol+** controls a `<video>` in the Mac's frontmost
browser (Safari/Chrome/Brave/Edge/Arc/Opera/Firefox) locally via
osascript — the CybermanMac agent is not involved. Mac play/pause
first tries exact JavaScript in the front tab, which needs the
browser's **Allow JavaScript from Apple Events** setting on (Safari:
Develop menu; Chrome: View > Developer). Without it, it falls back
to sending the spacebar, which toggles most players but is not
exact play vs pause; that path needs **Accessibility** permission
for Command Center (System Settings > Privacy & Security >
Accessibility). Space is only ever sent when a known browser is
frontmost — if another app is in front you get told to bring
Safari/Chrome forward and nothing is sent. Mac Vol−/Vol+ step the
system output volume by 10. The Android dashboard reaches the same
Mac controls over the LAN endpoint (`/api/lan/video/mac`, Mac-token
auth).

Mac camera requirements, honestly:
- **ffmpeg** does the capturing (AVFoundation). Install with
  MacPorts: `sudo port install ffmpeg` (lands at
  `/opt/local/bin/ffmpeg`; Command Center checks PATH plus
  `/opt/local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`).
  Homebrew alternative: `brew install ffmpeg`.
- First arm/live view may prompt for **Camera permission** — allow
  it, or check System Settings → Privacy & Security → Camera.
- The **green camera light stays on** while armed or in live view.
- Device index 0 is usually the FaceTime camera; change it in
  Settings if another capture device is first (status shows the
  device name once running).
- No audio. Low light = weak detection. Pets/curtains/TV flicker
  can false-positive; the 60s cooldown caps alert spam.

## Music player + lyrics (v1.3)

The Music card is a real player: album art (when the playing app
provides it and it's small; otherwise a Cyberman placeholder),
track/artist/album, progress bar, round **Replay** (restarts the
song — seek-to-start, Pandora-friendly) / **Play-Pause** (icon
switches with state) / **Skip** buttons, volume slider, and
play-artist search. Now-playing comes from the phone's active
MediaSession (`/api/music/nowplaying`, CybermanWatch v2.0.0);
apps that don't publish metadata show honestly as unknown.
Wrist: `replay` restarts the song, `volume 50` sets level.

**Album art fallback chain:** when the playing app gives
title+artist but no art, Command Center tries, in order:
(1) Pandora/MediaSession art, (2) free iTunes Search API
(artwork upscaled to 600x600), (3) MusicBrainz recording search
+ Cover Art Archive front cover, (4) Deezer public search album
cover. Best artist/title/album/duration match wins at each step;
wrong artist/title never shows. Hits and misses are cached per
track (misses retry after 10 minutes), lookups are spaced out,
only title/artist/album leave the Mac, and if every source
misses the honest Cyberman placeholder stays.

**Lyrics** come from the free LRCLIB API (no key): synced lyrics
highlight the current line as the song plays, plain lyrics are the
fallback, and "no lyrics found" is stated honestly. Only
title/artist/album/duration leave the Mac, and results are cached
per track.

## Dashboard (v1.6.0)

Sidebar nav scrolls to each card; the top bar shows an aggregate
SYSTEM ONLINE / PARTIALLY ONLINE / OFFLINE pill and a live clock.
The status strip shows Phone (+battery), Watch (honest: bridge
running/stopped/unknown — the watch itself can't be polled),
Lights (+brightness), and Mac Agent. **Live Activity** logs real
events from this session only (actions + connection changes, with
times; nothing is invented). **System Status** gauges are real
Mac numbers (`top` CPU, `vm_stat` RAM, `df` disk, `kern.boottime`
uptime, LAN IP, Wi-Fi SSID) or "—" when unavailable. Shuffle /
repeat and Mac-agent **Start** are disabled with tooltips: no real
action backs them (Replay restarts the song; the agent runs as a
LaunchAgent Command Center can't launch).

## Camera alerts in the camera cards (v1.8.4)

There is no separate Camera Alerts card. Each camera card —
**Phone Security Camera** and **Mac Camera** — has a **Recent
alerts** thumbnail strip at its bottom (3 newest, with
Today/Yesterday times) and a **View all** button opening that
camera's full history (12 per page, newest 60, Newer/Older
paging). Video alerts show their thumbnail with a ▶ badge and
duration/size; tapping any thumbnail enlarges it in a lightbox
(video player for clips, image for photos, Previous/Next across
both) with a Download button. The Mac strip/history shows local
Mac snapshots/clips from `~/.cyberman-command-center/snapshots/`
and works on its own; the Phone strip/history shows the phone's
own alerts (merged from the phone API, plus any CybermanServer
copies) when reachable, and is silently empty when it is not —
no offline nag. The phone can list and fetch the Mac alerts
(including clips as base64 video) and set the Mac capture mode
over the LAN endpoint (`GET /api/lan/camera/alerts`,
`GET /api/lan/camera/alert`, `POST /api/lan/maccamera/capture-mode`
on :8772, Mac-token auth, never port-forward).

Each camera card's status is one short line (e.g. `Off • Alerts 2 •
Last motion 1:15 PM • Saved on Mac`); full snapshot paths,
CybermanServer/watch results, device and error detail sit behind
that card's **Details** button. **Recent alerts**, **View all**,
**Live view** (Mac) / **Live rear** / **Live front** (phone) and
**Details** are real buttons in the card flow, not labels overlaid
on the preview.

## Build from source
```bash
bash scripts/build.sh        # go vet + tests + cross-compile darwin/amd64 into dist/
```
Stdlib only — no dependencies to fetch.

## Security
- UI binds 127.0.0.1 only, with Host/Origin cross-site checks.
- Config, clip history, and LAN TLS key/cert are `0600` in a `0700`
  directory; existing files are tightened at startup, symlinks are
  refused, and writes are atomic. Settings/clipboard updates are
  transactional: memory changes only after the write succeeds.
- Tokens are never logged or sent back to the browser (masked
  set/unset only).
- LAN rate limiting is per client IP (10 failures/min locks that
  device out for 5 minutes); forwarded headers are ignored.

### LAN camera TLS (:8772)
The LAN endpoint is **TLS only** — there is no plaintext fallback,
so the Mac pairing token never crosses the LAN in cleartext. On
first run Command Center generates a self-signed ECDSA certificate
(`~/.cyberman-command-center/lan-cert.pem` + `lan-key.pem`, both
`0600`, valid ~2 years) and prints its SHA-256 fingerprint at
startup; the fingerprint is also in `/api/ui/status`
(`lanTlsFingerprint`). The phone must **pin** that fingerprint:
accept exactly that certificate, reject anything else.

Setup / migration (coordinated CybermanWatch change required):
1. Update Command Center; note the fingerprint it prints.
2. In CybermanWatch, switch the Mac-camera client to
   `https://<mac>:8772`, store the fingerprint during pairing, and
   verify the presented certificate's SHA-256 against it on every
   connection (custom `X509TrustManager` / OkHttp
   `CertificatePinner` with the SPKI or cert hash as appropriate).
   A mismatch must fail closed with a clear error — never fall
   back to HTTP or trust-all.
3. Keep sending the same bearer token, now inside TLS.
4. Old CybermanWatch builds speaking plain HTTP to :8772 will stop
   working against this Command Center — update both together.

Rotation: an expired/near-expiry/corrupt cert is regenerated at
startup and the **new** fingerprint is printed; the phone rejects
it until the new fingerprint is re-pinned in CybermanWatch.
Deleting `lan-cert.pem` + `lan-key.pem` forces rotation manually.

Mac -> phone/agent calls: settings `phoneTlsFingerprint` /
`macTlsFingerprint` enable the same pinning in the other
direction once the phone API / CybermanMac agent serve TLS; until
then those two legacy endpoints remain plain HTTP on the LAN
(never port-forward them).

### Which connections are still plain HTTP, and why

| Connection | Transport today | Why / migration |
|---|---|---|
| Phone -> Mac camera (:8772) | **HTTPS, pinned** | Done; no fallback. |
| Mac -> CybermanWatch phone API (:8770), incl. `/api/notify` alerts and alert listing/proxy | HTTPS pinned **iff** `phoneTlsFingerprint` is set, else legacy HTTP | Phone API does not serve TLS yet. Migration: CybermanWatch serves HTTPS with a self-signed cert, shows its SHA-256 fingerprint; enter it as `phoneTlsFingerprint`. Every phone call path (status, actions, notify, alerts) honors the pin — a configured fingerprint never downgrades to HTTP. |
| Mac -> CybermanMac agent (:8765) | HTTPS pinned iff `macTlsFingerprint` set, else legacy HTTP | Agent does not serve TLS yet; same migration as phone. |
| Mac -> CybermanServer (:8000, iPhone): status/files, uploads, alert proxy, browser dashboard/lights proxy | HTTPS pinned iff `serverTlsFingerprint` set, else legacy HTTP; bearer <redacted> iff `serverToken` set | CybermanServer v5: paste token + fingerprint into dashboard Settings, Save, Test CybermanServer. Token never shown back. Pre-v5 = plain HTTP, no password. Never port-forward :8000. |
| Dashboard UI (:8771) | HTTP on 127.0.0.1 only, Origin/Host checked | Loopback only; not reachable from the LAN. |
| CybermanServer browser proxy (ephemeral loopback port) | HTTP on 127.0.0.1 only, isolated origin, strict Host/CSP/fetch-metadata | Serves only allowlisted CybermanServer pages; no Command Center APIs. Never port-forward. |
| Lyrics/artwork lookups | HTTPS to public APIs | No tokens sent. |

`/api/ui/status` reports this as `transportSecurity`
(`phone`/`mac`/`server`/`lanCamera`: `https-pinned` or
`http-legacy`) without exposing any token, so the current state
is visible in diagnostics.

### CybermanServer v5 browser access (isolated-origin proxy)

The dashboard's **Open dashboard** / **Open lights** links do not
go directly to the iPhone, and proxied CybermanServer pages are
**not** served from the Command Center dashboard origin
(`127.0.0.1:8771`). Upstream HTML is untrusted: if it executed on
the dashboard origin, script in it could call same-origin
settings/device APIs. Instead Command Center starts a dedicated
proxy listener bound to `127.0.0.1` on an ephemeral port (a
separate browser origin, different every restart; the dashboard
learns it from `serverProxyOrigin` in `/api/ui/status`). Only the
allowlisted proxy handler is registered there — no settings,
phone, Mac, camera, or clipboard routes exist on that origin —
with strict Host validation, fetch-metadata/Origin checks (only
top-level navigation may arrive cross-site; POSTs must be
same-origin), a strict CSP (`frame-ancestors 'none'`,
`object-src 'none'`, `base-uri 'none'`, `form-action 'self'`,
`connect-src 'self'`), frame denial, and no cookies set or
forwarded in either direction. The listener is loopback-only and
must never be port-forwarded; if it cannot start, the links stay
disabled rather than falling back to the dashboard origin.

Browser navigation cannot attach an `Authorization` header, so
Command Center attaches the saved `serverToken` server-side and
forwards only an allowlist of CybermanServer paths (`/`,
`/lights/`, `/files/`, `/files/<name>`, `/api/status`,
`/api/files`, `/api/lights/status`, `POST /lights/`, `POST
/api/lights`, `POST /files/upload`) to the configured host/port,
honoring the saved TLS fingerprint pin (mismatch fails closed,
no HTTP fallback). The token never reaches browser JavaScript,
HTML, URLs, storage, or error messages; browser-supplied
cookies/credentials are not forwarded; redirects are not followed
(only allowlisted relative targets pass through); request/response
bodies are capped and timed out; download filenames/disposition
are rebuilt from sanitized names. Intentionally unavailable
across the isolation boundary: the server's own `/login`/`/logout`
pages (auth is handled server-side), arbitrary upstream paths,
framing the proxied pages, and any access from proxied content
back into Command Center APIs. Direct browser access to
`https://<iphone>:8000/` still works with the server's login page
(token pasted once, 30-day cookie), but the proxy needs no
certificate-warning click-through.

Troubleshooting: if Open dashboard/lights does nothing, check the
startup log for "CybermanServer browser proxy (isolated origin)"
— a bind failure disables the links. A 401 page means the saved
token is stale (paste the current one in Settings, Save, Test);
a fingerprint-mismatch error means the server certificate changed
(verify the new fingerprint on the server before re-pinning);
"cross-site request blocked" means something other than a
top-level navigation tried to use the proxy origin.

### Privileged dashboard request boundary

The dashboard origin (`127.0.0.1:8771`) rejects browser requests
whose Fetch Metadata says `same-site` or `cross-site`: another
port on `127.0.0.1` is same-site but cross-origin, so a hostile
local page — or compromised content on the isolated proxy origin —
cannot read status or invoke settings/device APIs. Only
`same-origin` and `none` (typed address/bookmark) fetch metadata
pass; any `Origin` header must exactly match the dashboard's
scheme/host/port, and the Host must be loopback. Requests with
neither Fetch Metadata nor Origin (curl and other non-browser
local diagnostics) are allowed deliberately: any local process
can reach the loopback listener directly, so this boundary is
against browser pages, which send metadata/Origin that is checked
strictly. Fetch Metadata is one signal, not the whole defense —
it works together with Origin validation and the loopback bind.

### TLS migration: phone API + Mac agent

Command Center already speaks pinned HTTPS to the phone API
(:8770) and CybermanMac agent (:8765) **iff** `phoneTlsFingerprint`
/ `macTlsFingerprint` are set in Settings; empty means legacy plain
HTTP (tokens cross the Wi-Fi in cleartext — the dashboard Settings
card warns while any link is legacy). A saved fingerprint is
mandatory: connections fail closed on mismatch/unavailability and
**never** silently downgrade to HTTP or send credentials
unencrypted. To migrate when a peer starts serving TLS:

1. Update the peer (CybermanWatch / CybermanMac) to a build that
   serves HTTPS with a self-signed certificate and displays its
   SHA-256 certificate fingerprint (64 hex characters) in its
   pairing/settings screen. (Neither peer serves TLS yet, so there
   is currently no fingerprint to retrieve from them — do not paste
   a fingerprint from anywhere else.)
2. Paste that fingerprint into the matching Settings field here,
   Save, and confirm the legacy-HTTP warning clears and the card
   reconnects.
3. If the peer regenerates its certificate, connections fail with a
   fingerprint-mismatch error until the new fingerprint is pasted —
   that is the pin working, not a bug. Verify the new fingerprint
   on the peer's own screen before trusting it.

Transport states are distinguishable in errors/diagnostics:
`http-legacy` (no fingerprint), `https-pinned` (configured and
verified), `https-configured-unavailable`, `https-pin-mismatch`
(`transportSecurity` in `/api/ui/status` reports the configured
mode per peer).

### Troubleshooting auth / certificate failures

- **401 / token rejected:** the saved token no longer matches the
  server (e.g. it was rotated). Paste the current token in
  Settings, Save, Test. Rotating the CybermanServer token
  invalidates every paired client until re-paired.
- **429:** too many wrong-token attempts; wait a minute.
- **TLS fingerprint mismatch:** the peer's certificate changed or
  the wrong fingerprint was pasted (check for an extra/missing
  character — it must be exactly 64 hex). Re-copy it from the
  peer's update output/screen; no HTTP fallback is attempted.
- **Unreachable with fingerprint set:** peer is off, on another
  network, or not serving TLS yet. Command Center will not fall
  back to HTTP; either fix the peer or explicitly clear the
  fingerprint in Settings to return to legacy HTTP (not secure).
- **Settings save fails:** entered credentials stay in the form so
  you can fix and retry; they are cleared only after a confirmed
  successful save. Blank credential fields never erase saved ones.

### Reliability: camera lifecycle + status polling

- Mac camera startup is claimed before device enumeration; disarming
  during enumeration invalidates the pending startup, so ffmpeg can
  never launch after all camera modes are off. Concurrent reconciles
  cannot start duplicate captures.
- Dashboard status sources (phone, Mac agent, CybermanServer) are
  collected concurrently under one 6-second deadline with bounded
  Mac-address probing; an offline device returns a partial "timed
  out" section instead of stalling the whole dashboard. The browser
  refresh never overlaps itself and stale responses cannot overwrite
  newer state.
- All peer URLs (phone, Mac agent, CybermanServer, alert/upload
  paths) share one host/port constructor, so IPv4, hostnames, and
  bracketed or unbracketed IPv6 hosts all produce valid URLs.
