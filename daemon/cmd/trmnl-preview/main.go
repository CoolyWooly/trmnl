// trmnl-preview renders one dashboard frame to a PNG (exactly what the panel
// would show), without touching Bluetooth.
//
//	trmnl-preview [-config file] out.png
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"path/filepath"
	"time"

	"trmnl/internal/app"
	"trmnl/internal/epd"
)

func main() {
	cfgPath := flag.String("config", filepath.Join(app.StateDir(), "config.toml"), "config file")
	battery := flag.Int("battery", 0, "battery millivolts to show (0 = hide)")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: trmnl-preview [-config file] [-battery mV] out.png")
	}
	cfg, err := app.LoadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("config %s: %v", *cfgPath, err)
	}
	a := app.New(cfg)
	a.Refresh(context.Background())
	bitmap, bw, err := a.Frame(*battery)
	if err != nil {
		log.Fatal(err)
	}
	if err := app.SavePNG(flag.Arg(0), bw); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s: compressed %d of %d bytes, crc %08x, next wake in %ds\n", flag.Arg(0),
		len(epd.PackBits(bitmap)), len(bitmap), epd.CRC(bitmap), a.SleepSeconds(time.Now()))
}
