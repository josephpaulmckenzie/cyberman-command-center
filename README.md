# Cyberman Command Center

Mac control panel for Joseph's Cyberman setup: phone, watch bridge,
lights, texts, music, clipboard history, Spark. Dark charcoal/silver/
teal, matching CybermanWatch v1.5+.

See `DESIGN.md` for architecture + the CybermanWatch v1.9 phone-API spec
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

## Build from source
```bash
./build.sh        # go test + cross-compile darwin/amd64 into dist/
```
Stdlib only — no dependencies to fetch.

## Security
- UI binds 127.0.0.1 only. Config + clip history files are `0600`.
- Tokens are never logged or sent back to the browser.
- Phone API (v1.9) is LAN + Bearer token: never port-forward it.
