// TRMNL BLE firmware for the 7.5" OG DIY Kit (XIAO ESP32-S3).
//
// Each wake: advertise over BLE, let the Mac daemon connect and push an image,
// draw it on the e-paper panel, deep sleep until the next timer or button press.

#include <Arduino.h>
#include <LittleFS.h>
#include <NimBLEDevice.h>
#include <bb_epaper.h>
#include <driver/rtc_io.h>
#include <esp_sleep.h>

#include "protocol.h"

// ---- Board pins (official firmware, device "xiao_epaper_display") ----
#define EPD_SCK     7
#define EPD_MOSI    9
#define EPD_CS      44
#define EPD_RST     38
#define EPD_DC      10
#define EPD_BUSY    4
#define PIN_BUTTON  5
#define PIN_BATT    1
#define PIN_BATT_EN 6

// ---- Timing ----
#define DEFAULT_SLEEP_SEC   300   // used until the Mac tells us otherwise
#define MAX_BACKOFF_SEC     1800  // when the Mac is away, wake at most this rarely
#define ADV_WINDOW_TIMER_MS 12000 // how long to wait for the Mac after a timer wake
#define ADV_WINDOW_LONG_MS  30000 // after a button press or reset
#define SESSION_TIMEOUT_MS  30000 // max time connected
#define FULL_REFRESH_EVERY  12    // partial refreshes between full (anti-ghosting) refreshes
#define DEV_CYCLE_SEC       20    // DEV_NO_DEEP_SLEEP: pause between cycles

// The panel controller loses its RAM in deep sleep, but a partial (non-flashing)
// refresh needs the previous frame too. Keep it in flash, PackBits-compressed.
#define PREV_PATH "/screen.pb"

// ---- State kept across deep sleep (and software resets) ----
#define RTC_MAGIC 0x54524d31 // "TRM1"
struct RtcState {
  uint32_t magic;
  uint32_t image_crc;
  uint16_t since_full;
  uint16_t missed;
  uint16_t sleep_sec;
  uint16_t pad;
};
RTC_NOINIT_ATTR static RtcState rtc;

// ---- Session state (written from the NimBLE task, read from loop) ----
static volatile bool g_connected = false;
static volatile bool g_ever_connected = false;
static volatile uint32_t g_connected_at = 0;
static volatile bool g_commit_pending = false;
static volatile bool g_done = false;          // Mac said COMMIT or SLEEP and we answered
static volatile bool g_have_image = false;    // a verified image waits to be drawn
static volatile uint16_t g_sleep_sec = 0;     // 0 = not set by the Mac this wake
static volatile uint32_t g_expected_len = 0;
static volatile uint32_t g_expected_crc = 0;
static volatile uint32_t g_received = 0;      // highest contiguous byte received
static volatile bool g_force_full = false;

static uint8_t *g_comp = nullptr;  // compressed image from the Mac
static uint8_t *g_image = nullptr; // two 1-bpp planes: new bitmap, then the one on screen now
#define g_prev (g_image + IMG_BYTES)

static NimBLECharacteristic *g_ctrl = nullptr;
static BBEPAPER bbep;

// ---------------------------------------------------------------------------

static uint32_t crc32_ieee(const uint8_t *p, size_t n) {
  uint32_t crc = 0xFFFFFFFFu;
  while (n--) {
    crc ^= *p++;
    for (int k = 0; k < 8; k++) crc = (crc >> 1) ^ (0xEDB88320u & (0u - (crc & 1u)));
  }
  return ~crc;
}

// PackBits decoder. Returns decoded length or -1 on malformed / overflowing input.
static int packbits_decode(const uint8_t *src, size_t src_len, uint8_t *dst, size_t dst_len) {
  size_t i = 0, o = 0;
  while (i < src_len) {
    int8_t n = (int8_t)src[i++];
    if (n >= 0) {
      size_t cnt = (size_t)n + 1;
      if (i + cnt > src_len || o + cnt > dst_len) return -1;
      memcpy(dst + o, src + i, cnt);
      i += cnt;
      o += cnt;
    } else if (n != -128) {
      size_t cnt = (size_t)(1 - n);
      if (i >= src_len || o + cnt > dst_len) return -1;
      memset(dst + o, src[i++], cnt);
      o += cnt;
    }
  }
  return (int)o;
}

