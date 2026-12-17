// User-interface language: embedded dictionaries with optional file override
// (an editable lang/ folder next to the program).
package core

import (
	"embed"
	"os"
	"path/filepath"
	"strings"
)

//go:embed lang
var langFiles embed.FS

func langCode(code string) string {
	if code == "de" {
		return "de"
	}
	return "en"
}

// LangBytes returns the raw JSON dictionary for a language. A file
// lang/<code>.json next to the program overrides the embedded default.
func (a *App) LangBytes(code string) []byte {
	code = langCode(code)
	if b, err := os.ReadFile(filepath.Join(a.baseDir, "lang", code+".json")); err == nil {
		return b
	}
	b, _ := langFiles.ReadFile("lang/" + code + ".json")
	return b
}

// LangCurrent returns the configured interface language (default "en").
func (a *App) LangCurrent() string { return langCode(a.cfg["language"]) }

// LangList reports the available languages and the current one.
func (a *App) LangList() map[string]any {
	return map[string]any{"current": a.LangCurrent(), "available": []string{"en", "de"}}
}

// SetLang stores the interface language in the ini file.
func (a *App) SetLang(code string) {
	code = langCode(code)
	a.cfg["language"] = code
	a.setINI("language", code)
}

// setINI updates or appends "key = value" in the ini file, keeping other lines.
func (a *App) setINI(key, value string) {
	b, err := os.ReadFile(a.iniPath)
	if err != nil {
		return
	}
	lines := strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	found := false
	for i, ln := range lines {
		t := strings.TrimSpace(ln)
		if t == "" || t[0] == ';' || t[0] == '#' || t[0] == '[' {
			continue
		}
		if k, _, ok := strings.Cut(t, "="); ok && strings.TrimSpace(strings.ToLower(k)) == key {
			lines[i] = key + " = " + value
			found = true
			break
		}
	}
	if !found {
		lines = append(lines, key+" = "+value)
	}
	os.WriteFile(a.iniPath, []byte(strings.Join(lines, "\r\n")), 0o644)
}
