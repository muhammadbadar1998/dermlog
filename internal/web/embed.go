package web

import (
	"embed"
	"io/fs"
	"os"
)

//go:embed all:static
var embeddedStatic embed.FS

// Assets returns the frontend filesystem. If webDir is non-empty, files are
// served directly from disk to allow live editing without rebuilding.
func Assets(webDir string) (fs.FS, error) {
	if webDir != "" {
		return os.DirFS(webDir), nil
	}
	return fs.Sub(embeddedStatic, "static")
}
