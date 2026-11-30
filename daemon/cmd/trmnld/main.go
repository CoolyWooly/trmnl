// trmnld feeds a TRMNL e-paper display over Bluetooth LE from this Mac.
// It must run from the "TRMNL Bridge.app" bundle (see build.sh): macOS kills
// processes that touch Bluetooth without a usage description in Info.plist.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"trmnl/internal/app"
	"trmnl/internal/blelink"
	"trmnl/internal/bridge"
)

func main() {
	cfgPath := flag.String("config", filepath.Join(app.StateDir(), "config.toml"), "config file")
	logPath := flag.String("log", "", "append the log to this file instead of stderr")
	flag.Parse()
	log.SetFlags(log.Ldate | log.Ltime)
	if *logPath != "" {
		f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			log.Fatal(err)
		}
		log.SetOutput(f)
	}

	cfg, err := app.LoadConfig(*cfgPath)
	if err != nil {
		log.Fatalf("config %s: %v", *cfgPath, err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("config %s; interval %d min", *cfgPath, cfg.IntervalMinutes)
	a := app.New(cfg)
	a.Refresh(ctx)

	link, err := blelink.Open()
	if err != nil {
		log.Fatal(err)
	}
	if err := bridge.Run(ctx, a, link); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
}
