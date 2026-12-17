// Exported wrappers for the platform hooks that the main package needs.
package core

// SetConsoleTitle sets the console window title (Windows only; no-op elsewhere).
func SetConsoleTitle(s string) { setConsoleTitle(s) }
