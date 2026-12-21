package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// atStartStores: the git store's AtStart (storage.Upkeep's) run on st,
// which must not fail.
func atStartStores(t *testing.T, st *Store) {
	t.Helper()
	up, ok := storage.UpkeepOf(st.Side())
	if !ok {
		t.Fatal("the git store has no Upkeep")
	}
	if _, err := up.AtStart(context.Background()); err != nil {
		t.Fatalf("AtStart: %v", err)
	}
}

// A listed space's folder without .git on a wiki kept in a repository
// per space (F3): the start finds no repository and makes none, so its
// files are neither committed nor served, at this start or after a
// rescan; the start goes on (P7 a: an unopenable key, not a refusal).
func TestAtStartListedFolderWithoutGitNotInitialised(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "4\n", true, "plans")
	writePage(t, st, "plans/p.md")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	atStartStores(t, st)
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans", ".git")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the start made a repository in plans: %v", err)
	}
	if err := st.scanStores(); err != nil {
		t.Fatal(err)
	}
	p := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	if _, _, err := p.Read(context.Background(), "plans/p"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Read after the start and a rescan: %v, want why the store can't be opened", err)
	}
}

// A wiki kept whole still gets its repository at its first start, its
// files as the first commit: only SpaceStores' scanned keys are found or
// skipped.
func TestAtStartOneStoreStillInits(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "3\n", true)
	writePage(t, st, "p.md")
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	atStartStores(t, st)
	if got := gitIn(t, st, "ls-files", "--", "p.md"); got != "p.md" {
		t.Errorf("p.md not in the first commit: %q", got)
	}
}

// With no store "" (a repository per space), the steps for the
// repository holding .zone/ run nowhere: a repository at the wiki's top
// keeps what it tracks there and its excludes, and main's repository
// gets no exclude of .zone/ but the uploads' globs as they lie inside it.
func TestAtStartNoStateStepsWithoutRootStore(t *testing.T) {
	st := trackedStateStore(t)
	writeRel(t, st, FormatFileName, "4\n")
	main := filepath.Join(st.Cfg.Data, "main")
	if out, err := exec.Command("git", "init", "-q", main).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	exclude := filepath.Join(st.Cfg.Data, ".git", "info", "exclude")
	before := fileState(t, exclude)
	tracked := gitIn(t, st, "ls-files", "--", ".zone/")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	atStartStores(t, st)
	if got := gitIn(t, st, "ls-files", "--", ".zone/"); got != tracked || got == "" {
		t.Errorf("the top's repository tracks %q in .zone/, want %q as before", got, tracked)
	}
	if after := fileState(t, exclude); after != before {
		t.Errorf("the top's exclude changed: %q, was %q", after, before)
	}
	if b, _ := os.ReadFile(filepath.Join(main, ".git", "info", "exclude")); strings.Contains(string(b), ".zone") {
		t.Errorf("main excludes .zone/:\n%s", b)
	}
	b, err := os.ReadFile(filepath.Join(main, ".git", "info", "attributes"))
	if want := "_assets/** -delta\n_tasks/files/*/_assets/** -delta\n"; err != nil || string(b) != want {
		t.Errorf("main's attributes: %q, %v; want %q", b, err, want)
	}
}
