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
	if _, err := st.scanStores(); err != nil {
		t.Fatal(err)
	}
	atStartStoresRefused(t, st, "plans", "after the start and a rescan")
}

// A listed space's folder whose .git went after the scan saw it (gone or
// unmounted before the start): the start skips it and the store can't
// be opened from then on, as a rescan would find, so its history isn't
// read as empty and a write leaves no file there.
func TestAtStartGitGoneAfterScanUnopenable(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "4\n", true, "plans")
	writePage(t, st, "plans/p.md")
	plans := filepath.Join(st.Cfg.Data, "plans")
	if out, err := exec.Command("git", "init", "-q", plans).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	reposListedIn(t, st.Cfg.Data, "plans")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	if err := st.unopenableErr("plans"); err != nil {
		t.Fatalf("plans can't be opened before its .git went: %v", err)
	}
	p := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	if _, _, err := p.Read(context.Background(), "plans/p"); err != nil {
		t.Fatalf("Read before its .git went: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(plans, ".git")); err != nil {
		t.Fatal(err)
	}
	atStartStores(t, st)
	if _, err := os.Lstat(filepath.Join(plans, ".git")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the start made a repository in plans: %v", err)
	}
	atStartStoresRefused(t, st, "plans", "after the start, no rescan")
}

// atStartStoresRefused: a read and a write of the store key's page p.md
// on st are refused with why it can't be opened, and its folder holds
// p.md alone after them.
func atStartStoresRefused(t *testing.T, st *Store, key, when string) {
	t.Helper()
	p := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	if _, _, err := p.Read(context.Background(), key+"/p"); err == nil || !strings.Contains(err.Error(), "no repository") {
		t.Errorf("Read %s: %v, want why the store can't be opened", when, err)
	}
	for _, draft := range []bool{false, true} {
		_, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Write", Draft: draft, AsksNoRoom: true,
			Writes: []storage.Write{routedText(key+"/q.md", "x\n"), routedText(key+"/p.md", "y\n")}})
		if err == nil || !strings.Contains(err.Error(), "no repository") {
			t.Errorf("write %s, draft %v: %v, want why the store can't be opened", when, draft, err)
		}
	}
	es, err := os.ReadDir(filepath.Join(st.Cfg.Data, key))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		if e.Name() != ".git" {
			names = append(names, e.Name())
		}
	}
	if strings.Join(names, " ") != "p.md" {
		t.Errorf("%s's folder %s holds %v, want p.md alone", key, when, names)
	}
	if b, err := os.ReadFile(filepath.Join(st.Cfg.Data, key, "p.md")); err != nil || string(b) != "# P\n" {
		t.Errorf("%s/p.md %s: %q, %v", key, when, b, err)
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

// AtStart works in the spaces' repositories alone: one at the wiki's top
// (which the start refuses before: RootRepoError) keeps what it tracks and
// its excludes, and main's gets no exclude of .zone/, which lies in none,
// but the uploads' globs as they lie inside it.
func TestAtStartLeavesARootRepositoryAlone(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "4\n", true)
	gitIn(t, st, "init", "-q")
	writeRel(t, st, ".git/info/exclude", "*.tmp\n")
	gitIn(t, st, "add", "-f", ".zone/config")
	main := filepath.Join(st.Cfg.Data, "main")
	if out, err := exec.Command("git", "init", "-q", main).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	reposListedIn(t, st.Cfg.Data, "main")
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
