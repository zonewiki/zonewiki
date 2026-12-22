package access

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
)

// placeRemovalOps: opsAccess whose garden folder, filled by hand, is a
// listed store of its own (storetest.GitOn's also key).
func placeRemovalOps(t *testing.T) *Access {
	t.Helper()
	ac := opsAccess(t)
	storetest.GitOn(t, ac.Store, "garden")
	return ac
}

// placeRemovalLinkedUser: alice's folder made a link to a folder outside
// the wiki holding notes/x.md and notes/_assets/y.png; that folder.
func placeRemovalLinkedUser(t *testing.T, ac *Access) string {
	t.Helper()
	outside := t.TempDir()
	for _, rel := range []string{"notes/x.md", "notes/_assets/y.png"} {
		p := filepath.Join(outside, filepath.FromSlash(rel))
		mustDo(t, os.MkdirAll(filepath.Dir(p), 0o755))
		mustDo(t, os.WriteFile(p, []byte("theirs"), 0o644))
	}
	storetest.GitOn(t, ac.Store, "~/alice/home") // alice's store, listed
	mustDo(t, os.Symlink(filepath.Join(outside, "notes"), filepath.Join(ac.Cfg.Data, "~/alice/home/notes")))
	return outside
}

// A place's folder reached through a link on the way is never read
// through: the removal refuses and deletes nothing of what the link
// reaches; FolderHolds and UploadFiles hold it something, naming no file
// out there, only the folder they couldn't read.
func TestAPlaceFolderBehindALinkIsNeitherListedNorRemoved(t *testing.T) {
	accessOnDiskOnly(t, "a folder behind a link only a disk has")
	t.Parallel()
	ac := placeRemovalOps(t)
	outside := placeRemovalLinkedUser(t, ac)
	if err := ac.RemovePlaceFolder(AsUser("alice"), "~/alice/home/notes", "Remove", false); err == nil {
		t.Error("a folder behind a link was removed")
	}
	for _, rel := range []string{"notes/x.md", "notes/_assets/y.png"} {
		if !pagefiles.Exists(filepath.Join(outside, filepath.FromSlash(rel))) {
			t.Errorf("%s, behind the link, is gone", rel)
		}
	}
	_, holds, others := ac.FolderHolds("~/alice/home/notes")
	if !holds || slices.ContainsFunc(others, func(o string) bool { return strings.HasSuffix(o, ".md") }) {
		t.Errorf("FolderHolds behind a link: %v, others %q", holds, others)
	}
	if files := ac.UploadFiles("~/alice/home/notes"); slices.ContainsFunc(files, func(o string) bool { return strings.HasSuffix(o, ".png") }) {
		t.Errorf("UploadFiles behind a link: %q", files)
	}
}

// A place's folder that can't be looked at is an error, never "no folder,
// done" (F9 of the B6.2 design): its end doesn't go on as if it were gone.
func TestRemovePlaceFolderRefusesAFolderItCantLookAt(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be looked at (chmod) only a disk has")
	t.Parallel()
	ac := placeRemovalOps(t)
	garden := filepath.Join(ac.Cfg.Data, "garden")
	mustDo(t, os.Chmod(garden, 0o600))
	t.Cleanup(func() { _ = os.Chmod(garden, 0o755) })
	if _, err := os.Lstat(filepath.Join(garden, "beds.md")); err == nil {
		t.Skip("the process looks where it may not (root): drop DAC_OVERRIDE and DAC_READ_SEARCH")
	}
	if err := ac.RemovePlaceFolder(AsUser("alice"), "garden", "Remove", true); err == nil {
		t.Error("a folder it can't look at: nil")
	}
	mustDo(t, os.Chmod(garden, 0o755))
	if !pagefiles.Exists(filepath.Join(garden, "beds.md")) {
		t.Error("beds.md is gone")
	}
}

// A place no store keeps, or that can't be looked at, is never "nothing to
// delete": the removal refuses, the log says why, and what lies there
// stays. A place where nothing lies has nothing to delete.
func TestRemovePlaceFolderRefusesWhatNoStoreKeeps(t *testing.T) {
	ac := placeOnDiskAccess(t)
	refused := func(folder, why string) {
		t.Helper()
		var err error
		log := stderrOf(t, func() { err = ac.RemovePlaceFolder(AsUser("alice"), folder, "Remove", false) })
		if err == nil || err.Error() != msgPlaceFolderUnread.With(folder).String() {
			t.Errorf("%s: %v, want it refused as unread", folder, err)
		}
		if !strings.Contains(log, "what is in "+folder+" couldn't all be read") || !strings.Contains(log, why) {
			t.Errorf("%s: the log doesn't say why: %q", folder, log)
		}
	}
	for _, at := range []string{"", "~/alice/"} {
		for _, name := range []string{"full", "empty", "plain", "link"} {
			refused(at+name, filepath.Join(ac.Cfg.Data, filepath.FromSlash(at+name))+" lies there, which no store keeps")
			if _, err := os.Lstat(filepath.Join(ac.Cfg.Data, filepath.FromSlash(at+name))); err != nil {
				t.Errorf("%s%s is gone: %v", at, name, err)
			}
		}
		if !pagefiles.Exists(filepath.Join(ac.Cfg.Data, filepath.FromSlash(at+"full/page.md"))) {
			t.Errorf("%sfull's page is gone", at)
		}
		if err := ac.RemovePlaceFolder(AsUser("alice"), at+"loft", "Remove", false); err != nil {
			t.Errorf("%sloft, where nothing lies: %v", at, err)
		}
		if _, err := os.Lstat(filepath.Join(ac.Cfg.Data, "garden")); err == nil {
			continue // a disk that ignores case: Garden is garden
		}
		if err := ac.RemovePlaceFolder(AsUser("alice"), at+"garden", "Remove", false); err != nil {
			t.Errorf("%sgarden, beside Garden alone: %v", at, err)
		}
	}
	if modetest.FolderModeHolds(t) {
		alice := filepath.Join(ac.Cfg.Data, "~", "alice")
		mustDo(t, os.Chmod(alice, 0o600))
		refused("~/alice/loft", "permission denied")
		mustDo(t, os.Chmod(alice, 0o755))
	}
}

