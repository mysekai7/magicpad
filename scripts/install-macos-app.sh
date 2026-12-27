#!/bin/sh
set -eu

REPO_ROOT=$(CDPATH= cd -- "$(dirname -- "$0")/.." && pwd)
APP="$HOME/Applications/MagicPad.app"
PLIST="$HOME/Library/LaunchAgents/com.local.magicpad.plist"
LOG="$HOME/Library/Logs/magicpad.log"

cd "$REPO_ROOT"
echo "Building MagicPad (release)..."
swift build -c release

echo "Packaging $APP..."
mkdir -p "$APP/Contents/MacOS" "$APP/Contents/Resources" "$HOME/Library/LaunchAgents" "$HOME/Library/Logs"
cp -f .build/release/MagicPad "$APP/Contents/MacOS/MagicPad"
rm -rf "$APP/Contents/Resources/MagicPad_MagicPadCore.bundle"
cp -R .build/release/MagicPad_MagicPadCore.bundle "$APP/Contents/Resources/"

cat > "$APP/Contents/Info.plist" <<'EOF'
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleDevelopmentRegion</key>
    <string>en</string>
    <key>CFBundleExecutable</key>
    <string>MagicPad</string>
    <key>CFBundleIdentifier</key>
    <string>com.local.magicpad</string>
    <key>CFBundleInfoDictionaryVersion</key>
    <string>6.0</string>
    <key>CFBundleName</key>
    <string>MagicPad</string>
    <key>CFBundlePackageType</key>
    <string>APPL</string>
    <key>CFBundleShortVersionString</key>
    <string>1.0</string>
    <key>CFBundleVersion</key>
    <string>1</string>
    <key>LSUIElement</key>
    <true/>
</dict>
</plist>
EOF

codesign --force --deep --sign - --identifier com.local.magicpad "$APP"

cat > "$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>Label</key>
    <string>com.local.magicpad</string>
    <key>ProgramArguments</key>
    <array>
        <string>$APP/Contents/MacOS/MagicPad</string>
        <string>--no-qr</string>
    </array>
    <key>RunAtLoad</key>
    <true/>
    <key>KeepAlive</key>
    <true/>
    <key>StandardOutPath</key>
    <string>$LOG</string>
    <key>StandardErrorPath</key>
    <string>$LOG</string>
</dict>
</plist>
EOF

launchctl bootout "gui/$(id -u)" "$PLIST" 2>/dev/null || true
launchctl bootstrap "gui/$(id -u)" "$PLIST"

echo "Installed and started com.local.magicpad."
echo "Grant Accessibility permission once in: System Settings -> Privacy & Security -> Accessibility -> $APP"
