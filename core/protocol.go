// Serial protocol of the Rotax 914 TCU (data set TLR46 / ROTAX99).
//
// Port      : 4800 baud, 8 data bits, no parity, 2 stop bits
// Frame     : 01 <command> <data...> <checksum> 02
// Escape    : 00, 01, 02 inside the frame are sent as 00 xx
// Checksum  : sum of all bytes from command to end of data, low byte
// Answer    : 'A' + data = OK, 'N' = rejected
//
// Commands (little endian):
//
//	r id offs(2) len(2)   read constant (version, calibration)
//	R id offs(2) len(2)   read runtime value (0x1E = throttle AD value)
//	E addr(2) len(1)      read EEPROM
//	F addr(2) len(1) data write EEPROM
//	P                     live data (7 words)
//	k 'T' offs(2) rng(2)  store throttle calibration
//	x                     restart TCU (no answer)
package core

import (
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// serialDebug logs raw TX/RX bytes to stderr when TLR_DEBUG is set, so a tester
// can see whether the TCU answers at all.
var serialDebug = os.Getenv("TLR_DEBUG") != ""

func dbg(dir string, b []byte) {
	if serialDebug {
		fmt.Fprintf(os.Stderr, "[TLR %s %s] %s\n", time.Now().Format("15:04:05.000"), dir, hex.EncodeToString(b))
	}
}

const (
	stx  = 0x01
	etx  = 0x02
	escB = 0x00
	ack  = 0x41
	nak  = 0x4E
	Baud = 4800

	varVersion        = 0x37
	varDataset        = 0x28
	varThrottleOffset = 0x08
	varThrottleRange  = 0x09
	varServoOffset    = 0x0A
	varServoRange     = 0x0B
	varAirboxA        = 0x32
	varAirboxB        = 0x33
	varAmbientA       = 0x34
	varAmbientB       = 0x35
	ramThrottleAD     = 0x1E

	expectedVersion = "TLR46"
)

// Port is a serial-port-like device. Read returns after a short timeout with n=0.
type Port interface {
	Write(p []byte) (int, error)
	Read(p []byte) (int, error)
	Purge() error
	Close() error
}

// TCUError is an error that is shown to the user as is.
type TCUError struct{ Msg string }

func (e *TCUError) Error() string { return e.Msg }

func tcuErr(format string, a ...any) error { return &TCUError{fmt.Sprintf(format, a...)} }

var errRejected = &TCUError{"TCU rejected the command (N)"}
var errTimeout = &TCUError{"No answer from the TCU (SERIAL I/O)"}

func checksum(p []byte) byte {
	var s byte
	for _, b := range p {
		s += b
	}
	return s
}

func escapeBytes(p []byte) []byte {
	out := make([]byte, 0, len(p)+8)
	for _, b := range p {
		if b == escB || b == stx || b == etx {
			out = append(out, escB)
		}
		out = append(out, b)
	}
	return out
}

// BuildFrame builds a complete frame from command+data.
func BuildFrame(payload []byte) []byte {
	body := append(append([]byte{}, payload...), checksum(payload))
	out := []byte{stx}
	out = append(out, escapeBytes(body)...)
	return append(out, etx)
}

// FrameDecoder reassembles frames (unescaped, including checksum) from a byte stream.
type FrameDecoder struct {
	buf  []byte
	in   bool
	escd bool
}

func (d *FrameDecoder) Feed(data []byte) [][]byte {
	var frames [][]byte
	for _, b := range data {
		if !d.in {
			if b == stx {
				d.in, d.buf, d.escd = true, nil, false
			}
			continue
		}
		switch {
		case d.escd:
			d.buf = append(d.buf, b)
			d.escd = false
		case b == escB:
			d.escd = true
		case b == etx:
			frames = append(frames, d.buf)
			d.in = false
		case b == stx:
			d.buf = nil
		default:
			d.buf = append(d.buf, b)
		}
	}
	return frames
}

func splitFrame(f []byte) (byte, []byte, error) {
	if len(f) < 2 {
		return 0, nil, tcuErr("Frame too short")
	}
	if checksum(f[:len(f)-1]) != f[len(f)-1] {
		return 0, nil, tcuErr("Checksum error")
	}
	return f[0], f[1 : len(f)-1], nil
}

// TCU talks to the control unit.
type TCU struct {
	port    Port
	mu      sync.Mutex
	timeout time.Duration
	retries int
}

func NewTCU(p Port) *TCU { return &TCU{port: p, timeout: time.Second, retries: 2} }

func (t *TCU) transact(payload []byte, expect bool) ([]byte, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	_ = t.port.Purge()
	frame := BuildFrame(payload)
	dbg("TX", frame)
	if _, err := t.port.Write(frame); err != nil {
		return nil, tcuErr("SERIAL I/O: %v", err)
	}
	if !expect {
		return nil, nil
	}
	var dec FrameDecoder
	buf := make([]byte, 128)
	end := time.Now().Add(t.timeout)
	for time.Now().Before(end) {
		n, err := t.port.Read(buf)
		if err != nil {
			return nil, tcuErr("SERIAL I/O: %v", err)
		}
		if n == 0 {
			continue
		}
		dbg("RX", buf[:n])
		if fr := dec.Feed(buf[:n]); len(fr) > 0 {
			cmd, data, err := splitFrame(fr[0])
			if err != nil {
				return nil, err
			}
			switch cmd {
			case ack:
				return data, nil
			case nak:
				return nil, errRejected
			default:
				return nil, tcuErr("Unexpected answer 0x%02X", cmd)
			}
		}
	}
	return nil, errTimeout
}

func (t *TCU) request(payload []byte, expect bool) ([]byte, error) {
	var last error
	for i := 0; i <= t.retries; i++ {
		d, err := t.transact(payload, expect)
		if err == nil || errors.Is(err, errRejected) {
			return d, err
		}
		last = err
		time.Sleep(100 * time.Millisecond)
	}
	return nil, last
}

func varReq(cmd byte, id byte, off, ln uint16) []byte {
	p := []byte{cmd, id, 0, 0, 0, 0}
	binary.LittleEndian.PutUint16(p[2:], off)
	binary.LittleEndian.PutUint16(p[4:], ln)
	return p
}

func (t *TCU) ReadVar(id byte, off, ln uint16) ([]byte, error) {
	d, err := t.request(varReq('r', id, off, ln), true)
	if err == nil && len(d) != int(ln) {
		err = tcuErr("Wrong length for r%02X", id)
	}
	return d, err
}

func (t *TCU) ReadRamVar(id byte, off, ln uint16) ([]byte, error) {
	d, err := t.request(varReq('R', id, off, ln), true)
	if err == nil && len(d) != int(ln) {
		err = tcuErr("Wrong length for R%02X", id)
	}
	return d, err
}

func (t *TCU) ReadInt(id byte) (int, error) {
	d, err := t.ReadVar(id, 0, 2)
	if err != nil {
		return 0, err
	}
	return int(int16(binary.LittleEndian.Uint16(d))), nil
}

func (t *TCU) Version() (string, error) {
	d, err := t.ReadVar(varVersion, 0, 8)
	return strings.TrimSpace(string(d)), err
}

func (t *TCU) Dataset() (string, error) {
	a, err := t.ReadVar(varDataset, 0, 4)
	if err != nil {
		return "", err
	}
	b, err := t.ReadVar(varDataset, 4, 4)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(a) + string(b)), nil
}

