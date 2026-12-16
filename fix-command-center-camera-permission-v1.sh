#!/bin/bash
# Fix Mac camera live view showing black / "no frames from ffmpeg".
# Cause: the Command Center .app Info.plist has no
# NSCameraUsageDescription, so macOS silently denies camera access
# to ffmpeg launched by Command Center (Terminal has its own grant,
# which is why a manual ffmpeg test works).
# This script only patches the installed .app: adds the camera usage
# description, ad-hoc signs the bundle with its stable identifier,
# resets that app's camera permission so macOS asks again, and
# relaunches. Binary, version, and settings are untouched.
set -euo pipefail

APP="$HOME/Applications/Cyberman Command Center.app"
PLIST="$APP/Contents/Info.plist"
BUNDLE_ID="com.joseph.cyberman-command-center"
[ -f "$PLIST" ] || { echo "ERROR: $PLIST not found. Is Command Center installed in ~/Applications?"; exit 1; }

echo "Stopping Command Center..."
pkill -f "cyberman-command-center-mac-intel" 2>/dev/null || true
sleep 1

echo "Adding camera usage description..."
/usr/libexec/PlistBuddy -c "Add :NSCameraUsageDescription string 'Cyberman Command Center uses the Mac camera for the Mac security camera live view and motion alerts.'" "$PLIST" 2>/dev/null \
  || /usr/libexec/PlistBuddy -c "Set :NSCameraUsageDescription 'Cyberman Command Center uses the Mac camera for the Mac security camera live view and motion alerts.'" "$PLIST"

echo "Signing the app bundle..."
codesign --force --deep --sign - --identifier "$BUNDLE_ID" "$APP"
touch "$APP"

echo "Resetting camera permission for Command Center so macOS asks again..."
tccutil reset Camera "$BUNDLE_ID" || true

echo "Launching Command Center..."
open "$APP"
for i in 1 2 3 4 5 6 7 8 9 10; do
  if curl -s -o /dev/null http://127.0.0.1:8771/; then break; fi
  sleep 1
done
curl -s -o /dev/null http://127.0.0.1:8771/ || { echo "STOP: Command Center did not come up; check /tmp/cyberman-command-center.log"; exit 1; }

echo "Done. Now click Live view in the Mac Camera box."
echo "macOS should ask for camera permission - click Allow."
echo "Then the green camera light should come on and the feed should show."
