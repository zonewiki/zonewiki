package pages

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/pagefiles"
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
			putFile(t, pg, rel, []byte("half"))
			if name == "tmp_pack_cut" {
				cutTempsOld(t, pg, rel)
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
// write cut off there, and leaves one the store's git tracks. Where a
// store's history is gone (dev without its .git), it can't be asked, so
// every temp-like file is left, in the other store too: never "nothing
// tracked".
func TestCutTempsSpaceStoreSwept(t *testing.T) {
	pg := r5SplitPages(t)
	gone := []string{"main/.x.md.tmp-1", "main/notes/.p.md.tmp-2", "dev/.y.md.tmp-3"}
	tracked := "main/.tracked.md.tmp-5"
	for _, rel := range append([]string{tracked}, gone...) {
		putFile(t, pg, rel, []byte("half"))
	}
	cutTempsSpaceGit(t, pg, "main", "add", "-f", ".tracked.md.tmp-5")
	cutTempsSpaceGit(t, pg, "main", "commit", "-q", "-m", "Keep it", "--", ".tracked.md.tmp-5")
	for _, rel := range append([]string{tracked}, gone...) {
		cutTempsOld(t, pg, rel)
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

	pg = r5SplitPages(t)
	left := []string{"main/.x.md.tmp-1", "dev/.y.md.tmp-3"}
	for _, rel := range left {
		putFile(t, pg, rel, []byte("half"))
		cutTempsOld(t, pg, rel)
	}
	if err := os.Rename(filepath.Join(pg.Cfg.Data, "dev", ".git"), filepath.Join(t.TempDir(), "dev.git")); err != nil {
		t.Fatal(err)
	}
	pg.SweepAtStart(time.Now().Add(-time.Hour))
	for _, rel := range left {
		if !cutTempsSpaceThere(pg, rel) {
			t.Errorf("dev's history gone: a start took away %s", rel)
		}
	}
}

// A person's own repository inside a space store's folder
// (main/notes/sub/.git) is still theirs: a temp-like file in it is left,
// as one in a repository inside a wiki kept whole is.
func TestCutTempsPersonsInnerRepoKept(t *testing.T) {
	pg := r5SplitPages(t)
	rel := "main/notes/sub/.mine.md.tmp-5"
	putFile(t, pg, rel, []byte("mine"))
	putFile(t, pg, "main/notes/sub/.git/HEAD", []byte("ref: refs/heads/main\n"))
	cutTempsOld(t, pg, rel)
	pg.SweepAtStart(time.Now().Add(-time.Hour))
	if !cutTempsSpaceThere(pg, rel) {
		t.Error("a start took away a file in a person's own repository inside a space store")
	}
}