func (t *TCU) CheckVersion() error {
	v, err := t.Version()
	if err != nil {
		return err
	}
	if v != expectedVersion {
		return tcuErr("WRONG TCU VERSION ! (TCU reports '%s', expected %s)", v, expectedVersion)
	}
	return nil
}

func (t *TCU) ReadEEPROM(addr uint16, ln byte) ([]byte, error) {
	p := []byte{'E', byte(addr), byte(addr >> 8), ln}
	d, err := t.request(p, true)
	if err == nil && len(d) != int(ln) {
		err = tcuErr("Wrong length reading EEPROM @%03X", addr)
	}
	return d, err
}

// Reopenable is a port that can close and reopen its underlying connection.
type Reopenable interface{ Reopen() error }

func (t *TCU) currentPort() Port {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.port
}

// WriteEEPROM writes to the EEPROM. The TCU rejects the first write command of a
// session with 'N'; BUDS recovers by closing and reopening the serial port and
// retrying the same command, so that is what we do here.
func (t *TCU) WriteEEPROM(addr uint16, data []byte) error {
	p := append([]byte{'F', byte(addr), byte(addr >> 8), byte(len(data))}, data...)
	var err error
	for i := 0; i < 5; i++ {
		if _, err = t.request(p, true); err == nil || !errors.Is(err, errRejected) {
			return err
		}
		if r, ok := t.currentPort().(Reopenable); ok {
			time.Sleep(300 * time.Millisecond)
			if e := r.Reopen(); e != nil {
				return tcuErr("Reopening the port after 'N' failed: %v", e)
			}
			time.Sleep(200 * time.Millisecond)
		} else {
			time.Sleep(time.Second)
		}
	}
	return err
}

func (t *TCU) Monitor() ([7]int, error) {
	var w [7]int
	d, err := t.request([]byte{'P'}, true)
	if err != nil {
		return w, err
	}
	if len(d) < 14 {
		return w, tcuErr("Monitor data too short")
	}
	for i := range w {
		w[i] = int(int16(binary.LittleEndian.Uint16(d[2*i:])))
	}
	return w, nil
}

func (t *TCU) ThrottleAD() (int, error) {
	d, err := t.ReadRamVar(ramThrottleAD, 0, 2)
	if err != nil {
		return 0, err
	}
	return int(int16(binary.LittleEndian.Uint16(d))), nil
}

func (t *TCU) WriteThrottle(off, rng int) error {
	p := []byte{'k', 'T', 0, 0, 0, 0}
	binary.LittleEndian.PutUint16(p[2:], uint16(int16(off)))
	binary.LittleEndian.PutUint16(p[4:], uint16(int16(rng)))
	_, err := t.request(p, true)
	return err
}

func (t *TCU) Reset() error {
	_, err := t.request([]byte{'x'}, false)
	return err
}

// Calibration fields in the order of the TLR screen "CONTROL UNIT CALIBRATION".
type calField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	id    byte
}

var calibrationFields = []calField{
	{"servo_offset", "Servo OFFSET", varServoOffset},
	{"servo_range", "Servo RANGE", varServoRange},
	{"throttle_offset", "Throttle OFFSET", varThrottleOffset},
	{"throttle_range", "Throttle RANGE", varThrottleRange},
	{"airbox_a", "Airbox pressure sensor calibration parameter A", varAirboxA},
	{"airbox_b", "Airbox pressure sensor calibration parameter B", varAirboxB},
	{"ambient_a", "Ambient pressure sensor calibration parameter A", varAmbientA},
	{"ambient_b", "Ambient pressure sensor calibration parameter B", varAmbientB},
}

// Standard values from the user manual, fig. 28a / 30 (TLR 4.5/4.6).
var calibrationStandard = map[string]int{
	"servo_offset": 60, "servo_range": 900,
	"throttle_offset": 68, "throttle_range": 677,
	"airbox_a": 12219, "airbox_b": 250,
	"ambient_a": 6720, "ambient_b": -37,
}
