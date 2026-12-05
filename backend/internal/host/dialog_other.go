//go:build !linux && !(windows && 386)

package host

import "log"

// ShowError keeps unsupported platforms buildable. The primary targets expose
// their native dialogs from dialog_windows.go and host_linux.go.
func ShowError(title, message string) {
	log.Printf("%s: %s", title, message)
}
