package access

// The reads access asks of the store (storage design, B4.2): a read that
// fails is never taken for "not there, go ahead".

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// accessUnlistable: below the folder rel of the wiki in dir a chain of
// folders whose path is longer than the system takes (ENAMETOOLONG: root
// can't list it either), made by names relative to each folder, with a
// page at its end; its slug.
func accessUnlistable(t *testing.T, dir, rel string) string {
	t.Helper()
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	cur, err := r.OpenRoot(rel)
	if err != nil {
		t.Fatal(err)
	}
	name, slug := strings.Repeat("d", 250), rel
	for range 20 { // 20 × 251 bytes: past PATH_MAX (4096)
		if err := cur.Mkdir(name, 0o755); err != nil {
			t.Fatal(err)
		}
		next, err := cur.OpenRoot(name)
		cur.Close()
		if err != nil {
			t.Fatal(err)
		}
		cur, slug = next, slug+"/"+name
	}
	if err := cur.WriteFile("deep.md", []byte("# Deep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cur.Close()
	return slug + "/deep"
}

// A slug whose path the store can't judge (its links can't be followed)
// opens no file: never the path as asked, as if there were no link.
func TestSafePathOpensNothingItCantJudge(t *testing.T) {
	accessOnDiskOnly(t, "SafePath is a path on disk, and a path too long to judge only a disk has")
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# Home\n"})
	deep := accessUnlistable(t, ac.Cfg.Data, "main/notes")
	if p := ac.SafePath(deep); p != "" {
		t.Errorf("SafePath of a path it can't judge: %d bytes", len(p))
	}
	if ac.SafePath("main/notes/new") == "" {
		t.Error("a page not there yet has no file")
	}
}

// storeReadsFile: rel of the wiki in ac's folder written to hold text,
// its folders made, and the stores read again (storeReadsStores).
func storeReadsFile(t *testing.T, ac *Access, rel, text string) {
	t.Helper()
	p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	storeReadsStores(t, ac)
}

// storeReadsStores: ac's stores read again, so a space's or a user's
// folder made by hand after they were read is a store, and what is put in
// it is judged as its store reads it.
func storeReadsStores(t *testing.T, ac *Access) {
	t.Helper()
	storetest.StartStores(t, ac.Store, ac.Settings())
}

// A new page from a private page isn't offered at a name whose file the
// store can't tell is free (a folder in its place).
func TestSharedNewOfferNoneWhereTheStoreCantTell(t *testing.T) {
	accessOnDiskOnly(t, "a page whose file is a folder only a disk has")
	t.Parallel()
	ac, _ := configAccess(t, storetest.EntriesUser("alice", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	alice := AsUser("alice")
	storeReadsFile(t, ac, "~/alice/home/index.md", "# Mine\n") // alice's store, made with her first page
	if target, _ := ac.SharedNewOffer(alice, "main/ideas", "private"); target != "~/alice/home/ideas" {
		t.Fatalf("offered %q", target)
	}
	storeReadsFile(t, ac, "~/alice/home/ideas.md/x.md", "# X\n")
	if target, _ := ac.SharedNewOffer(alice, "main/ideas", "private"); target != "" {
		t.Errorf("offered %q where the store can't tell", target)
	}
}

// A folder the store refuses to list (a name its rules refuse) is an error:
// never taken for empty, though nothing is on disk.
func TestFolderUseWhatTheStoreWontList(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"dev/a": "# A\n"})
	withGroups(t, ac, nil, "alice:dev")
	if held, _, err := ac.FolderUse("main/ops"); held || err != nil {
		t.Fatalf("a folder not there: held %v, %v", held, err)
	}
	if held, _, err := ac.FolderUse("main/ops/.git"); !held && err == nil {
		t.Error("a folder the store won't list is taken for empty")
	}
}

// The folders a user sees aren't listed past one that can't be: its
// error, not a shorter list (the grep refuses).
func TestSeenFoldersRefusesPastAnUnlistedPlace(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be listed (a path past PATH_MAX) only a disk has")
	t.Parallel()
	for _, under := range []string{"main/zz", "~/alice/home/zz"} {
		ac := testAccess(t, map[string]string{"main/notes/a": "# A\n", "~/alice/home/a": "# A\n", "dev/a": "# A\n"})
		withGroups(t, ac, nil, "alice:dev")
		storeReadsStores(t, ac) // dev's and alice's folders, made with their pages before the stores
		if _, err := ac.SeenFolders(AsUser("alice")); err != nil {
			t.Fatalf("listed whole: %v", err)
		}
		accessUnlistable(t, ac.Cfg.Data, under)
		if got, err := ac.SeenFolders(AsUser("alice")); err == nil {
			t.Errorf("%s unlisted: %q", under, got)
		}
	}
}

// Where each space is a store, the folders a user sees are the store table's: while
// it refuses (a start's TakeFolder before its scan), its error, never no
// folders (the grep would answer no hits).
func TestSeenFoldersRefusedStoreTable(t *testing.T) {
	ac := listingsSpacedAccess(t)
	if got, err := ac.SeenFolders(AsUser("alice")); err != nil || len(got) == 0 {
		t.Fatalf("before the refusal: %q, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(ac.Cfg.Data, store.FormatFileName), []byte(strconv.Itoa(store.ReposFormat)+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := ac.TakeFolder(ac.Cfg); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.Repositories(); err == nil {
		t.Fatal("the store table isn't refused")
	}
	if got, err := ac.SeenFolders(AsUser("alice")); err == nil {
		t.Errorf("with the table refused: %q, no error", got)
	}
}
