package connectorui

import (
	"embed"
	"io/fs"
	"net/http"
	"os"
)

//go:embed all:dist
var dist embed.FS

// FS returns an http.FileSystem serving embedded dist assets.
func FS() http.FileSystem {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return http.Dir("web/connector/dist")
	}
	return http.FS(sub)
}

type osDirFS string

func (dir osDirFS) Open(name string) (fs.File, error) {
	return os.Open(string(dir))
}
