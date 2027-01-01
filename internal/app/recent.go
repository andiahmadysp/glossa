package app

import (
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/andiahmadysp/glossa/internal/importer"
)

// Downloads lists the newest EPUBs in the download folder, for the reader to pick from instead
// of typing a path. Only that folder is looked at, and only its top level.
func Downloads(limit int) []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	dir := filepath.Join(home, "Downloads")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil // no such folder, or no permission: typing the path still works
	}
	type found struct {
		path string
		at   time.Time
	}
	var all []found
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !isEPUB(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		if info.IsDir() && !importer.IsFolder(path) {
			continue
		}
		all = append(all, found{path, info.ModTime()})
	}
	slices.SortStableFunc(all, func(a, b found) int { return b.at.Compare(a.at) })
	var out []string
	for _, f := range all[:min(limit, len(all))] {
		out = append(out, f.path)
	}
	return out
}
