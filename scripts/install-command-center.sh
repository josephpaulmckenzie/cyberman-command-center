#!/bin/bash
# WARNING: legacy installer — prefer cc-update, which installs into
# the .app and preserves camera/mic keys + signing. This script
# still copies the binary into ~/Documents/Code (known trap).
# Install Cyberman Command Center on Joseph's Mac: binary in
# ~/Documents/Code/cyberman-command-center, .app wrapper in ~/Applications.
set -euo pipefail
SCRIPT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd -- "$SCRIPT_DIR/.." && pwd)"
BIN_SRC="$REPO_ROOT/dist/cyberman-command-center-mac-intel"
[ -f "$BIN_SRC" ] || BIN_SRC="$REPO_ROOT/cyberman-command-center-mac-intel"
if [ ! -f "$BIN_SRC" ]; then
  echo "ERROR: binary not found. Run: bash scripts/build.sh"
  exit 1
fi
DEST="$HOME/Documents/Code/cyberman-command-center"
mkdir -p "$DEST" "$HOME/Applications"
cp "$BIN_SRC" "$DEST/cyberman-command-center-mac-intel"
chmod +x "$DEST/cyberman-command-center-mac-intel"
xattr -d com.apple.quarantine "$DEST/cyberman-command-center-mac-intel" 2>/dev/null || true

APP="$HOME/Applications/Cyberman Command Center.app"
mkdir -p "$APP/Contents/MacOS"
cat > "$APP/Contents/Info.plist" <<'PLIST'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleName</key><string>Cyberman Command Center</string>
<key>CFBundleExecutable</key><string>launcher</string>
<key>CFBundleIdentifier</key><string>com.joseph.cyberman-command-center</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>NSMicrophoneUsageDescription</key><string>Cyberman Command Center may use the Mac microphone for camera features.</string>
<key>NSCameraUsageDescription</key><string>Cyberman Command Center uses the Mac camera for the Mac security camera live view and motion alerts.</string>
<key>LSUIElement</key><false/>
</dict></plist>
PLIST
cat > "$APP/Contents/MacOS/launcher" <<LAUNCH
#!/bin/bash
# Start server if not already running, then open the UI.
if ! curl -s -o /dev/null http://127.0.0.1:8771/; then
  nohup "$DEST/cyberman-command-center-mac-intel" >/tmp/cyberman-command-center.log 2>&1 &
  sleep 1
fi
open http://127.0.0.1:8771/
LAUNCH
chmod +x "$APP/Contents/MacOS/launcher"
# Sign with the stable bundle identifier so macOS camera permission
# (NSCameraUsageDescription above) sticks across launches/updates.
codesign --force --deep --sign - --identifier com.joseph.cyberman-command-center "$APP"
touch "$APP"
echo "Installed: $APP"
echo "Launching…"
open "$APP"
echo "Next: in the Settings card, paste your CybermanMac agent token and Save."
