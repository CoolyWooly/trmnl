#!/bin/zsh
# Builds build/TRMNL.app: SwiftUI app + Go core (trmnld) + calendar helper.
set -euo pipefail
cd "${0:A:h}"

APP="build/TRMNL.app"
PLIST="$PWD/macos/Info.plist"
MACOS="$APP/Contents/MacOS"

rm -rf "$APP"
mkdir -p "$MACOS" "$APP/Contents/Resources"
cp "$PLIST" "$APP/Contents/Info.plist"

# The Info.plist is also embedded in each binary: CoreBluetooth and EventKit
# abort a process without a usage description.
EMBED=(-Xlinker -sectcreate -Xlinker __TEXT -Xlinker __info_plist -Xlinker "$PLIST")

swiftc -parse-as-library -swift-version 5 -O -target arm64-apple-macos15 \
  "${EMBED[@]}" -o "$MACOS/TRMNL" macos/app/*.swift

go build -trimpath \
  -ldflags "-s -w -linkmode=external -extldflags '-sectcreate __TEXT __info_plist $PLIST'" \
  -o "$MACOS/trmnld" ./cmd/trmnld

swiftc -O "${EMBED[@]}" -o "$MACOS/calhelper" calhelper/main.swift

# App icon.
ICON=build/AppIcon.iconset
rm -rf "$ICON" && mkdir -p "$ICON"
go run ./macos/mkicon build/icon-1024.png
for s in 16 32 128 256 512; do
  sips -z $s $s build/icon-1024.png --out "$ICON/icon_${s}x${s}.png" >/dev/null
  sips -z $((s * 2)) $((s * 2)) build/icon-1024.png --out "$ICON/icon_${s}x${s}@2x.png" >/dev/null
done
iconutil -c icns "$ICON" -o "$APP/Contents/Resources/AppIcon.icns"

# Sign with the stable local certificate (created on first build) so macOS
# keeps the Bluetooth and Calendar permissions across rebuilds.
source macos/signing.sh
trmnl_codesign --identifier local.trmnl.core "$MACOS/trmnld"
trmnl_codesign --identifier local.trmnl.calhelper "$MACOS/calhelper"
trmnl_codesign "$APP"

go build -trimpath -o build/trmnl-preview ./cmd/trmnl-preview

echo "built: $APP, build/trmnl-preview"
