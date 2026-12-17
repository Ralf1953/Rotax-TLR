//go:build windows

// Native Windows "Open file" dialog (comdlg32.GetOpenFileNameW).
package core

import (
	"runtime"
	"syscall"
	"unsafe"
)

var (
	comdlg32            = syscall.NewLazyDLL("comdlg32.dll")
	procGetOpenFileName = comdlg32.NewProc("GetOpenFileNameW")
)

type openFileNameW struct {
	lStructSize       uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

const (
	ofnFileMustExist = 0x00001000
	ofnPathMustExist = 0x00000800
	ofnHideReadOnly  = 0x00000004
	ofnExplorer      = 0x00080000
)

// pickFile shows a native Open dialog starting in initialDir, filtered to CSV.
// Returns "" when the user cancels.
func pickFile(initialDir string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// filter: "CSV logs\0*.CSV;*.csv\0All files\0*.*\0\0"
	filter := append(utf16z("CSV logs"), utf16z("*.CSV;*.csv")...)
	filter = append(filter, utf16z("All files")...)
	filter = append(filter, utf16z("*.*")...)
	filter = append(filter, 0)

	buf := make([]uint16, 2048)
	title, _ := syscall.UTF16PtrFromString("Open CSV log")
	var dir *uint16
	if initialDir != "" {
		dir, _ = syscall.UTF16PtrFromString(initialDir)
	}
	ofn := openFileNameW{
		lpstrFilter:     &filter[0],
		nFilterIndex:    1,
		lpstrFile:       &buf[0],
		nMaxFile:        uint32(len(buf)),
		lpstrInitialDir: dir,
		lpstrTitle:      title,
		flags:           ofnFileMustExist | ofnPathMustExist | ofnHideReadOnly | ofnExplorer,
	}
	ofn.lStructSize = uint32(unsafe.Sizeof(ofn))
	r, _, _ := procGetOpenFileName.Call(uintptr(unsafe.Pointer(&ofn)))
	if r == 0 {
		return "", nil // canceled or closed
	}
	return syscall.UTF16ToString(buf), nil
}

// utf16z encodes s as UTF-16 terminated by a single NUL.
func utf16z(s string) []uint16 {
	u, _ := syscall.UTF16FromString(s)
	return u // UTF16FromString already appends a terminating 0
}
