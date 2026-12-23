// BLE protocol shared with the Mac daemon (daemon/internal/ble/protocol.go).
// All multi-byte integers are little-endian.
#pragma once
#include <stdint.h>

#define TRMNL_BLE_NAME      "TRMNL-BLE"
#define TRMNL_SERVICE_UUID  "7e1a0001-5c2b-4c6e-9a51-7f1b0e2d3c40"
#define TRMNL_STATUS_UUID   "7e1a0002-5c2b-4c6e-9a51-7f1b0e2d3c40" // read
#define TRMNL_DATA_UUID     "7e1a0003-5c2b-4c6e-9a51-7f1b0e2d3c40" // write: u32 offset + bytes
#define TRMNL_CTRL_UUID     "7e1a0004-5c2b-4c6e-9a51-7f1b0e2d3c40" // write + notify

#define PROTO_VERSION 1
#define FW_VERSION    3

#define IMG_W     800
#define IMG_H     480
#define IMG_BYTES (IMG_W / 8 * IMG_H) // 48000; 1 bpp, rows top-down, MSB = left, 1 = white

// PackBits worst case is +1 byte per 128; keep a margin.
#define MAX_COMPRESSED (IMG_BYTES + IMG_BYTES / 64 + 64)

enum WakeReason : uint8_t {
  WAKE_RESET  = 0, // power-on, flash, reset button
  WAKE_TIMER  = 1,
  WAKE_BUTTON = 2,
  WAKE_OTHER  = 3,
};

// CTRL commands (Mac -> device)
//   BEGIN:  [0x01][u32 compressed_len][u32 crc32_of_raw_bitmap][u8 flags]
//   COMMIT: [0x02][u16 sleep_seconds]
//   SLEEP:  [0x03][u16 sleep_seconds]   (nothing to draw)
enum Cmd : uint8_t {
  CMD_BEGIN  = 0x01,
  CMD_COMMIT = 0x02,
  CMD_SLEEP  = 0x03,
};

#define FLAG_FULL_REFRESH 0x01 // the Mac decides when to clear ghosting; else partial if possible

// CTRL notification (device -> Mac): [cmd][result][u32 detail]
enum Result : uint8_t {
  RES_OK         = 0,
  RES_BAD_CMD    = 1,
  RES_INCOMPLETE = 2, // detail = bytes received
  RES_DECODE     = 3, // detail = decoded length
  RES_CRC        = 4, // detail = crc the device computed
  RES_NOMEM      = 5,
};

#pragma pack(push, 1)
struct StatusPacket {
  uint8_t  proto;          // PROTO_VERSION
  uint8_t  wake_reason;    // WakeReason
  uint16_t battery_mv;
  uint32_t image_crc;      // CRC32 of the bitmap currently on screen (0 = unknown)
  uint16_t fw_version;
  uint16_t since_full;     // partial refreshes since the last full refresh
  uint16_t missed;         // consecutive wakes with no Mac
  uint16_t reserved;
};
#pragma pack(pop)
