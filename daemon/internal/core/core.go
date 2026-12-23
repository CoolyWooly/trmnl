// Package core runs the TRMNL bridge: it keeps data fresh, waits for the
// device over BLE, serves it frames, and reports its state to the macOS app
// as JSON lines (see ipc.go).
package core

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"tinygo.org/x/bluetooth"

	"trmnl/internal/app"
	"trmnl/internal/blelink"
	"trmnl/internal/epd"
	"trmnl/internal/render"
)

// Session is the outcome of one device wake.
type Session struct {
	At         time.Time `json:"at"`
	OK         bool      `json:"ok"`
	Error      string    `json:"error,omitempty"`
	BatteryMV  int       `json:"battery_mv"`
	BatteryPct int       `json:"battery_pct"`
	RSSI       int       `json:"rssi"`
	Wake       string    `json:"wake"`
	Sent       bool      `json:"sent"` // false: picture unchanged or night, only told to sleep
	Bytes      int       `json:"bytes"`
	Millis     int64     `json:"millis"`
}

// Phases of the bridge.
const (
	PhaseStarting  = "starting"
	PhaseBluetooth = "bluetooth_unavailable"
	PhasePairing   = "pairing" // no device bound yet: waiting for any TRMNL
	PhaseWaiting   = "waiting" // waiting for the bound TRMNL to wake up
	PhaseConnected = "connected"
)

type Status struct {
	Phase          string       `json:"phase"`
	BluetoothError string       `json:"bluetooth_error,omitempty"`
	DeviceID       string       `json:"device_id"`
	DeviceName     string       `json:"device_name"`
	Last           *Session     `json:"last,omitempty"`
	LastOK         *Session     `json:"last_ok,omitempty"`
	NextWake       time.Time    `json:"next_wake"`
	ScreenPNG      string       `json:"screen_png"`
	ScreenAt       time.Time    `json:"screen_at"`
	FullAt         time.Time    `json:"full_at"` // last full (flashing) refresh
	PreviewPNG     string       `json:"preview_png"`
	PreviewAt      time.Time    `json:"preview_at"`
	PushPending    bool         `json:"push_pending"`
	Sources        []app.Source `json:"sources"`
}

type Core struct {
	app     *app.App
	cfgPath string
	out     *emitter // nil when not talking to the macOS app

	// ExitOnStall makes Run return ErrScanStalled when the bound TRMNL is
	// overdue. Set it only when something restarts the core (the macOS app).
	ExitOnStall bool

	mu        sync.Mutex
	st        Status
	forceFull bool
	refreshCh chan struct{}
}

func New(a *app.App, cfgPath string, out *emitter) *Core {
	c := &Core{app: a, cfgPath: cfgPath, out: out, refreshCh: make(chan struct{}, 1)}
	c.st.Phase = PhaseStarting
	c.st.ScreenPNG = filepath.Join(app.StateDir(), "screen.png")
	c.st.PreviewPNG = filepath.Join(app.StateDir(), "preview.png")
	c.loadStatus()
	cfg := a.Config()
	c.st.DeviceID, c.st.DeviceName = cfg.Device.ID, cfg.Device.Name
	return c
}

func statusPath() string { return filepath.Join(app.StateDir(), "status.json") }

func (c *Core) loadStatus() {
	b, err := os.ReadFile(statusPath())
	if err != nil {
		return
	}
	var old Status
	if json.Unmarshal(b, &old) == nil {
		c.st.Last, c.st.LastOK, c.st.NextWake, c.st.ScreenAt = old.Last, old.LastOK, old.NextWake, old.ScreenAt
		c.st.FullAt = old.FullAt
	}
}

// update changes the status under the lock, then persists and publishes it.
func (c *Core) update(f func(*Status)) {
	c.mu.Lock()
	f(&c.st)
	c.st.Sources = c.app.Sources()
	c.st.PushPending = c.forceFull
	snap := c.st
	c.mu.Unlock()

	if b, err := json.MarshalIndent(snap, "", "  "); err == nil {
		_ = os.WriteFile(statusPath(), b, 0o644)
	}
	c.out.send(message{Type: "status", Status: &snap})
}

func (c *Core) publishConfig() {
	cfg := c.app.Config()
	c.out.send(message{Type: "config", Config: &cfg})
}

// Run serves the device until ctx ends.
func (c *Core) Run(ctx context.Context) error {
	c.publishConfig()
	c.refreshAndPreview(ctx)

	go func() { // keep data and the preview fresh
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			case <-c.refreshCh:
			}
			c.refreshAndPreview(ctx)
		}
	}()

	var link *blelink.Link
	for link == nil {
		l, err := blelink.Open()
		if err == nil {
			link = l
			break
		}
		log.Printf("%v", err)
		c.update(func(s *Status) { s.Phase, s.BluetoothError = PhaseBluetooth, err.Error() })
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(15 * time.Second):
		}
	}

	for ctx.Err() == nil {
		c.update(func(s *Status) {
			s.BluetoothError = ""
			if s.DeviceID == "" {
				s.Phase = PhasePairing
			} else {
				s.Phase = PhaseWaiting
			}
		})
		log.Printf("waiting for %s …", blelink.DeviceName)
		r, err := c.waitDevice(ctx, link)
		if err != nil {
			return err
		}
		c.serve(link, r)
		// The device stops advertising once served; don't catch its tail.
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
	return ctx.Err()
}

