//go:build unix

package spaces

import (
	"os"
	"path"
	"path/filepath"
	"syscall"
	"testing"
	"zonewiki/internal/modetest"
)

// spacesS3Skips: the two entries a page listing skips in a folder, each
// planting one at rel (a page's path) in wk: a pipe where the page's
// file would be (no file; as root too), and a folder holding the page
// that can't be listed (where modes hold, modetest.FolderModeHolds).
var spacesS3Skips = map[string]func(t *testing.T, wk *spacesTestWiki, rel string){
	"pipe": func(t *testing.T, wk *spacesTestWiki, rel string) {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(p, 0o644); err != nil {
			t.Fatal(err)
		}
	},
	"locked folder": func(t *testing.T, wk *spacesTestWiki, rel string) {
		if !modetest.FolderModeHolds(t) {
			t.Skip("this process lists a folder past its mode")
		}
		spacesPutFile(t, wk, rel, []byte("# Locked\n"))
		spacesS3Lock(t, wk, path.Dir(rel))
	},
}

// spacesS3Lock makes the folder rel unreadable until the test ends.
func spacesS3Lock(t *testing.T, wk *spacesTestWiki, rel string) {
	dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
}

// spacesS3Each runs test once for each kind of skipped entry.
func spacesS3Each(t *testing.T, test func(t *testing.T, skip func(t *testing.T, wk *spacesTestWiki, rel string))) {
	for kind, skip := range spacesS3Skips {
		t.Run(kind, func(t *testing.T) { test(t, skip) })
	}
}
