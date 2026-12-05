// Package web holds the built dashboard. `make` builds web/ into dist before compiling.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Assets is the dashboard's files. It has no index.html when the dashboard wasn't built.
func Assets() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
