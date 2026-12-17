//go:build !windows && !linux

// Serial access on non-Windows, non-Linux platforms (macOS etc.) – stub for testing.
package core

import (
	"os"
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

type unixSerial struct{ f *os.File }

func OpenSerial(name string, dtr, rts bool) (Port, error) {
	f, err := os.OpenFile(name, os.O_RDWR|syscall.O_NOCTTY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	var t syscall.Termios
	fd := f.Fd()
	if _, _, e := syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TCGETS, uintptr(unsafe.Pointer(&t))); e == 0 {
		t.Iflag &^= syscall.IGNBRK | syscall.BRKINT | syscall.PARMRK | syscall.ISTRIP | syscall.INLCR | syscall.IGNCR | syscall.ICRNL | syscall.IXON
		t.Oflag &^= syscall.OPOST
		t.Lflag &^= syscall.ECHO | syscall.ECHONL | syscall.ICANON | syscall.ISIG | syscall.IEXTEN
		t.Cflag &^= syscall.CSIZE | syscall.PARENB
		t.Cflag |= syscall.CS8 | syscall.CSTOPB | syscall.CLOCAL | syscall.CREAD
		syscall.Syscall(syscall.SYS_IOCTL, fd, syscall.TCSETS, uintptr(unsafe.Pointer(&t)))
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

func ListPorts() []portInfo { return nil }

func openFolder(dir string) { exec.Command("xdg-open", dir).Start() }

func setConsoleTitle(string) {}
