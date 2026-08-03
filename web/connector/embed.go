package connectorui

import (
	"embed"
	"fmt"
	"io/fs"
	"net/http"
)

//go:embed all:dist
var dist embed.FS

// FS returns an http.FileSystem serving embedded dist assets.
func FS() http.FileSystem {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(fmt.Sprintf("embedded connector UI dist directory unavailable: %v", err))
	}
	return http.FS(sub)
}
