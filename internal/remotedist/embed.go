// Package remotedist embeds the built standalone remote-web console (vite build --config vite.remote.config.ts → dist/).
package remotedist

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS is the remote-web console's static files, index.html at the root.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}
