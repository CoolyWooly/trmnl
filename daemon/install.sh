#!/bin/zsh
# Installs TRMNL.app into ~/Applications, turns on "open at login" and starts it.
# Also removes the older background daemon ("TRMNL Bridge"), if present.
#   ./install.sh            build, install, start
#   ./install.sh uninstall  quit the app and remove it from login items
set -euo pipefail
cd "${0:A:h}"

APP="$HOME/Applications/TRMNL.app"
AGENT="$HOME/Library/LaunchAgents/local.trmnl.app.plist"

quit_app() {
  osascript -e 'tell application id "local.trmnl.app" to quit' >/dev/null 2>&1 || true
  pkill -f "TRMNL.app/Contents/MacOS/TRMNL" 2>/dev/null || true
  sleep 1
}

remove_old_bridge() {
  launchctl bootout "gui/$(id -u)/local.trmnl.bridge" 2>/dev/null || true
  rm -f "$HOME/Library/LaunchAgents/local.trmnl.bridge.plist"
  pkill -f "TRMNL Bridge.app/Contents/MacOS/trmnld" 2>/dev/null || true
  rm -rf "$HOME/Applications/TRMNL Bridge.app"
}

if [[ "${1:-}" == "uninstall" ]]; then
  quit_app
  rm -f "$AGENT"
  echo "TRMNL quit and removed from login items. App: $APP, settings: ~/Library/Application Support/trmnl/"
  exit 0
fi

./build.sh
quit_app
remove_old_bridge
mkdir -p "$HOME/Applications" "$(dirname "$AGENT")"
rm -rf "$APP"
cp -R build/TRMNL.app "$APP"

# Open at login (the app's settings toggle manages the same file).
cat > "$AGENT" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>local.trmnl.app</string>
	<key>ProgramArguments</key>
	<array>
		<string>$APP/Contents/MacOS/TRMNL</string>
		<string>--background</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<dict>
		<key>SuccessfulExit</key>
		<false/>
	</dict>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
EOF

open "$APP"
echo "TRMNL installed and started. Log: ~/Library/Logs/trmnl.log"
