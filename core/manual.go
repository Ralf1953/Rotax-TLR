// User manual: embedded PDFs with optional file override next to the program.
package core

import (
	_ "embed"
	"os"
	"path/filepath"
)

//go:embed manual_de.pdf
var manualDE []byte

//go:embed manual_en.pdf
var manualEN []byte

// Manual returns the manual PDF for a language and its file name. A file
// manual_<code>.pdf next to the program overrides the embedded default.
func (a *App) Manual(code string) ([]byte, string) {
	code = langCode(code)
	name := "manual_" + code + ".pdf"
	if b, err := os.ReadFile(filepath.Join(a.baseDir, name)); err == nil {
		return b, name
	}
	if code == "de" {
		return manualDE, name
	}
	return manualEN, name
}
