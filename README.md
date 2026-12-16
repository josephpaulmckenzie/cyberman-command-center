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
bash install-command-center.sh   # installs binary + .app wrapper, launches it
```

Or manually:

```bash
xattr -d com.apple.quarantine ./cyberman-command-center-mac-intel 2>/dev/null
./cyberman-command-center-mac-intel
```

It serves the UI at http://127.0.0.1:8771/ (localhost only) and opens
your browser. Settings live in `~/.cyberman-command-center/config.json`.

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
Preview shows the live webcam; Save snapshot (.jpg) downloads the
current frame and saves it on the Mac.

Mac camera requirements, honestly:
- **ffmpeg** does the capturing (AVFoundation). Install with
  MacPorts: `sudo port install ffmpeg` (lands at
  `/opt/local/bin/ffmpeg`; Command Center checks PATH plus
  `/opt/local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`).
  Homebrew alternative: `brew install ffmpeg`.
- First arm/preview may prompt for **Camera permission** — allow
  it, or check System Settings → Privacy & Security → Camera.
- The **green camera light stays on** while armed or previewing.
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

## Build from source
```bash
./build.sh        # go test + cross-compile darwin/amd64 into dist/
```
Stdlib only — no dependencies to fetch.

## Security
- UI binds 127.0.0.1 only. Config + clip history files are `0600`.
- Tokens are never logged or sent back to the browser.
- Phone API (v1.9) is LAN + Bearer token: never port-forward it.
