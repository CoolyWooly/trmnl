#!/bin/zsh
# Restores the factory TRMNL firmware (full 16 MB image taken on 2026-11-30).
# If the port is missing, hold BOOT, tap RESET, release BOOT, then run again.
set -euo pipefail
cd "${0:A:h}"
PORT="${1:-$(ls /dev/cu.usbmodem* 2>/dev/null | head -1)}"
[[ -n "$PORT" ]] || { echo "TRMNL not found on USB"; exit 1; }
shasum -a 256 -c factory_full_16MB.bin.sha256
esptool --chip esp32s3 --port "$PORT" --baud 921600 write-flash 0 factory_full_16MB.bin
echo "Factory firmware restored."
