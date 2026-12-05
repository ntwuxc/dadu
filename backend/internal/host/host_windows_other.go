//go:build windows && !386

package host

import "fmt"

// Run is a placeholder for unsupported Windows architectures. dadu targets
// Windows 7 32-bit (GOARCH=386); the 64-bit shell is out of scope for v1.
func Run(opts Options) int {
	fmt.Printf("dadu shell supports windows/386 only; cannot open %s\n", opts.URL)
	return 1
}
