// Local web server (127.0.0.1 only) for the user interface; the UI files are embedded.
package core

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
)

//go:embed web
var webFiles embed.FS

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var te *TCUError
	if errors.As(err, &te) {
		writeJSON(w, 409, map[string]any{"error": te.Msg})
		return
	}
	writeJSON(w, 500, map[string]any{"error": err.Error()})
}

func readBody(r *http.Request, v any) error {
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || len(b) == 0 {
		return err
	}
	if err := json.Unmarshal(b, v); err != nil {
		return &TCUError{"Invalid input: " + err.Error()}
	}
	return nil
}

// Serve starts the HTTP server on the first free port from 8914 and returns its URL.
func Serve(a *App, quit chan struct{}) (string, error) {
	mux := http.NewServeMux()
	get := func(path string, f func() (any, error)) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			v, err := f()
			if err != nil {
				writeErr(w, err)
				return
			}
			writeJSON(w, 200, v)
		})
	}
	post := func(path string, f func(r *http.Request) (any, error)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			v, err := f(r)
			if err != nil {
				writeErr(w, err)
				return
			}
			writeJSON(w, 200, v)
		})
	}
	ok := map[string]any{"ok": true}

	get("/api/status", func() (any, error) { return a.Status(), nil })
	get("/api/ports", func() (any, error) {
		p := ListPorts()
		if p == nil {
			p = []portInfo{}
		}
		return map[string]any{"ports": p, "last": a.cfg["port"]}, nil
	})
	get("/api/monitor", func() (any, error) { return a.MonitorState(), nil })
	get("/api/job", func() (any, error) { return map[string]any{"job": a.JobState()}, nil })
	get("/api/memory", func() (any, error) { return a.MemoryView(), nil })
	get("/api/calibration", func() (any, error) { return a.ReadCalibration() })
	get("/api/setup", func() (any, error) { return a.ReadSetup() })
	get("/api/throttle/ad", func() (any, error) { return a.ThrottleAD() })
	mux.HandleFunc("GET /api/memory/pdf", func(w http.ResponseWriter, r *http.Request) {
		pdf, name, err := a.MemoryPDF()
		if err != nil {
			writeErr(w, err)
			return
		}
		disp := "inline"
		if r.URL.Query().Get("dl") != "" {
			disp = "attachment"
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, name))
		w.Write(pdf)
	})
	get("/api/logs", func() (any, error) { return map[string]any{"logs": a.ListLogs()}, nil })
	get("/api/logs/browse", func() (any, error) { return a.BrowseLogFile() })
	mux.HandleFunc("GET /api/logs/pdf", func(w http.ResponseWriter, r *http.Request) {
		var pdf []byte
		var name string
		var err error
		if p := r.URL.Query().Get("path"); p != "" {
			pdf, name, err = a.LogChartPDFPath(p)
		} else {
			pdf, name, err = a.LogChartPDF(r.URL.Query().Get("name"))
		}
		if err != nil {
			writeErr(w, err)
			return
		}
		disp := "inline"
		if r.URL.Query().Get("dl") != "" {
			disp = "attachment"
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, name))
		w.Write(pdf)
	})
	mux.HandleFunc("POST /api/logs/pdf", func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		name := r.Header.Get("X-Filename")
		if name == "" {
			name = "log.csv"
		}
		pdf, out, err := a.chartPDF(name, data)
		if err != nil {
			writeErr(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="%s"`, out))
		w.Write(pdf)
	})

	post("/api/connect", func(r *http.Request) (any, error) {
		var b struct{ Port string }
		if err := readBody(r, &b); err != nil {
			return nil, err
		}
		return a.Connect(b.Port)
	})
	post("/api/scan", func(*http.Request) (any, error) { return a.Scan() })
	post("/api/disconnect", func(*http.Request) (any, error) { a.Disconnect(); return ok, nil })
	post("/api/data/clear", func(*http.Request) (any, error) { return ok, a.ClearData() })
	get("/api/lang/list", func() (any, error) { return a.LangList(), nil })
	post("/api/lang/set", func(r *http.Request) (any, error) {
		var b struct{ Code string }
		if err := readBody(r, &b); err != nil {
			return nil, err
		}
		a.SetLang(b.Code)
		return ok, nil
	})
	mux.HandleFunc("GET /api/lang", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(a.LangBytes(r.URL.Query().Get("code")))
	})
	mux.HandleFunc("GET /api/download", func(w http.ResponseWriter, r *http.Request) {
		data, name, err := a.DownloadZip()
		if err != nil {
			writeErr(w, err)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
		w.Write(data)
	})
	mux.HandleFunc("GET /api/manual", func(w http.ResponseWriter, r *http.Request) {
		pdf, name := a.Manual(r.URL.Query().Get("lang"))
		disp := "inline"
		if r.URL.Query().Get("dl") != "" {
			disp = "attachment"
		}
		w.Header().Set("Content-Type", "application/pdf")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`%s; filename="%s"`, disp, name))
		w.Write(pdf)
	})
	post("/api/monitor/start", func(*http.Request) (any, error) { return ok, a.StartMonitor() })
	post("/api/monitor/stop", func(*http.Request) (any, error) { a.StopMonitor(); return ok, nil })
	post("/api/log/start", func(*http.Request) (any, error) {
		n, err := a.StartLog()
		return map[string]any{"ok": true, "name": n}, err
	})
	post("/api/log/stop", func(*http.Request) (any, error) { a.StopLog(); return ok, nil })
	post("/api/memory/read", func(*http.Request) (any, error) {
		j, err := a.ReadMemory()
		return map[string]any{"job": j}, err
	})
	post("/api/calibration", func(r *http.Request) (any, error) {
		var b struct{ Values map[string]int }
		if err := readBody(r, &b); err != nil {
			return nil, err
		}
		j, err := a.TransmitCalibration(b.Values)
		return map[string]any{"job": j}, err
	})
	post("/api/setup", func(r *http.Request) (any, error) {
		var b struct {
			Engine, Hours, Minutes int
			Clear                  bool
		}
		if err := readBody(r, &b); err != nil {
			return nil, err
		}
		j, err := a.TransmitSetup(b.Engine, b.Hours, b.Minutes, b.Clear)
		return map[string]any{"job": j}, err
	})
	post("/api/throttle/save", func(r *http.Request) (any, error) {
		var b struct{ Idle, Full int }
		if err := readBody(r, &b); err != nil {
			return nil, err
		}
		return a.ThrottleSave(b.Idle, b.Full)
	})
	post("/api/open_folder", func(*http.Request) (any, error) { openFolder(a.dataDir); return ok, nil })
	post("/api/quit", func(*http.Request) (any, error) {
		go func() { a.Disconnect(); close(quit) }()
		return ok, nil
	})

	sub, _ := fs.Sub(webFiles, "web")
	static := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		static.ServeHTTP(w, r)
	})

	var ln net.Listener
	var err error
	for p := 8914; p < 8934; p++ {
		if ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", p)); err == nil {
			break
		}
	}
	if ln == nil {
		return "", fmt.Errorf("no free port found for the user interface")
	}
	go http.Serve(ln, mux)
	return fmt.Sprintf("http://%s/", ln.Addr().String()), nil
}
