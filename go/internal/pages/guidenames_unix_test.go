//go:build unix

package pages

// The guides of a folder past an entry the store skips (guidenames.go):
// on git alone, as the SQLite store keeps no entry it can't read.

import (
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

// A pipe in the place of a page that can be no guide (broken.md, a
// wiki-guide below the top) is skipped: the folder's guides are still
// given, so a write there goes ahead. One by a guide's name (AGENTS.md or
// CLAUDE.md in any case, Wiki-Guide.md at the top), and a folder the store
// couldn't go into, could hide a guide: the guides couldn't be read.
func TestGuidesInPastASkippedEntry(t *testing.T) {
	storeOnDiskOnly(t, "pipes in the folder: the SQLite store keeps no entry it can't read")
	cn := testPages(t, map[string]string{"main/CLAUDE": "# Top\n", "main/a/CLAUDE": "# A\n", "main/b/AGENTS": "# B\n"})
	fifo := func(rel string) {
		t.Helper()
		if err := syscall.Mkfifo(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	fifo("broken.md")
	fifo("a/wiki-guide.md")
	fifo("a/notes.md")
	if got, err := cn.GuidesIn(""); err != nil || !slices.Equal(got, []string{"CLAUDE"}) {
		t.Errorf("the top past a pipe: %v, %v", got, err)
	}
	if got, err := cn.GuidesIn("a"); err != nil || !slices.Equal(got, []string{"a/CLAUDE"}) {
		t.Errorf("a past two pipes: %v, %v", got, err)
	}
	fifo("b/agents.md")
	if got, err := cn.GuidesIn("b"); err == nil {
		t.Errorf("a pipe by a guide's name: %v, no error", got)
	}
	fifo("Wiki-Guide.md")
	if got, err := cn.GuidesIn(""); err == nil {
		t.Errorf("a pipe by the wiki's guide's name: %v, no error", got)
	}
	locked := filepath.Join(cn.Cfg.Data, "c")
	if err := os.Mkdir(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if _, err := os.ReadDir(locked); err == nil {
		t.Skip("a folder without rights is read here (run without dac_override)")
	}
	if got, err := cn.GuidesIn("c"); err == nil {
		t.Errorf("a folder the store couldn't read: %v, no error", got)
	}
}
