package core

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log"
	"sync"

	"trmnl/internal/app"
)

// Messages to the macOS app, one JSON object per line on stdout:
//
//	{"type":"status","status":{...}}   whenever anything changes
//	{"type":"config","config":{...}}   at start and after every change
//	{"type":"error","error":"..."}     a command failed
//
// Commands from the app, one per line on stdin:
//
//	{"cmd":"refresh"}                      refetch data; full redraw at next wake
//	{"cmd":"forget"}                       unbind the TRMNL
//	{"cmd":"set_config","config":{...}}    apply and save settings
//	{"cmd":"status"}                       resend status and config
//
// stdin closing means the app quit: the core exits.
type message struct {
	Type   string      `json:"type"`
	Status *Status     `json:"status,omitempty"`
	Config *app.Config `json:"config,omitempty"`
	Error  string      `json:"error,omitempty"`
}

type command struct {
	Cmd    string          `json:"cmd"`
	Config json.RawMessage `json:"config,omitempty"`
}

type emitter struct {
	mu  sync.Mutex
	enc *json.Encoder
}

func NewEmitter(w io.Writer) *emitter { return &emitter{enc: json.NewEncoder(w)} }

func (e *emitter) send(m message) {
	if e == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if err := e.enc.Encode(m); err != nil {
		log.Printf("ipc: %v", err)
	}
}

// ServeCommands reads commands until r closes, then calls quit.
func (c *Core) ServeCommands(ctx context.Context, r io.Reader, quit func()) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var cmd command
		if err := json.Unmarshal(sc.Bytes(), &cmd); err != nil {
			c.out.send(message{Type: "error", Error: "bad command: " + err.Error()})
			continue
		}
		var err error
		switch cmd.Cmd {
		case "refresh":
			c.Refresh()
			c.update(func(*Status) {})
		case "forget":
			err = c.Forget()
		case "set_config":
			cfg := c.app.Config() // fields the app does not send stay as they are
			cfg.Calendar.Exclude = nil
			if err = json.Unmarshal(cmd.Config, &cfg); err == nil {
				err = c.SetConfig(normalized(&cfg))
			}
		case "status":
			c.publishConfig()
			c.update(func(*Status) {})
		default:
			c.out.send(message{Type: "error", Error: "unknown command " + cmd.Cmd})
		}
		if err != nil {
			log.Printf("%s: %v", cmd.Cmd, err)
			c.out.send(message{Type: "error", Error: err.Error()})
		}
	}
	quit()
}

func normalized(c *app.Config) *app.Config {
	if c.IntervalMinutes < 1 {
		c.IntervalMinutes = 5
	}
	if c.IntervalMinutes > 180 {
		c.IntervalMinutes = 180
	}
	if c.Calendar.Exclude == nil {
		c.Calendar.Exclude = []string{}
	}
	return c
}
