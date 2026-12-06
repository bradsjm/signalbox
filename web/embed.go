// Package web embeds the built web UI so the gateway binary serves it.
package web

import (
	"embed"
	"io/fs"
)

// files holds the web build output. Only dist/.gitkeep exists before the
// first web build, which keeps the embed pattern valid without a build.
//
//go:embed all:dist
var files embed.FS

// UI returns the built app, the contents of dist/app, as a file system.
// It panics on an invalid path, which cannot happen for this constant.
func UI() fs.FS {
	// app holds the dist/app sub tree; err reports an invalid path.
	app, err := fs.Sub(files, "dist/app")
	if err != nil {
		panic(err)
	}
	return app
}
