//go:build windows || (linux && !android)

// TLR-Win desktop entry point. Replica of the communication program TLR 4.6
// for the Rotax 914 TCU. Copyright (c) R. Kleinjung.
//
// Single executable: start TLR-Win.exe from any folder. Data (CSV files, protocols,
// PDF) is stored in the "Data" folder next to the exe; if that folder is not
// writable, in %LOCALAPPDATA%\TLR-Win.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"time"

	"tlrwin/core"
)

func openWindow(url string) {
	if runtime.GOOS == "windows" {
		var cands []string
		for _, env := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			if d := os.Getenv(env); d != "" {
				cands = append(cands,
					filepath.Join(d, `Microsoft\Edge\Application\msedge.exe`),
					filepath.Join(d, `Google\Chrome\Application\chrome.exe`))
			}
		}
		for _, exe := range cands {
			if _, err := os.Stat(exe); err == nil {
				if exec.Command(exe, "--app="+url, "--window-size=1400,900").Start() == nil {
					return
				}
			}
		}
		exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
		return
	}
	exec.Command("xdg-open", url).Start()
}

func main() {
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	base := filepath.Dir(exe)
	if d := os.Getenv("TLRWIN_BASE"); d != "" { // for testing
		base = d
	}
	app := core.NewApp(base)
	quit := make(chan struct{})
	url, err := core.Serve(app, quit)
	if err != nil {
		fmt.Println("ERROR:", err)
		time.Sleep(10 * time.Second)
		os.Exit(1)
	}
	core.SetConsoleTitle("TLR-Win - Copyright (c) R. Kleinjung")
	fmt.Println("TLR-Win V4.6   Copyright (c) R. Kleinjung")
	fmt.Println("Running:", url)
	fmt.Println("Data folder:", app.DataDir())
	fmt.Println("Keep this window open. Quit with QUIT in the program or by closing this window.")
	noBrowser := false
	for _, a := range os.Args[1:] {
		if a == "--no-browser" {
			noBrowser = true
		}
	}
	if !noBrowser {
		go func() { time.Sleep(300 * time.Millisecond); openWindow(url) }()
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	select {
	case <-quit:
		time.Sleep(300 * time.Millisecond)
	case <-sig:
		app.Disconnect()
	}
	fmt.Println("TLR-Win terminated.")
}