static uint16_t read_battery_mv() {
  pinMode(PIN_BATT_EN, OUTPUT);
  digitalWrite(PIN_BATT_EN, HIGH);
  delay(10);
  analogRead(PIN_BATT); // initialise the ADC before analogReadMilliVolts
  uint32_t sum = 0;
  for (int i = 0; i < 8; i++) sum += analogReadMilliVolts(PIN_BATT);
  digitalWrite(PIN_BATT_EN, LOW);
  return (uint16_t)((sum / 8) * 2); // 1:2 divider
}

static WakeReason wake_reason() {
  switch (esp_sleep_get_wakeup_cause()) {
  case ESP_SLEEP_WAKEUP_TIMER: return WAKE_TIMER;
  case ESP_SLEEP_WAKEUP_EXT0: return WAKE_BUTTON;
  case ESP_SLEEP_WAKEUP_UNDEFINED:
#ifdef DEV_NO_DEEP_SLEEP
    if (esp_reset_reason() == ESP_RST_SW) return WAKE_TIMER; // dev cycle restart
#endif
    return WAKE_RESET;
  default: return WAKE_OTHER;
  }
}

static void notify(uint8_t cmd, uint8_t result, uint32_t detail) {
  uint8_t buf[6] = {cmd, result, (uint8_t)detail, (uint8_t)(detail >> 8), (uint8_t)(detail >> 16),
                    (uint8_t)(detail >> 24)};
  g_ctrl->setValue(buf, sizeof(buf));
  g_ctrl->notify();
  Serial.printf("ctrl notify cmd=%u result=%u detail=%lu\n", cmd, result, (unsigned long)detail);
}

// ---- BLE callbacks ---------------------------------------------------------

class ServerCB : public NimBLEServerCallbacks {
  void onConnect(NimBLEServer *srv, ble_gap_conn_desc *desc) override {
    g_connected = true;
    g_ever_connected = true;
    g_connected_at = millis();
    // 15-30 ms interval: the fastest macOS accepts.
    srv->updateConnParams(desc->conn_handle, 12, 24, 0, 400);
    Serial.println("connected");
  }
  void onDisconnect(NimBLEServer *srv) override {
    g_connected = false;
    Serial.println("disconnected");
  }
};

class DataCB : public NimBLECharacteristicCallbacks {
  void onWrite(NimBLECharacteristic *chr) override {
    NimBLEAttValue v = chr->getValue();
    if (v.length() < 5 || !g_comp) return;
    const uint8_t *p = v.data();
    uint32_t off = p[0] | (p[1] << 8) | (p[2] << 16) | ((uint32_t)p[3] << 24);
    size_t n = v.length() - 4;
    if (off + n > g_expected_len || off > g_received) return; // gap or overflow: COMMIT reports it
    memcpy(g_comp + off, p + 4, n);
    if (off + n > g_received) g_received = off + n;
  }
};

class CtrlCB : public NimBLECharacteristicCallbacks {
  void onWrite(NimBLECharacteristic *chr) override {
    NimBLEAttValue v = chr->getValue();
    const uint8_t *p = v.data();
    size_t n = v.length();
    if (n < 1) return;
    switch (p[0]) {
    case CMD_BEGIN: {
      if (n < 10) return notify(CMD_BEGIN, RES_BAD_CMD, n);
      uint32_t len = p[1] | (p[2] << 8) | (p[3] << 16) | ((uint32_t)p[4] << 24);
      uint32_t crc = p[5] | (p[6] << 8) | (p[7] << 16) | ((uint32_t)p[8] << 24);
      if (len == 0 || len > MAX_COMPRESSED) return notify(CMD_BEGIN, RES_BAD_CMD, len);
      if (!g_comp || !g_image) return notify(CMD_BEGIN, RES_NOMEM, 0);
      g_expected_len = len;
      g_expected_crc = crc;
      g_received = 0;
      g_force_full = p[9] & FLAG_FULL_REFRESH;
      g_have_image = false;
      Serial.printf("BEGIN len=%lu crc=%08lx flags=%02x\n", (unsigned long)len, (unsigned long)crc, p[9]);
      return notify(CMD_BEGIN, RES_OK, 0);
    }
    case CMD_COMMIT:
      if (n < 3) return notify(CMD_COMMIT, RES_BAD_CMD, n);
      g_sleep_sec = p[1] | (p[2] << 8);
      g_commit_pending = true; // decode + CRC happen in loop(), not in the BLE task
      return;
    case CMD_SLEEP:
      if (n < 3) return notify(CMD_SLEEP, RES_BAD_CMD, n);
      g_sleep_sec = p[1] | (p[2] << 8);
      notify(CMD_SLEEP, RES_OK, 0);
      g_done = true;
      return;
    default: return notify(p[0], RES_BAD_CMD, 0);
    }
  }
};

