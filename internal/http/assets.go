package webhttp

import (
	"embed"
	"io/fs"
)

//go:embed webdist
var embeddedWebAssets embed.FS

func defaultAssets() fs.FS {
	sub, err := fs.Sub(embeddedWebAssets, "webdist")
	if err != nil {
		panic(err)
	}
	return sub
}
