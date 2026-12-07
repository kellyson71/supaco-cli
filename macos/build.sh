#!/usr/bin/env bash
# Compila o SupacoBar, monta ~/Applications/SupacoBar.app e (com --login) abre sozinho no login.
# Uso: macos/build.sh [--login]
set -euo pipefail
cd "$(dirname "$0")/SupacoBar"

swift build -c release
BIN="$(swift build -c release --show-bin-path)/SupacoBar"

APP="$HOME/Applications/SupacoBar.app"
pkill -x SupacoBar 2>/dev/null || true
rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources"
cp "$BIN" "$APP/Contents/MacOS/SupacoBar"
cat > "$APP/Contents/Info.plist" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key><string>Supaco</string>
  <key>CFBundleDisplayName</key><string>Supaco</string>
  <key>CFBundleIdentifier</key><string>com.kellyson.supacobar</string>
  <key>CFBundleExecutable</key><string>SupacoBar</string>
  <key>CFBundlePackageType</key><string>APPL</string>
  <key>CFBundleShortVersionString</key><string>1.0</string>
  <key>CFBundleVersion</key><string>1</string>
  <key>LSMinimumSystemVersion</key><string>26.0</string>
  <key>LSUIElement</key><true/>
  <key>NSHighResolutionCapable</key><true/>
</dict>
</plist>
PL
codesign --force --deep --sign - "$APP"

if [ "${1:-}" = "--login" ]; then
  PLIST="$HOME/Library/LaunchAgents/com.kellyson.supacobar.plist"
  cat > "$PLIST" <<PL
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>com.kellyson.supacobar</string>
  <key>ProgramArguments</key><array><string>/usr/bin/open</string><string>-a</string><string>$APP</string></array>
  <key>RunAtLoad</key><true/>
</dict>
</plist>
PL
  echo "Abre sozinho no login ($PLIST)"
fi

open "$APP"
echo "SupacoBar instalado em $APP"
