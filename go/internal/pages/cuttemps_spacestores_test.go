package pages

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// cutTempsSpaceGit: git run in the store key's repository of pg (its
// folder in the wiki's), as a person on the host would.
func cutTempsSpaceGit(t *testing.T, pg *Pages, key string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", filepath.Join(pg.Cfg.Data, key), "-c", "user.name=t", "-c", "user.email=t@example.org"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v in %s: %v: %s", args, key, err, out)
	}
}

// cutTempsSpaceThere: whether the wiki rel is on disk in pg's folder.
func cutTempsSpaceThere(pg *Pages, rel string) bool {
	return pagefiles.Exists(filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel)))
}

// On a wiki of space stores (main, dev), a start takes away the packs a
// stopped git left in each store's repository, not in its own folder
// alone: an old one in main's and dev's goes, a newer one stays.
func TestCutPacksInSpaceRepo(t *testing.T) {
	pg := r5SplitPages(t)
	for _, key := range []string{"main", "dev"} {
		for _, name := range []string{"tmp_pack_cut", "tmp_pack_new"} {
			rel := key + "/.git/objects/pack/" + name
			accesstest.PutFile(t, pg.Access, rel, []byte("half"))
			if name == "tmp_pack_cut" {
				accesstest.MakeOld(t, pg.Access, rel)
			}
		}
	}
	pg.SweepAtStart(time.Now().Add(-time.Hour))
	for _, key := range []string{"main", "dev"} {
		if cutTempsSpaceThere(pg, key+"/.git/objects/pack/tmp_pack_cut") {
			t.Errorf("%s: a pack a stopped git left is still there", key)
		}
		if !cutTempsSpaceThere(pg, key+"/.git/objects/pack/tmp_pack_new") {
			t.Errorf("%s: a pack newer than the start taken away", key)
		}
	}
}

// On a wiki of space stores, each store's folder is the wiki's own, not a
// person's repository inside it: a start takes away a temp file of a
// write or an upload cut off there, and leaves one the store's git tracks.
func TestCutTempsSpaceStoreSwept(t *testing.T) {
	pg := r5SplitPages(t)
	pg.SplitStores([]storage.StoreKey{"main", "dev", "~/alice/home"})
	storetest.GitOn(t, pg.Store, "~/alice/home")
	gone := []string{"main/.x.md.tmp-1", "main/notes/.p.md.tmp-2", "dev/.y.md.tmp-3", "dev/_assets/.a.png.tmp-4", "~/alice/home/_assets/.b.png.tmp-6"}
	tracked := "main/.tracked.md.tmp-5"
	for _, rel := range append([]string{tracked}, gone...) {
		accesstest.PutFile(t, pg.Access, rel, []byte("half"))
	}
	cutTempsSpaceGit(t, pg, "main", "add", "-f", ".tracked.md.tmp-5")
	cutTempsSpaceGit(t, pg, "main", "commit", "-q", "-m", "Keep it", "--", ".tracked.md.tmp-5")
	for _, rel := range append([]string{tracked}, gone...) {
		accesstest.MakeOld(t, pg.Access, rel)
	}
	pg.SweepAtStart(time.Now().Add(-time.Hour))
	for _, rel := range gone {
		if cutTempsSpaceThere(pg, rel) {
			t.Errorf("%s, the temp file of a write cut off in a store, is left", rel)
		}
	}
	if !cutTempsSpaceThere(pg, tracked) {
		t.Errorf("a start took away %s, which main's git tracks", tracked)
	}
}

