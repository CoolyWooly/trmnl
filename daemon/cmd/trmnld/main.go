// trmnld is the TRMNL bridge core: it renders the dashboard and feeds it to the
// TRMNL over Bluetooth LE. The TRMNL macOS app runs it with -ipc and talks to
// it over stdin/stdout (see internal/core/ipc.go); it can also run on its own.
//
// It must run from inside the app bundle: macOS kills processes that touch
// Bluetooth without a usage description in Info.plist.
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
	"trmnl/internal/core"
)

func main() {
	cfgPath := flag.String("config", filepath.Join(app.StateDir(), "config.toml"), "config file")
	logPath := flag.String("log", "", "append the log to this file instead of stderr")
	ipc := flag.Bool("ipc", false, "talk to the macOS app over stdin/stdout")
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
	log.Printf("core start; config %s; interval %d min; device %q", *cfgPath, cfg.IntervalMinutes, cfg.Device.ID)

	var c *core.Core
	if *ipc {
		c = core.New(app.New(cfg), *cfgPath, core.NewEmitter(os.Stdout))
		c.ExitOnStall = true                    // the app starts the core again when it exits
		go c.ServeCommands(ctx, os.Stdin, stop) // the app quitting closes stdin
	} else {
		c = core.New(app.New(cfg), *cfgPath, nil)
	}
	if err := c.Run(ctx); err != nil && ctx.Err() == nil {
		log.Fatal(err)
	}
	log.Printf("core stop")
}
