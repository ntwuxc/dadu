// Package webui embeds the built Vue frontend so both executables ship as a
// single binary with no external assets.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var embedded embed.FS

// FS returns the embedded frontend as a filesystem rooted at the dist
// directory (index.html at the root).
func FS() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