// Where a store's history can't be asked (dev's .git gone, or a link to
// nothing: an unmounted volume), every temp-like file of that store is
// left, never read as "nothing tracked"; the other stores are swept all
// the same.
func TestCutTempsSpaceStoreWithoutHistoryKept(t *testing.T) {
	for _, how := range []string{"gone", "dangling link"} {
		pg := r5SplitPages(t)
		for _, rel := range []string{"main/.x.md.tmp-1", "dev/.y.md.tmp-3"} {
			accesstest.PutFile(t, pg.Access, rel, []byte("half"))
			accesstest.MakeOld(t, pg.Access, rel)
		}
		devGit := filepath.Join(pg.Cfg.Data, "dev", ".git")
		if err := os.Rename(devGit, filepath.Join(t.TempDir(), "dev.git")); err != nil {
			t.Fatal(err)
		}
		if how == "dangling link" {
			if err := os.Symlink(filepath.Join(t.TempDir(), "unmounted"), devGit); err != nil {
				t.Fatal(err)
			}
		}
		pg.SweepAtStart(time.Now().Add(-time.Hour))
		if !cutTempsSpaceThere(pg, "dev/.y.md.tmp-3") {
			t.Errorf("dev's .git %s: a start took away dev/.y.md.tmp-3", how)
		}
		if cutTempsSpaceThere(pg, "main/.x.md.tmp-1") {
			t.Errorf("dev's .git %s: main/.x.md.tmp-1 left, main not swept", how)
		}
	}
}

// A temp-like file in no store of the wiki (at the top, or in a folder of
// a space not among the stores) is in no history that could say whether
// it is kept: it is left, not counted untracked.
func TestCutTempsInNoStoreKept(t *testing.T) {
	pg := r5SplitPages(t)
	rels := []string{".n.md.tmp-1", "ops/.n.md.tmp-2"}
	var paths []string
	for _, rel := range rels {
		accesstest.PutFile(t, pg.Access, rel, []byte("theirs"))
		paths = append(paths, filepath.Join(pg.Cfg.Data, filepath.FromSlash(rel)))
	}
	if left := pg.untracked(paths); len(left) != 0 {
		t.Errorf("untracked in no store: %q, want none", left)
	}
}

// A person's own repository inside a space store's folder
// (main/notes/sub/.git) is still theirs: a temp-like file in it is left,
// as one in a repository inside a wiki kept whole is.
func TestCutTempsPersonsInnerRepoKept(t *testing.T) {
	pg := r5SplitPages(t)
	rel := "main/notes/sub/.mine.md.tmp-5"
	accesstest.PutFile(t, pg.Access, rel, []byte("mine"))
	accesstest.PutFile(t, pg.Access, "main/notes/sub/.git/HEAD", []byte("ref: refs/heads/main\n"))
	accesstest.MakeOld(t, pg.Access, rel)
	pg.SweepAtStart(time.Now().Add(-time.Hour))
	if !cutTempsSpaceThere(pg, rel) {
		t.Error("a start took away a file in a person's own repository inside a space store")
	}
}

// cutTempsJoin18Refuse: pg's store table refused, as a start's TakeFolder
// leaves it until its scan (a format file of a store per space); scanned
// as the test ends, for testPages' look at which stores hold its pages.
func cutTempsJoin18Refuse(t *testing.T, pg *Pages) {
	t.Helper()
	t.Cleanup(func() {
		if _, err := pg.StartStores(pg.Settings()); err != nil {
			t.Error("the store table stays refused:", err)
		}
	})
	accesstest.PutFile(t, pg.Access, store.FormatFileName, []byte(strconv.Itoa(store.ReposFormat)+"\n"))
	if err := pg.Store.TakeFolder(pg.Store.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.Store.Repositories(); err == nil {
		t.Fatal("the store table isn't refused")
	}
}

// Where the start's sweep can't list the stores (a store table refused),
// it takes nothing: an old temp file and an old pack in a store are left,
// never read as a wiki of no stores, whose folders would all be the
// wiki's own.
func TestCutTempsStoreTableRefusedLeavesAll(t *testing.T) {
	pg := r5SplitPages(t)
	rels := []string{"main/.x.md.tmp-1", "dev/.y.md.tmp-3", "main/.git/objects/pack/tmp_pack_cut"}
	for _, rel := range rels {
		accesstest.PutFile(t, pg.Access, rel, []byte("half"))
		accesstest.MakeOld(t, pg.Access, rel)
	}
	cutTempsJoin18Refuse(t, pg)
	pg.SweepAtStart(time.Now().Add(-time.Hour))
	for _, rel := range rels {
		if !cutTempsSpaceThere(pg, rel) {
			t.Errorf("%s taken away with the store table refused", rel)
		}
	}
	if got := pg.untrackedOf([]string{"main/.x.md.tmp-1"}); len(got) != 0 {
		t.Errorf("untrackedOf with the store table refused: %q", got)
	}
}