static void process_commit() {
  g_commit_pending = false;
  if (g_received != g_expected_len) {
    notify(CMD_COMMIT, RES_INCOMPLETE, g_received);
    return;
  }
  int dec = packbits_decode(g_comp, g_expected_len, g_image, IMG_BYTES);
  if (dec != IMG_BYTES) {
    notify(CMD_COMMIT, RES_DECODE, (uint32_t)dec);
    return;
  }
  uint32_t crc = crc32_ieee(g_image, IMG_BYTES);
  if (crc != g_expected_crc) {
    notify(CMD_COMMIT, RES_CRC, crc);
    return;
  }
  g_have_image = true;
  notify(CMD_COMMIT, RES_OK, 0);
  g_done = true;
}

static void ble_start(const StatusPacket &st) {
  NimBLEDevice::init(TRMNL_BLE_NAME);
  NimBLEDevice::setPower(ESP_PWR_LVL_P9);
  NimBLEDevice::setMTU(517);

  NimBLEServer *srv = NimBLEDevice::createServer();
  srv->setCallbacks(new ServerCB());
  NimBLEService *svc = srv->createService(TRMNL_SERVICE_UUID);

  NimBLECharacteristic *status = svc->createCharacteristic(TRMNL_STATUS_UUID, NIMBLE_PROPERTY::READ);
  status->setValue((const uint8_t *)&st, sizeof(st));

  NimBLECharacteristic *data =
    svc->createCharacteristic(TRMNL_DATA_UUID, NIMBLE_PROPERTY::WRITE | NIMBLE_PROPERTY::WRITE_NR);
  data->setCallbacks(new DataCB());

  g_ctrl = svc->createCharacteristic(TRMNL_CTRL_UUID, NIMBLE_PROPERTY::WRITE | NIMBLE_PROPERTY::NOTIFY);
  g_ctrl->setCallbacks(new CtrlCB());

  svc->start();

  NimBLEAdvertising *adv = NimBLEDevice::getAdvertising();
  adv->addServiceUUID(TRMNL_SERVICE_UUID);
  adv->setScanResponse(true); // name goes into the scan response
  adv->setMinInterval(32);    // 20 ms: get found quickly
  adv->setMaxInterval(48);    // 30 ms
  adv->start();
  Serial.println("advertising");
}

static bool fs_ready() {
  static bool mounted = false;
  if (!mounted) mounted = LittleFS.begin(true); // formats the partition on first use
  if (!mounted) Serial.println("LittleFS mount failed");
  return mounted;
}

// Load the frame that is on screen now into g_prev. False if it is missing or does
// not match rtc.image_crc: then only a full refresh is safe.
static bool load_prev() {
  if (rtc.image_crc == 0 || !fs_ready()) return false;
  File f = LittleFS.open(PREV_PATH, "r");
  if (!f) return false;
  size_t len = f.size();
  uint8_t *buf = (len && len <= MAX_COMPRESSED) ? (uint8_t *)malloc(len) : nullptr;
  bool ok = buf && f.read(buf, len) == len && packbits_decode(buf, len, g_prev, IMG_BYTES) == IMG_BYTES &&
            crc32_ieee(g_prev, IMG_BYTES) == rtc.image_crc;
  free(buf);
  f.close();
  if (!ok) Serial.println("previous frame unusable");
  return ok;
}

static void save_prev() {
  if (!fs_ready()) return;
  File f = LittleFS.open(PREV_PATH, "w");
  bool ok = f && f.write(g_comp, g_expected_len) == g_expected_len;
  if (f) f.close();
  if (!ok) {
    Serial.println("saving frame failed");
    LittleFS.remove(PREV_PATH); // a stale file must not be mistaken for the screen
  }
}

// Partial: only pixels that differ from g_prev change, no flashing. Full: the panel
// flashes black/white to clear ghosting.
static void draw_image(bool partial) {
  uint32_t t0 = millis();
  bbep.setPanelType(EP75_800x480);
  bbep.initIO(EPD_DC, EPD_RST, EPD_BUSY, EPD_CS, EPD_MOSI, EPD_SCK, 8000000);
  bbep.setMemoryMode(BBEP_MODE_1BPP);
  bbep.setBuffer(g_image);
  bbep.writePlane(PLANE_0);              // new frame
  if (partial) bbep.writePlane(PLANE_1); // old frame, to diff against
  bbep.refresh(partial ? REFRESH_PARTIAL : REFRESH_FULL, true);
  bbep.sleep(DEEP_SLEEP);
  Serial.printf("drawn (%s) in %lu ms\n", partial ? "partial" : "full", (unsigned long)(millis() - t0));
}