// What a removal rests on is each entry as the store listed it (its
// stamp): one changed between the listing and the landing refuses the
// whole removal (storage.ErrChanged), nothing deleted.
func TestAPlaceFolderRemovalRestsOnWhatItListed(t *testing.T) {
	t.Parallel()
	ac := placeRemovalOps(t)
	putTestFile(t, ac, "garden/notes.txt", "one")
	l, err := ac.placeRemoval(AsUser("alice"), "garden", "Remove", true)
	if err != nil || len(l.Writes) != 2 {
		t.Fatalf("the removal: %+v, %v", l, err)
	}
	putTestFile(t, ac, "garden/notes.txt", "two, longer")
	if _, err := ac.Land(l); !errors.Is(err, storage.ErrChanged) {
		t.Errorf("a file changed meanwhile: %v; want ErrChanged", err)
	}
	for _, rel := range []string{"beds.md", "notes.txt"} {
		if err := accessStat(ac, "garden/"+rel); err != nil {
			t.Errorf("%s is gone: %v", rel, err)
		}
	}
}

// A place's folder goes in one commit with what no rule names a file (a
// hand file in a "_" or "." folder) and a link (taken away alone, what it
// leads to kept), its task folder and kept uploads left, nothing left in
// .zone/aside; an inner repository's .git, which no landing names, makes
// the store say it didn't see all: refused, nothing deleted.
func TestRemovePlaceFolderTakesHandFilesInOneCommit(t *testing.T) {
	accessOnDiskOnly(t, "hand files committed by git add, a link and an inner .git only a disk has")
	t.Parallel()
	ac := movedGitOpsAccess(t)
	target := filepath.Join(t.TempDir(), "kept.txt")
	mustDo(t, os.WriteFile(target, []byte("kept"), 0o644))
	for _, rel := range []string{"garden/_x/hand.pdf", "garden/.x/y", "garden/_assets/a.png", "garden/_tasks/tasks.json"} {
		putTestFile(t, ac, rel, "f")
	}
	mustDo(t, os.Symlink(target, filepath.Join(ac.Cfg.Data, "garden/link")))
	if r := storetest.GitIn(t, ac.Store, "garden", "add", "-A"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := storetest.GitIn(t, ac.Store, "garden", "commit", "-q", "-m", "files"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if err := ac.RemovePlaceFolder(AsUser("alice"), "garden", "Remove", true); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]bool{"beds.md": false, "_x/hand.pdf": false, ".x/y": false, "link": false, "_assets/a.png": true, "_tasks/tasks.json": true} {
		if _, err := os.Lstat(filepath.Join(ac.Cfg.Data, "garden", rel)); (err == nil) != want {
			t.Errorf("%s there: %v, want %v", rel, err == nil, want)
		}
	}
	if !pagefiles.Exists(target) {
		t.Error("the link's target is gone")
	}
	if r := storetest.GitIn(t, ac.Store, "garden", "status", "--porcelain"); r.Code != 0 || r.Stdout != "" {
		t.Errorf("not all committed: %q %s", r.Stdout, r.Stderr)
	}
	if asides, _ := os.ReadDir(filepath.Join(ac.Cfg.Data, ".zone", "aside")); len(asides) != 0 {
		t.Errorf(".zone/aside holds %d", len(asides))
	}
	putTestFile(t, ac, "garden/inner/.git/HEAD", "ref")
	putTestFile(t, ac, "garden/page.md", "# Page\n")
	if err := ac.RemovePlaceFolder(AsUser("alice"), "garden", "Remove", true); err == nil {
		t.Error("a folder with an inner repository: removed")
	}
	if !pagefiles.Exists(filepath.Join(ac.Cfg.Data, "garden/page.md")) {
		t.Error("page.md is gone")
	}
}

// placeRemovalUnderFault: the wiki in dir opened as a start opens it, and
// its garden's folder removed; the removal's error said on stdout, and a
// test failure where it says anything was deleted.
func placeRemovalUnderFault(t *testing.T, dir string) {
	st, err := store.NewIn(dir, nil, "", func(store.Commit) {}, func() {}, func(old, s *people.Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	storetest.GitOn(t, st)
	ac := NewAccess(st, func([]string) error { return nil }, func([]taskfiles.Moved) ([]storage.Write, []storage.Expect, error) { return nil, nil, nil })
	err = ac.RemovePlaceFolder(AsUser("alice"), "garden", "Remove", true)
	if err == nil || pagefiles.WrittenAnyway(err) || !strings.HasPrefix(err.Error(), "Nothing was deleted") {
		t.Errorf("the removal stopped part way: %v", err)
	}
}
