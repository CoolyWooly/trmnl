#!/bin/zsh
# Installs TRMNL Bridge into ~/Applications and starts it at login (LaunchAgent).
#   ./install.sh            build, install, (re)start
#   ./install.sh uninstall  stop and remove the LaunchAgent (keeps the app and config)
set -euo pipefail
cd "${0:A:h}"

LABEL="local.trmnl.bridge"
AGENT="$HOME/Library/LaunchAgents/$LABEL.plist"
APP="$HOME/Applications/TRMNL Bridge.app"
LOG="$HOME/Library/Logs/trmnl-bridge.log"

stop() {
  launchctl bootout "gui/$(id -u)/$LABEL" 2>/dev/null || true
  pkill -f "TRMNL Bridge.app/Contents/MacOS/trmnld" 2>/dev/null || true
}

if [[ "${1:-}" == "uninstall" ]]; then
  stop
  rm -f "$AGENT"
  echo "LaunchAgent removed. App: $APP, config: ~/Library/Application Support/trmnl/"
  exit 0
fi

./build.sh
stop
mkdir -p "$HOME/Applications" "$HOME/Library/LaunchAgents" "$HOME/Library/Logs"
rm -rf "$APP"
cp -R "build/TRMNL Bridge.app" "$APP"

cat > "$AGENT" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>$LABEL</string>
	<key>ProgramArguments</key>
	<array>
		<string>$APP/Contents/MacOS/trmnld</string>
		<string>-log</string>
		<string>$LOG</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ProcessType</key>
	<string>Interactive</string>
</dict>
</plist>
EOF

launchctl bootstrap "gui/$(id -u)" "$AGENT"
echo "TRMNL Bridge started. Log: $LOG"
