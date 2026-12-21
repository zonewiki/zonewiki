//go:build sqlitestore

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/store"
)

// The SQLite build's commands don't use a git wiki's folder, as its start
// doesn't (OtherStoreError): user add on a never-named git wiki (format 4)
// whose main space's history has alice's commit is refused, no wiki.db made and no admin
// written (it would read the empty database made on the spot as "no
// users", where the git build refuses for alice's commit).
func TestTheSQLiteCommandsRefuseAGitWikisFolder(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	main := filepath.Join(dir, "main")
	if err := os.MkdirAll(main, 0o777); err != nil || os.MkdirAll(filepath.Join(dir, ".zone"), 0o777) != nil ||
		os.WriteFile(filepath.Join(dir, filepath.FromSlash(store.FormatFileName)), []byte("4\n"), 0o666) != nil ||
		os.WriteFile(filepath.Join(main, "p.md"), []byte("# P\n"), 0o666) != nil {
		t.Fatal("the wiki's folder")
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "p.md"}, {"-c", "user.name=alice", "-c", "user.email=alice@zone", "commit", "-q", "-m", "p"}} {
		if out, err := exec.Command("git", append([]string{"-C", main}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v %s", args, err, out)
		}
	}
	store.UseStore(sqliteOpener)
	t.Cleanup(func() { store.UseStore(nil) })
	code, errs := otherStoreCommand(t, dir, "user", "add", "bob")
	if code == 0 || !strings.Contains(errs, "the SQLite store doesn't open") {
		t.Errorf("user add: exit %d, %q; want refused", code, errs)
	}
	for _, name := range []string{"wiki.db", ".zone/config"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			t.Errorf("%s written in a git wiki's folder", name)
		}
	}
}
