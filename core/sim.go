// Simulated TCU (demo mode) - answers byte-exactly like the real TCU.
package core

import (
	_ "embed"
	"encoding/binary"
	"math"
	"sync"
	"time"
)

//go:embed demo_eeprom.bin
var demoEEPROM []byte

type SimTCU struct {
	mem        []byte
	t0         time.Time
	resetUntil time.Time
	writeArmed bool // like the real TCU: the first write of a session is rejected until the port is reopened
}

func NewSimTCU() *SimTCU {
	m := make([]byte, eepromSize)
	copy(m, demoEEPROM)
	return &SimTCU{mem: m, t0: time.Now()}
}

func (s *SimTCU) throttleAD(t float64) int {
	cal := ParseEEPROM(s.mem).Cal
	rng := cal["throttle_range"]
	if rng == 0 {
		rng = 700
	}
	x := (math.Sin(t/6) + 1) / 2
	return cal["throttle_offset"] + int(x*float64(rng))
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func (s *SimTCU) monitorWords() []int {
	t := time.Since(s.t0).Seconds()
	cal := ParseEEPROM(s.mem).Cal
	ad := s.throttleAD(t)
	rng := cal["throttle_range"]
	if rng == 0 {
		rng = 1
	}
	load := clamp(int(math.Round(float64(ad-cal["throttle_offset"])*11500/float64(rng))), 0, 11500)
	fl := float64(load) / 11500
	speed := int(1600 + fl*4200 + 30*math.Sin(t*3))
	ambient := 948 + int(2*math.Sin(t/9))
	setpoint := 1370
	if load < 10000 {
		setpoint = int(float64(ambient) + float64(1370-ambient)*fl*0.9)
	}
	airbox := int(float64(setpoint) - 15 + 10*math.Sin(t*1.3))
	servo := clamp(int(float64(load)*0.085), 0, 1000)
	temp := int(250 + 150*fl + 5*math.Sin(t/5))
	return []int{speed, load, ambient, airbox, setpoint, servo, temp}
}

func le16(v int) []byte { return i16le(v) }

// Handle processes a decoded frame (incl. checksum) and returns the answer payload or nil.
func (s *SimTCU) Handle(f []byte) []byte {
	if time.Now().Before(s.resetUntil) || len(f) < 2 || checksum(f[:len(f)-1]) != f[len(f)-1] {
		return nil
	}
	cmd, data := f[0], f[1:len(f)-1]
	switch cmd {
	case 'r', 'R':
		if len(data) < 5 {
			return []byte{nak}
		}
		id := data[0]
		off := int(binary.LittleEndian.Uint16(data[1:]))
		ln := int(binary.LittleEndian.Uint16(data[3:]))
		var val []byte
		if cmd == 'R' {
			if id == ramThrottleAD {
				val = le16(s.throttleAD(time.Since(s.t0).Seconds()))
			}
		} else {
			cal := ParseEEPROM(s.mem).Cal
			switch id {
			case varVersion:
				val = []byte("TLR46   ")
			case varDataset:
				val = []byte("ROTAX99 ")
			case varThrottleOffset:
				val = le16(cal["throttle_offset"])
			case varThrottleRange:
				val = le16(cal["throttle_range"])
			case varServoOffset:
				val = le16(cal["servo_offset"])
			case varServoRange:
				val = le16(cal["servo_range"])
			case varAirboxA:
				val = le16(cal["airbox_a"])
			case varAirboxB:
				val = le16(cal["airbox_b"])
			case varAmbientA:
				val = le16(cal["ambient_a"])
			case varAmbientB:
				val = le16(cal["ambient_b"])
			}
		}
		buf := make([]byte, off+ln+16)
		copy(buf, val)
		return append([]byte{ack}, buf[off:off+ln]...)
	case 'E':
		if len(data) < 3 {
			return []byte{nak}
		}
		addr := int(binary.LittleEndian.Uint16(data))
		ln := int(data[2])
		if addr+ln > eepromSize {
			return []byte{nak}
		}
		return append([]byte{ack}, s.mem[addr:addr+ln]...)
	case 'F':
		if len(data) < 3 {
			return []byte{nak}
		}
		if !s.writeArmed { // first write of a session is rejected (recovered by reopening the port)
			return []byte{nak}
		}
		addr := int(binary.LittleEndian.Uint16(data))
		ln := int(data[2])
		if addr < 2 || addr+ln > eepromSize || len(data) != 3+ln {
			return []byte{nak}
		}
		copy(s.mem[addr:], data[3:])
		return []byte{ack}
	case 'P':
		out := []byte{ack}
		for _, w := range s.monitorWords() {
			out = append(out, le16(w)...)
		}
		return out
	case 'k':
		if len(data) >= 5 && data[0] == 'T' {
			copy(s.mem[0x11:], withCheck(data[1:5]))
			return []byte{ack}
		}
	case 'x':
		s.resetUntil = time.Now().Add(1500 * time.Millisecond)
		return nil
	}
	return []byte{nak}
}

// SimPort behaves like a serial port connected to a SimTCU (with realistic timing).
type SimPort struct {
	tcu     *SimTCU
	dec     FrameDecoder
	mu      sync.Mutex
	out     []byte
	readyAt time.Time
}

func NewSimPort() *SimPort { return &SimPort{tcu: NewSimTCU()} }

func byteTime(n int) time.Duration {
	return time.Duration(float64(n) * 11 / Baud * float64(time.Second))
}

func (p *SimPort) Write(b []byte) (int, error) {
	time.Sleep(byteTime(len(b)))
	for _, f := range p.dec.Feed(b) {
		if r := p.tcu.Handle(f); r != nil {
			raw := BuildFrame(r)
			p.mu.Lock()
			p.out = append(p.out, raw...)
			p.readyAt = time.Now().Add(20*time.Millisecond + byteTime(len(raw)))
			p.mu.Unlock()
		}
	}
	return len(b), nil
}

func (p *SimPort) Read(b []byte) (int, error) {
	end := time.Now().Add(50 * time.Millisecond)
	for {
		p.mu.Lock()
		if len(p.out) > 0 && !time.Now().Before(p.readyAt) {
			n := copy(b, p.out)
			p.out = p.out[n:]
			p.mu.Unlock()
			return n, nil
		}
		p.mu.Unlock()
		if time.Now().After(end) {
			return 0, nil
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (p *SimPort) Purge() error {
	p.mu.Lock()
	p.out = nil
	p.mu.Unlock()
	return nil
}

func (p *SimPort) Close() error { return nil }

// Reopen mimics closing and reopening the port: it arms the simulator's writes.
func (p *SimPort) Reopen() error {
	p.tcu.writeArmed = true
	return p.Purge()
}
