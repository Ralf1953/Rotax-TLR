//go:build linux && !android

// Serial access on Linux: lists the real ports, opens them at 4800 baud 8N2 and
// drives the DTR/RTS lines exactly like the Windows build (DTR on, RTS off),
// which the TLR/TCU interface relies on.
package core

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"syscall"
	"time"
	"unsafe"
)

// cbaudMask is the CBAUD bit field in c_cflag (not exported by package syscall).
const cbaudMask = 0x100f

type unixSerial struct{ f *os.File }

func ioctl(fd, req, arg uintptr) syscall.Errno {
	_, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	return e
}

func OpenSerial(name string, dtr, rts bool) (Port, error) {
	f, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	fd := f.Fd()
	var t syscall.Termios
	if ioctl(fd, syscall.TCGETS, uintptr(unsafe.Pointer(&t))) == 0 {
		t.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP |
			syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
		t.Oflag &^= syscall.OPOST
		t.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
		t.Cflag &^= syscall.CSIZE | syscall.PARENB // 8 data bits, no parity
		t.Cflag |= syscall.CS8 | syscall.CSTOPB | syscall.CLOCAL | syscall.CREAD // 8N2, ignore modem lines for carrier
		t.Cflag &^= cbaudMask                                                    // 4800 baud
		t.Cflag |= syscall.B4800
		t.Ispeed = syscall.B4800
		t.Ospeed = syscall.B4800
		t.Cc[syscall.VMIN] = 0
		t.Cc[syscall.VTIME] = 0
		ioctl(fd, syscall.TCSETS, uintptr(unsafe.Pointer(&t)))
	}
	// Drive the control lines like Windows (default DTR on, RTS off). Linux
	// otherwise leaves both high on open, which blocks the TCU interface.
	var status uint32
	if ioctl(fd, syscall.TIOCMGET, uintptr(unsafe.Pointer(&status))) == 0 {
		if dtr {
			status |= syscall.TIOCM_DTR
		} else {
			status &^= syscall.TIOCM_DTR
		}
		if rts {
			status |= syscall.TIOCM_RTS
		} else {
			status &^= syscall.TIOCM_RTS
		}
		ioctl(fd, syscall.TIOCMSET, uintptr(unsafe.Pointer(&status)))
	}
	return &unixSerial{f}, nil
}

func (s *unixSerial) Write(p []byte) (int, error) { return s.f.Write(p) }

func (s *unixSerial) Read(p []byte) (int, error) {
	s.f.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	n, err := s.f.Read(p)
	if err != nil && os.IsTimeout(err) {
		return n, nil
	}
	return n, err
}

func (s *unixSerial) Purge() error {
	buf := make([]byte, 256)
	for {
		s.f.SetReadDeadline(time.Now().Add(time.Millisecond))
		n, _ := s.f.Read(buf)
		if n == 0 {
			return nil
		}
	}
}

func (s *unixSerial) Close() error { return s.f.Close() }

type portInfo struct {
	Device      string `json:"device"`
	Description string `json:"description"`
}

// ListPorts enumerates the serial ports that are actually present: USB adapters
// (/dev/ttyUSB*, /dev/ttyACM*) and on-board UARTs (/dev/ttyS* with real hardware).
func ListPorts() []portInfo {
	var ports []portInfo
	addGlob := func(pattern, desc string) {
		m, _ := filepath.Glob(pattern)
		sort.Strings(m)
		for _, dev := range m {
			ports = append(ports, portInfo{dev, desc})
		}
	}
	addGlob("/dev/ttyUSB*", "USB serial")
	addGlob("/dev/ttyACM*", "USB (ACM)")
	sm, _ := filepath.Glob("/dev/ttyS*")
	sort.Strings(sm)
	for _, dev := range sm {
		name := filepath.Base(dev)
		if _, err := os.Stat("/sys/class/tty/" + name + "/device"); err == nil {
			ports = append(ports, portInfo{dev, "Serial"})
		}
	}
	return ports
}

func openFolder(dir string) { exec.Command("xdg-open", dir).Start() }

func setConsoleTitle(string) {}