[[noreturn]] static void go_to_sleep(uint32_t sec) {
  Serial.printf("sleeping %lu s\n", (unsigned long)sec);
  Serial.flush();
#ifdef DEV_NO_DEEP_SLEEP
  delay((sec < DEV_CYCLE_SEC ? sec : DEV_CYCLE_SEC) * 1000UL);
  ESP.restart();
#else
  esp_sleep_enable_timer_wakeup((uint64_t)sec * 1000000ULL);
  rtc_gpio_pullup_en((gpio_num_t)PIN_BUTTON);
  rtc_gpio_pulldown_dis((gpio_num_t)PIN_BUTTON);
  esp_sleep_enable_ext0_wakeup((gpio_num_t)PIN_BUTTON, 0);
  esp_deep_sleep_start();
#endif
  for (;;) {}
}

void setup() {
  uint32_t t_start = millis();
  Serial.begin(115200);
  Serial.setTxTimeoutMs(0); // never block on USB when no host is listening

  WakeReason wake = wake_reason();
  if (rtc.magic != RTC_MAGIC || wake == WAKE_RESET) {
    memset(&rtc, 0, sizeof(rtc));
    rtc.magic = RTC_MAGIC;
    rtc.sleep_sec = DEFAULT_SLEEP_SEC;
  }
  pinMode(PIN_BUTTON, INPUT_PULLUP);

  g_comp = (uint8_t *)malloc(MAX_COMPRESSED);
  g_image = (uint8_t *)malloc(2 * IMG_BYTES);

  StatusPacket st = {};
  st.proto = PROTO_VERSION;
  st.wake_reason = wake;
  st.battery_mv = read_battery_mv();
  st.image_crc = rtc.image_crc;
  st.fw_version = FW_VERSION;
  st.since_full = rtc.since_full;
  st.missed = rtc.missed;
  Serial.printf("wake=%u batt=%umV crc=%08lx missed=%u\n", wake, st.battery_mv, (unsigned long)st.image_crc,
                st.missed);

  ble_start(st);

  const uint32_t window = (wake == WAKE_TIMER) ? ADV_WINDOW_TIMER_MS : ADV_WINDOW_LONG_MS;
  const uint32_t t_adv = millis();
  for (;;) {
    if (g_commit_pending) process_commit();
    if (g_done) {
      // Give the Mac a moment to read the notification and disconnect cleanly.
      uint32_t t = millis();
      while (g_connected && millis() - t < 1500) delay(10);
      break;
    }
    if (!g_ever_connected && millis() - t_adv > window) break;
    if (g_ever_connected && !g_connected && !g_commit_pending) break; // Mac left without finishing
    if (g_connected && millis() - g_connected_at > SESSION_TIMEOUT_MS) break;
    delay(10);
  }

  NimBLEDevice::deinit(true);

  uint32_t sleep_sec;
  if (g_done) {
    rtc.missed = 0;
    if (g_sleep_sec) rtc.sleep_sec = g_sleep_sec;
    sleep_sec = rtc.sleep_sec;
  } else {
    // No Mac this time: back off (x2, x4, x8 ...) up to MAX_BACKOFF_SEC.
    if (rtc.missed < 0xFFFF) rtc.missed++;
    uint8_t shift = rtc.missed > 4 ? 4 : rtc.missed;
    sleep_sec = (uint32_t)rtc.sleep_sec << shift;
    if (sleep_sec > MAX_BACKOFF_SEC) sleep_sec = MAX_BACKOFF_SEC;
    if (sleep_sec < rtc.sleep_sec) sleep_sec = rtc.sleep_sec;
  }

  if (g_have_image) {
    bool full = g_force_full || rtc.since_full >= FULL_REFRESH_EVERY || !load_prev();
    draw_image(!full);
    save_prev();
    rtc.image_crc = g_expected_crc;
    rtc.since_full = full ? 0 : rtc.since_full + 1;
  }

  Serial.printf("awake %lu ms\n", (unsigned long)(millis() - t_start));
  go_to_sleep(sleep_sec);
}

void loop() {}
