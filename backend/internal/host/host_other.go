//go:build !windows && !linux

package host

import "fmt"

// Run is a stub for platforms without a native shell (e.g. macOS, or
// windows/amd64 handled separately). The server packages remain buildable and
// testable everywhere; use -headless to open the UI in a browser.
func Run(opts Options) int {
	fmt.Printf("dadu shell is unavailable on this platform; run with -headless and open %s in a browser\n", opts.URL)
	return 1
}
