// Package blelink talks to the TRMNL firmware over BLE (see firmware/src/protocol.h).
package blelink

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"tinygo.org/x/bluetooth"
)

const DeviceName = "TRMNL-BLE"

var (
	serviceUUID = mustUUID("7e1a0001-5c2b-4c6e-9a51-7f1b0e2d3c40")
	statusUUID  = mustUUID("7e1a0002-5c2b-4c6e-9a51-7f1b0e2d3c40")
	dataUUID    = mustUUID("7e1a0003-5c2b-4c6e-9a51-7f1b0e2d3c40")
	ctrlUUID    = mustUUID("7e1a0004-5c2b-4c6e-9a51-7f1b0e2d3c40")
)

const (
	cmdBegin  = 0x01
	cmdCommit = 0x02
	cmdSleep  = 0x03

	flagFullRefresh = 0x01
)

var resultNames = map[byte]string{0: "ok", 1: "bad command", 2: "incomplete", 3: "decode error", 4: "crc mismatch", 5: "no memory"}

func mustUUID(s string) bluetooth.UUID {
	u, err := bluetooth.ParseUUID(s)
	if err != nil {
		panic(err)
	}
	return u
}

var WakeNames = []string{"reset", "timer", "button", "other"}

type Status struct {
	Proto     uint8
	Wake      uint8
	BatteryMV uint16
	ImageCRC  uint32
	FW        uint16
	SinceFull uint16
	Missed    uint16
}

func (s Status) WakeName() string {
	if int(s.Wake) < len(WakeNames) {
		return WakeNames[s.Wake]
	}
	return fmt.Sprint(s.Wake)
}

type Link struct{ a *bluetooth.Adapter }

func Open() (*Link, error) {
	a := bluetooth.DefaultAdapter
	if err := a.Enable(); err != nil {
		return nil, fmt.Errorf("bluetooth: %w", err)
	}
	return &Link{a: a}, nil
}

// scanRestartEvery: CoreBluetooth stops a running scan when Bluetooth goes off,
// which happens on every Mac sleep, and does not resume it on wake. A scan that
// is started again picks up from there.
const scanRestartEvery = 30 * time.Second

// WaitDevice scans until a TRMNL that accept() approves advertises, or ctx ends.
// accept gets the CoreBluetooth identifier of the device.
func (l *Link) WaitDevice(ctx context.Context, accept func(id string) bool) (bluetooth.ScanResult, error) {
	found := make(chan bluetooth.ScanResult, 1)
	// Runs on the CoreBluetooth queue: never block here, and leave StopScan to
	// this goroutine (two concurrent StopScan calls can deadlock the queue).
	onResult := func(_ *bluetooth.Adapter, r bluetooth.ScanResult) {
		if (r.HasServiceUUID(serviceUUID) || r.LocalName() == DeviceName) && accept(r.Address.String()) {
			select {
			case found <- r:
			default:
			}
		}
	}
	restart := time.NewTicker(scanRestartEvery)
	defer restart.Stop()
	for {
		done := make(chan error, 1)
		go func() { done <- l.a.Scan(onResult) }()
		select {
		case r := <-found:
			l.stopScan(done)
			return r, nil
		case err := <-done: // the scan ended without StopScan from us: CoreBluetooth refused or failed
			if err == nil {
				err = errors.New("ended by itself")
			}
			return bluetooth.ScanResult{}, fmt.Errorf("bluetooth scan: %w", err)
		case <-restart.C:
			l.stopScan(done)
		case <-ctx.Done():
			l.stopScan(done)
			select {
			case r := <-found: // raced with cancellation
				return r, nil
			default:
			}
			return bluetooth.ScanResult{}, ctx.Err()
		}
		select {
		case r := <-found: // seen while the scan was stopping
			return r, nil
		default:
		}
	}
}

