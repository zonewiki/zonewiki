package content

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
)

// cutTempsOld: rel's file in the wiki made older than a start an hour ago,
// as a write a kill cut off before that start left it.
func cutTempsOld(t *testing.T, cn *Content, rel string) {
	t.Helper()
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), old, old); err != nil {
		t.Fatal(err)
	}
}

// A packs' folder that can't be read, and a cut pack that can't be taken
// away (its folder not writable), are said in the log; the pack stays.
func TestAStartLogsCutPacksItCantTake(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("root reads and writes any folder")
	}
	cn := importOpContent(t)
	rel := "main/.git/objects/pack/tmp_pack_stuck" // main's repository: none at the top
	putFile(t, cn, rel, []byte("half"))
	cutTempsOld(t, cn, rel)
	packs := filepath.Join(cn.Cfg.Data, "main", ".git", "objects", "pack")
	for mode, want := range map[os.FileMode]string{0o555: "can't take away " + filepath.Join(packs, "tmp_pack_stuck"), 0: "can't read " + packs} {
		if err := os.Chmod(packs, mode); err != nil {
			t.Fatal(err)
		}
		logged := stderrOf(t, func() { cn.SweepAtStart(time.Now().Add(-time.Hour)) })
		if err := os.Chmod(packs, 0o755); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(logged, want) {
			t.Errorf("mode %o: the log says %q, want %q", mode, logged, want)
		}
		if !pagefiles.Exists(filepath.Join(packs, "tmp_pack_stuck")) {
			t.Errorf("mode %o: the pack taken away", mode)
		}
	}
}

func TestSweepAtStartClearsTheAsides(t *testing.T) {
	cn := importOpContent(t)
	aside := filepath.Join(cn.Cfg.Data, ".zone", "aside")
	putFile(t, cn, ".zone/aside/x1/0", []byte("a private file"))
	putFile(t, cn, ".zone/keep", []byte("k"))
	cn.SweepAtStart(time.Now())
	if _, err := os.Lstat(aside); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(".zone/aside after a start: %v", err)
	}
	if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, ".zone", "keep")) {
		t.Error("the start took away .zone/keep")
	}
	putFile(t, cn, ".zone/aside/kept-7/0", []byte("an old file's only copy"))
	for range 2 {
		logged := stderrOf(t, func() { cn.SweepAtStart(time.Now()) })
		if b, err := os.ReadFile(filepath.Join(aside, "kept-7", "0")); err != nil || string(b) != "an old file's only copy" {
			t.Errorf("a kept aside after a start: %q, %v", b, err)
		}
		if want := filepath.Join(aside, "kept-7") + " holds old files a failed write couldn't put back"; !strings.Contains(logged, want) {
			t.Errorf("the log says %q, want %q", logged, want)
		}
	}
	if !modetest.FolderModeHolds(t) {
		t.Skip("root reads and writes any folder")
	}
	putFile(t, cn, ".zone/aside/x2/0", []byte("a private file"))
	putFile(t, cn, "main/notes/.n.md.tmp-3", []byte("cut"))
	cutTempsOld(t, cn, "main/notes/.n.md.tmp-3")
	stuck := filepath.Join(aside, "x2")
	if err := os.Chmod(stuck, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(stuck, 0o755) })
	logged := stderrOf(t, func() { cn.SweepAtStart(time.Now()) })
	if want := "can't take away " + stuck; !strings.Contains(logged, want) {
		t.Errorf("the log says %q, want %q", logged, want)
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, "main", "notes", ".n.md.tmp-3")) {
		t.Error("the start stopped at the aside it couldn't clear: a temp file left")
	}
}