const (
	// scanGrace is how late the bound TRMNL may be before the scan counts as stuck.
	scanGrace = 2 * time.Minute
	// maxDeviceSleep matches the firmware's MAX_BACKOFF_SEC: a TRMNL that keeps
	// missing the Mac still wakes at least this often.
	maxDeviceSleep = 30 * time.Minute
	// chargeJumpMV is a rise well above the ADC noise (≤8 mV seen): the TRMNL was charged.
	chargeJumpMV = 30
)

// steadyBattery keeps the shown voltage from creeping up on ADC noise: it only
// falls, unless the reading jumps by more than chargeJumpMV.
func steadyBattery(prev, mv int) int {
	if prev == 0 || mv < prev || mv > prev+chargeJumpMV {
		return mv
	}
	return prev
}

// fullDue tells if the periodic full refresh is due at this wake. Half an
// interval of slack picks the nearest wake, whichever side of the mark it is on.
func fullDue(now, last time.Time, intervalMin, everyMin int) bool {
	return now.Sub(last) >= time.Duration(everyMin)*time.Minute-time.Duration(intervalMin)*time.Minute/2
}

// nightWake tells if this wake must leave the screen alone: from 23:00 to 6:00
// a timer wake (1) does not redraw, a button press or a reset does.
func nightWake(now time.Time, wake uint8) bool {
	return wake == 1 && (now.Hour() >= 23 || now.Hour() < 6)
}

// ErrScanStalled means the bound TRMNL did not show up when it should have.
// CoreBluetooth can stop reporting a device to a long-running process, and
// only a new process clears that, so Run returns and the macOS app restarts
// the core (see Core.ExitOnStall).
var ErrScanStalled = errors.New("TRMNL did not show up when expected, Bluetooth scan presumed stuck; exiting so the app restarts the core")

// scanDeadline returns when waiting for the bound TRMNL stops being plausible.
// nextWake is when the TRMNL was last told to wake up; zero means no deadline.
func scanDeadline(now, nextWake time.Time, bound bool) time.Time {
	if !bound {
		return time.Time{} // pairing: a new TRMNL may take any time to appear
	}
	if nextWake.After(now) {
		return nextWake.Add(scanGrace)
	}
	// The expected wake is past or unknown: the TRMNL may be backing off.
	return now.Add(maxDeviceSleep + scanGrace)
}

