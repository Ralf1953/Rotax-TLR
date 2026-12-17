// Data folder helpers: download as ZIP and clear.
package core

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// DataDir returns the absolute path of the Data folder.
func (a *App) DataDir() string { return a.dataDir }

// DownloadZip bundles all files in the Data folder into one ZIP, flat (no
// subfolders), and returns it with a suggested file name.
func (a *App) DownloadZip() ([]byte, string, error) {
	a.logMu.Lock()
	if a.logW != nil {
		a.logW.Flush()
	}
	a.logMu.Unlock()

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	used := map[string]bool{}
	err := filepath.Walk(a.dataDir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		name := filepath.Base(path)
		if used[name] { // keep names unique without subfolders
			parent := filepath.Base(filepath.Dir(path))
			name = parent + "_" + filepath.Base(path)
			for i := 2; used[name]; i++ {
				name = fmt.Sprintf("%s_%d_%s", parent, i, filepath.Base(path))
			}
		}
		used[name] = true
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		hdr, err := zip.FileInfoHeader(info)
		if err != nil {
			return nil
		}
		hdr.Name = name
		hdr.Method = zip.Deflate
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			return err
		}
		_, err = io.Copy(w, f)
		return err
	})
	if err != nil {
		zw.Close()
		return nil, "", err
	}
	if err := zw.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "TLR-Win-Data.zip", nil
}

// ClearData deletes all recordings, protocols and generated PDFs; the Logs and
// Memory folders themselves are kept.
func (a *App) ClearData() error {
	a.StopLog()
	for _, dir := range []string{a.logDir, a.memDir} {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	return nil
}
