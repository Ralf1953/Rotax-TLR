//go:build windows

// Serial port access on Windows via the Win32 API (no external libraries).
package core

import (
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	advapi32             = syscall.NewLazyDLL("advapi32.dll")
	procGetCommState     = kernel32.NewProc("GetCommState")
	procSetCommState     = kernel32.NewProc("SetCommState")
	procSetCommTimeouts  = kernel32.NewProc("SetCommTimeouts")
	procSetupComm        = kernel32.NewProc("SetupComm")
	procPurgeComm        = kernel32.NewProc("PurgeComm")
	procEscapeCommFunc   = kernel32.NewProc("EscapeCommFunction")
	procSetConsoleTitleW = kernel32.NewProc("SetConsoleTitleW")
	procRegEnumValueW    = advapi32.NewProc("RegEnumValueW")
)

type dcb struct {
	DCBlength  uint32
	BaudRate   uint32
	Flags      uint32
	wReserved  uint16
	XonLim     uint16
	XoffLim    uint16
	ByteSize   byte
	Parity     byte
	StopBits   byte
	XonChar    byte
	XoffChar   byte
	ErrorChar  byte
	EofChar    byte
	EvtChar    byte
	wReserved1 uint16
}

type commTimeouts struct {
	ReadIntervalTimeout         uint32
	ReadTotalTimeoutMultiplier  uint32
	ReadTotalTimeoutConstant    uint32
	WriteTotalTimeoutMultiplier uint32
	WriteTotalTimeoutConstant   uint32
}

const (
	purgeTxAbort = 0x0001
	purgeRxAbort = 0x0002
	purgeTxClear = 0x0004
	purgeRxClear = 0x0008
	setRTS       = 3
	clrRTS       = 4
	setDTR       = 5
	clrDTR       = 6
)

type winSerial struct {
	h    syscall.Handle
	name string
	dtr  bool
	rts  bool
}

// OpenSerial opens e.g. "COM3" with 4800 baud, 8N2, no handshake.
func OpenSerial(name string, dtr, rts bool) (Port, error) {
	path, err := syscall.UTF16PtrFromString(`\\.\` + name)
	if err != nil {
		return nil, err
	}
	h, err := syscall.CreateFile(path, syscall.GENERIC_READ|syscall.GENERIC_WRITE, 0, nil,
		syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, fmt.Errorf("cannot open %s: %v", name, err)
	}
	procSetupComm.Call(uintptr(h), 4096, 4096)
	var d dcb
	d.DCBlength = uint32(unsafe.Sizeof(d))
	if r, _, e := procGetCommState.Call(uintptr(h), uintptr(unsafe.Pointer(&d))); r == 0 {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("GetCommState %s: %v", name, e)
	}
	d.BaudRate = Baud
	d.ByteSize = 8
	d.Parity = 0       // NOPARITY
	d.StopBits = 2     // TWOSTOPBITS
	flags := uint32(1) // fBinary
	if dtr {
		flags |= 1 << 4 // DTR_CONTROL_ENABLE
	}
	if rts {
		flags |= 1 << 12 // RTS_CONTROL_ENABLE
	}
	d.Flags = flags
	if r, _, e := procSetCommState.Call(uintptr(h), uintptr(unsafe.Pointer(&d))); r == 0 {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("SetCommState %s: %v", name, e)
	}
	to := commTimeouts{ReadIntervalTimeout: 0xFFFFFFFF, ReadTotalTimeoutMultiplier: 0xFFFFFFFF,
		ReadTotalTimeoutConstant: 50, WriteTotalTimeoutConstant: 2000}
	if r, _, e := procSetCommTimeouts.Call(uintptr(h), uintptr(unsafe.Pointer(&to))); r == 0 {
		syscall.CloseHandle(h)
		return nil, fmt.Errorf("SetCommTimeouts %s: %v", name, e)
	}
	if dtr {
		procEscapeCommFunc.Call(uintptr(h), setDTR)
	} else {
		procEscapeCommFunc.Call(uintptr(h), clrDTR)
	}
	if rts {
		procEscapeCommFunc.Call(uintptr(h), setRTS)
	} else {
		procEscapeCommFunc.Call(uintptr(h), clrRTS)
	}
	s := &winSerial{h: h, name: name, dtr: dtr, rts: rts}
	s.Purge()
	return s, nil
}

// Reopen closes and reopens the port with the same settings (recovery after 'N').
func (s *winSerial) Reopen() error {
	syscall.CloseHandle(s.h)
	time.Sleep(200 * time.Millisecond)
	var err error
	for i := 0; i < 5; i++ { // the handle can need a moment before the port can be reopened
		var p Port
		if p, err = OpenSerial(s.name, s.dtr, s.rts); err == nil {
			s.h = p.(*winSerial).h
			return nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return err
}

func (s *winSerial) Write(p []byte) (int, error) {
	var n uint32
	err := syscall.WriteFile(s.h, p, &n, nil)
	return int(n), err
}

func (s *winSerial) Read(p []byte) (int, error) {
	var n uint32
	err := syscall.ReadFile(s.h, p, &n, nil)
	return int(n), err
}

func (s *winSerial) Purge() error {
	procPurgeComm.Call(uintptr(s.h), purgeRxAbort|purgeRxClear|purgeTxAbort|purgeTxClear)
	return nil
}

func (s *winSerial) Close() error { return syscall.CloseHandle(s.h) }

type portInfo struct {
	Device      string `json:"device"`
	Description string `json:"description"`
}

// ListPorts reads HKLM\HARDWARE\DEVICEMAP\SERIALCOMM.
func ListPorts() []portInfo {
	var key syscall.Handle
	sub, _ := syscall.UTF16PtrFromString(`HARDWARE\DEVICEMAP\SERIALCOMM`)
	if syscall.RegOpenKeyEx(syscall.HKEY_LOCAL_MACHINE, sub, 0, syscall.KEY_READ, &key) != nil {
		return nil
	}
	defer syscall.RegCloseKey(key)
	var ports []portInfo
	for i := uint32(0); i < 256; i++ {
		name := make([]uint16, 256)
		nameLen := uint32(len(name))
		data := make([]uint16, 256)
		dataLen := uint32(len(data) * 2)
		var typ uint32
		r, _, _ := procRegEnumValueW.Call(uintptr(key), uintptr(i), uintptr(unsafe.Pointer(&name[0])),
			uintptr(unsafe.Pointer(&nameLen)), 0, uintptr(unsafe.Pointer(&typ)),
			uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&dataLen)))
		if r != 0 {
			break
		}
		dev := syscall.UTF16ToString(data)
		desc := strings.TrimPrefix(syscall.UTF16ToString(name[:nameLen]), `\Device\`)
		ports = append(ports, portInfo{dev, desc})
	}
	sort.Slice(ports, func(a, b int) bool { return comNum(ports[a].Device) < comNum(ports[b].Device) })
	return ports
}

func comNum(s string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(strings.ToUpper(s), "COM"))
	return n
}

func openFolder(dir string) { exec.Command("explorer", dir).Start() }

func setConsoleTitle(t string) {
	p, _ := syscall.UTF16PtrFromString(t)
	procSetConsoleTitleW.Call(uintptr(unsafe.Pointer(p)))
}