// waitDevice waits for the bound TRMNL (or any, while pairing). With
// ExitOnStall it gives up with ErrScanStalled once the deadline passes. The
// deadline is checked against the wall clock: Go timers pause while the Mac
// sleeps, the wall clock does not.
func (c *Core) waitDevice(ctx context.Context, link *blelink.Link) (bluetooth.ScanResult, error) {
	accept := func(id string) bool {
		want := c.app.Config().Device.ID
		return want == "" || want == id
	}
	if !c.ExitOnStall {
		return link.WaitDevice(ctx, accept)
	}
	c.mu.Lock()
	nextWake := c.st.NextWake
	c.mu.Unlock()
	deadline := scanDeadline(time.Now().Round(0), nextWake, c.app.Config().Device.ID != "")
	if deadline.IsZero() {
		return link.WaitDevice(ctx, accept)
	}

	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stalled atomic.Bool
	go func() {
		t := time.NewTicker(15 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-wctx.Done():
				return
			case now := <-t.C:
				if now.Round(0).After(deadline) {
					stalled.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	r, err := link.WaitDevice(wctx, accept)
	if err != nil && stalled.Load() && ctx.Err() == nil {
		log.Printf("no %s by %s", blelink.DeviceName, deadline.Format("15:04:05"))
		return r, ErrScanStalled
	}
	return r, err
}

// lastBatteryMV is the voltage shown last, 0 if unknown. It survives restarts.
func (c *Core) lastBatteryMV() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.st.LastOK == nil {
		return 0
	}
	return c.st.LastOK.BatteryMV
}

func (c *Core) refreshAndPreview(ctx context.Context) {
	c.app.Refresh(ctx)
	if _, bw, err := c.app.Frame(c.lastBatteryMV()); err == nil {
		if err := app.SavePNG(c.st.PreviewPNG, bw); err == nil {
			c.update(func(s *Status) { s.PreviewAt = time.Now() })
			return
		}
	}
	c.update(func(*Status) {})
}

// Refresh refetches all data now and pushes a full refresh at the next wake.
func (c *Core) Refresh() {
	c.app.Invalidate()
	c.mu.Lock()
	c.forceFull = true
	c.mu.Unlock()
	select {
	case c.refreshCh <- struct{}{}:
	default:
	}
}

// SetConfig applies and saves a new config from the macOS app.
func (c *Core) SetConfig(cfg *app.Config) error {
	if err := cfg.Save(c.cfgPath); err != nil {
		return err
	}
	c.app.SetConfig(cfg)
	c.update(func(s *Status) { s.DeviceID, s.DeviceName = cfg.Device.ID, cfg.Device.Name })
	c.publishConfig()
	select {
	case c.refreshCh <- struct{}{}:
	default:
	}
	return nil
}

// Forget unbinds the device; the next TRMNL that wakes up gets bound.
func (c *Core) Forget() error {
	cfg := c.app.Config()
	cfg.Device.ID, cfg.Device.Name = "", ""
	return c.SetConfig(&cfg)
}

func (c *Core) serve(link *blelink.Link, r bluetooth.ScanResult) {
	t0 := time.Now()
	sess := &Session{At: t0, RSSI: int(r.RSSI)}
	id := r.Address.String()
	c.update(func(s *Status) { s.Phase = PhaseConnected })

	err := c.session(link, r, sess)
	sess.Millis = time.Since(t0).Milliseconds()
	if err != nil {
		sess.Error = err.Error()
		log.Printf("session failed after %dms: %v", sess.Millis, err)
	} else {
		sess.OK = true
	}

	// First contact with an unbound TRMNL binds it.
	if cfg := c.app.Config(); cfg.Device.ID == "" && sess.BatteryMV > 0 {
		cfg.Device.ID = id
		cfg.Device.Name = r.LocalName()
		if cfg.Device.Name == "" {
			cfg.Device.Name = blelink.DeviceName
		}
		log.Printf("bound to %s (%s)", cfg.Device.Name, id)
		if err := c.SetConfig(&cfg); err != nil {
			log.Printf("save config: %v", err)
		}
	}

	c.update(func(s *Status) {
		s.Last = sess
		if sess.OK {
			s.LastOK = sess
		}
	})
}

func (c *Core) session(link *blelink.Link, r bluetooth.ScanResult, sess *Session) error {
	s, err := link.Connect(r)
	if err != nil {
		return err
	}
	defer s.Close()

	st, err := s.ReadStatus()
	if err != nil {
		return err
	}
	sess.BatteryMV, sess.Wake = steadyBattery(c.lastBatteryMV(), int(st.BatteryMV)), st.WakeName()
	sess.BatteryPct = render.BatteryPercent(sess.BatteryMV)
	log.Printf("device: wake=%s battery=%dmV screen_crc=%08x since_full=%d missed=%d fw=%d (rssi %d)",
		st.WakeName(), st.BatteryMV, st.ImageCRC, st.SinceFull, st.Missed, st.FW, r.RSSI)

	bitmap, bw, err := c.app.Frame(sess.BatteryMV)
	if err != nil {
		return err
	}
	crc := epd.CRC(bitmap)
	sleep := c.app.SleepSeconds(time.Now())
	next := time.Now().Add(time.Duration(sleep) * time.Second)

	c.mu.Lock()
	force, fullAt := c.forceFull, c.st.FullAt
	c.mu.Unlock()

	night := nightWake(time.Now(), st.Wake)
	if (crc == st.ImageCRC || night) && !force {
		if err := s.Sleep(sleep); err != nil {
			return err
		}
		log.Printf("not redrawn (night=%t); sleep %ds", night, sleep)
		c.update(func(s *Status) { s.NextWake = next })
		return nil
	}

	comp := epd.PackBits(bitmap)
	cfg := c.app.Config()
	// A button press or "refresh now" gets a clean full refresh too.
	full := force || st.Wake == 2 || fullDue(time.Now(), fullAt, cfg.IntervalMinutes, cfg.FullRefreshMinutes)
	err = s.SendImage(comp, crc, full, sleep, false)
	if err != nil {
		log.Printf("fast transfer failed (%v); retrying with acknowledged writes", err)
		err = s.SendImage(comp, crc, full, sleep, true)
	}
	if err != nil {
		return err
	}
	sess.Sent, sess.Bytes = true, len(comp)
	log.Printf("sent %d bytes (crc %08x, full=%t); sleep %ds", len(comp), crc, full, sleep)

	c.mu.Lock()
	c.forceFull = false
	c.mu.Unlock()
	if err := app.SavePNG(c.st.ScreenPNG, bw); err != nil {
		log.Printf("save screen.png: %v", err)
	}
	c.update(func(s *Status) {
		s.NextWake, s.ScreenAt = next, time.Now()
		if full {
			s.FullAt = time.Now().Round(0) // wall clock: the monotonic one stops while the Mac sleeps
		}
	})
	return nil
}
