// Package web carries the built web interface inside the binary.
package web

import (
	"embed"
	"io/fs"
)

// dist is produced by `npm run build` in this directory and is not checked
// in, so the Go code compiles only after the interface has been built.
//
//go:embed all:dist
var dist embed.FS

func Files() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
