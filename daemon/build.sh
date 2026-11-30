#!/bin/zsh
# Builds "build/TRMNL Bridge.app" (daemon + calendar helper) and the preview tool.
set -euo pipefail
cd "${0:A:h}"

APP="build/TRMNL Bridge.app"
PLIST="macos/Info.plist"

rm -rf "$APP"
mkdir -p "$APP/Contents/MacOS"
cp "$PLIST" "$APP/Contents/Info.plist"

# The Info.plist is also embedded in each binary: CoreBluetooth and EventKit
# abort a process whose main bundle has no usage description.
go build -trimpath \
  -ldflags "-s -w -linkmode=external -extldflags '-sectcreate __TEXT __info_plist $PWD/$PLIST'" \
  -o "$APP/Contents/MacOS/trmnld" ./cmd/trmnld

swiftc -O -o "$APP/Contents/MacOS/calhelper" calhelper/main.swift \
  -Xlinker -sectcreate -Xlinker __TEXT -Xlinker __info_plist -Xlinker "$PWD/$PLIST"

codesign --force --deep --sign - "$APP" >/dev/null

go build -trimpath -o build/trmnl-preview ./cmd/trmnl-preview

echo "built: $APP, build/trmnl-preview"
