//go:build linux

package core

// pickFile is only implemented on Windows; the Linux build is for testing.
func pickFile(initialDir string) (string, error) {
	return "", tcuErr("The file dialog is only available on Windows.")
}
