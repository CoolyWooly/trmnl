// Package bridge serves dashboard frames to the TRMNL over BLE.
package bridge

import (
	"context"
	"log"
	"path/filepath"
	"time"

	"tinygo.org/x/bluetooth"

	"trmnl/internal/app"
	"trmnl/internal/blelink"
	"trmnl/internal/epd"
)

// Run serves the device forever.
func Run(ctx context.Context, a *app.App, link *blelink.Link) error {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				a.Refresh(ctx)
			}
		}
	}()

	log.Printf("waiting for %s …", blelink.DeviceName)
	for ctx.Err() == nil {
		r, err := link.WaitDevice(ctx)
		if err != nil {
			return err
		}
		start := time.Now()
		if err := serve(a, link, r); err != nil {
			log.Printf("session failed after %v: %v", time.Since(start).Round(time.Millisecond), err)
		}
		// The device stops advertising once served; don't catch the tail of its advertising.
		select {
		case <-ctx.Done():
		case <-time.After(3 * time.Second):
		}
	}
	return ctx.Err()
}

func serve(a *app.App, link *blelink.Link, r bluetooth.ScanResult) error {
	t0 := time.Now()
	s, err := link.Connect(r)
	if err != nil {
		return err
	}
	defer s.Close()

	st, err := s.ReadStatus()
	if err != nil {
		return err
	}
	log.Printf("device: wake=%s battery=%dmV screen_crc=%08x since_full=%d missed=%d fw=%d (rssi %d)",
		st.WakeName(), st.BatteryMV, st.ImageCRC, st.SinceFull, st.Missed, st.FW, r.RSSI)

	bitmap, bw, err := a.Frame(int(st.BatteryMV))
	if err != nil {
		return err
	}
	crc := epd.CRC(bitmap)
	sleep := a.SleepSeconds(time.Now())

	if crc == st.ImageCRC {
		if err := s.Sleep(sleep); err != nil {
			return err
		}
		log.Printf("unchanged; sleep %ds (%v)", sleep, time.Since(t0).Round(time.Millisecond))
		return nil
	}

	comp := epd.PackBits(bitmap)
	full := st.Wake == 2 // a button press gets a clean full refresh
	err = s.SendImage(comp, crc, full, sleep, false)
	if err != nil {
		log.Printf("fast transfer failed (%v); retrying with acknowledged writes", err)
		err = s.SendImage(comp, crc, full, sleep, true)
	}
	if err != nil {
		return err
	}
	log.Printf("sent %d bytes (crc %08x); sleep %ds (%v)", len(comp), crc, sleep, time.Since(t0).Round(time.Millisecond))
	if err := app.SavePNG(filepath.Join(app.StateDir(), "screen.png"), bw); err != nil {
		log.Printf("save screen.png: %v", err)
	}
	return nil
}