// stopScan stops the scan whose Scan call reports to done and waits for it to
// return. StopScan fails while Scan has not registered yet, so it is retried.
func (l *Link) stopScan(done <-chan error) {
	for {
		if l.a.StopScan() == nil {
			<-done
			return
		}
		select {
		case <-done:
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
}

type Session struct {
	dev                bluetooth.Device
	status, data, ctrl bluetooth.DeviceCharacteristic
	notes              chan []byte
}

const connectTimeout = 8 * time.Second

// bounded returns f's result, or an error once d passes. The adapter's Connect
// needs it: after its own timeout it waits for a disconnect event, which never
// comes if Bluetooth went off (the Mac fell asleep) just before the call.
// shortcut: a stuck f leaks its goroutine, fix it in the library if that adds up.
func bounded[T any](d time.Duration, f func() (T, error)) (T, error) {
	type result struct {
		v   T
		err error
	}
	done := make(chan result, 1)
	go func() {
		v, err := f()
		done <- result{v, err}
	}()
	select {
	case r := <-done:
		return r.v, r.err
	case <-time.After(d):
		var zero T
		return zero, errors.New("no answer from CoreBluetooth")
	}
}

func (l *Link) Connect(r bluetooth.ScanResult) (*Session, error) {
	dev, err := bounded(connectTimeout+4*time.Second, func() (bluetooth.Device, error) {
		return l.a.Connect(r.Address, bluetooth.ConnectionParams{ConnectionTimeout: bluetooth.NewDuration(connectTimeout)})
	})
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	s := &Session{dev: dev, notes: make(chan []byte, 16)}
	fail := func(e error) (*Session, error) { dev.Disconnect(); return nil, e }

	svcs, err := dev.DiscoverServices([]bluetooth.UUID{serviceUUID})
	if err != nil || len(svcs) == 0 {
		return fail(fmt.Errorf("discover service: %v", err))
	}
	chars, err := svcs[0].DiscoverCharacteristics([]bluetooth.UUID{statusUUID, dataUUID, ctrlUUID})
	if err != nil {
		return fail(fmt.Errorf("discover characteristics: %w", err))
	}
	var got int
	for _, c := range chars {
		switch c.UUID() {
		case statusUUID:
			s.status, got = c, got|1
		case dataUUID:
			s.data, got = c, got|2
		case ctrlUUID:
			s.ctrl, got = c, got|4
		}
	}
	if got != 7 {
		return fail(errors.New("device is missing TRMNL characteristics"))
	}
	err = s.ctrl.EnableNotifications(func(b []byte) {
		select {
		case s.notes <- append([]byte(nil), b...):
		default:
		}
	})
	if err != nil {
		return fail(fmt.Errorf("enable notifications: %w", err))
	}
	return s, nil
}

func (s *Session) Close() { s.dev.Disconnect() }

func (s *Session) ReadStatus() (Status, error) {
	buf := make([]byte, 64)
	n, err := s.status.Read(buf)
	if err != nil {
		return Status{}, fmt.Errorf("read status: %w", err)
	}
	if n < 14 {
		return Status{}, fmt.Errorf("status too short (%d bytes)", n)
	}
	le := binary.LittleEndian
	return Status{
		Proto: buf[0], Wake: buf[1], BatteryMV: le.Uint16(buf[2:]), ImageCRC: le.Uint32(buf[4:]),
		FW: le.Uint16(buf[8:]), SinceFull: le.Uint16(buf[10:]), Missed: le.Uint16(buf[12:]),
	}, nil
}

// await waits for the device's answer to cmd.
func (s *Session) await(cmd byte, timeout time.Duration) error {
	t := time.NewTimer(timeout)
	defer t.Stop()
	for {
		select {
		case b := <-s.notes:
			if len(b) < 6 || b[0] != cmd {
				continue
			}
			if b[1] != 0 {
				name := resultNames[b[1]]
				if name == "" {
					name = fmt.Sprint(b[1])
				}
				return fmt.Errorf("device: %s (detail %d)", name, binary.LittleEndian.Uint32(b[2:]))
			}
			return nil
		case <-t.C:
			return fmt.Errorf("no answer to command %d", cmd)
		}
	}
}

// Sleep tells the device to keep its picture and sleep for sec seconds.
func (s *Session) Sleep(sec uint16) error {
	if _, err := s.ctrl.Write([]byte{cmdSleep, byte(sec), byte(sec >> 8)}); err != nil {
		return fmt.Errorf("sleep: %w", err)
	}
	return s.await(cmdSleep, 5*time.Second)
}

// SendImage uploads a PackBits-compressed bitmap and commits it.
// reliable=true uses acknowledged writes (slower; used for retries).
func (s *Session) SendImage(comp []byte, crc uint32, full bool, sleep uint16, reliable bool) error {
	begin := make([]byte, 10)
	begin[0] = cmdBegin
	binary.LittleEndian.PutUint32(begin[1:], uint32(len(comp)))
	binary.LittleEndian.PutUint32(begin[5:], crc)
	if full {
		begin[9] = flagFullRefresh
	}
	if _, err := s.ctrl.Write(begin); err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	if err := s.await(cmdBegin, 5*time.Second); err != nil {
		return err
	}

	mtu, _ := s.data.GetMTU()
	chunk := int(mtu) - 4
	if chunk > 508 {
		chunk = 508
	}
	if chunk < 16 {
		chunk = 16
	}
	pkt := make([]byte, 4+chunk)
	for off := 0; off < len(comp); off += chunk {
		n := min(chunk, len(comp)-off)
		binary.LittleEndian.PutUint32(pkt, uint32(off))
		copy(pkt[4:], comp[off:off+n])
		var err error
		if reliable {
			_, err = s.data.Write(pkt[:4+n])
		} else {
			_, err = s.data.WriteWithoutResponse(pkt[:4+n])
		}
		if err != nil {
			return fmt.Errorf("data at %d: %w", off, err)
		}
	}

	if _, err := s.ctrl.Write([]byte{cmdCommit, byte(sleep), byte(sleep >> 8)}); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	return s.await(cmdCommit, 8*time.Second)
}
