// Package web embeds the built Svelte app (web/build).
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:build
var build embed.FS

// FS returns the built app, or nil if it has not been built.
func FS() fs.FS {
	sub, err := fs.Sub(build, "build")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return sub
}
