package pages

// A file where a folder on a page's way would be (a file "raw", a page
// raw/x): no page is there (B4.4a), and a write that needs the folder
// says a file is in its way, to who may write there; not that the name
// is a hidden folder's or no note's, nor nothing.

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// fileInWayAt puts a file at rel, where a page's folder would be (on a
// store other than git's, landed in it by hand). A space's own folder,
// its repository, is taken away first: the file lies in its place.
func fileInWayAt(t *testing.T, cn *Pages, rel string) {
	t.Helper()
	if storetest.KeptWhole() {
		accesstest.ByHand(t, cn.Access, rel, storeText("raw"))
		return
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if pagefiles.Exists(p) {
		if err := os.Rename(p, filepath.Join(t.TempDir(), "away")); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(p, []byte("raw"), 0o666); err != nil {
		t.Fatal(err)
	}
}

// fileInWayEntry: the file at rel as a store other than git's lists it, its
// stamp with it (one at a space's own folder isn't opened by its name);
// none on git, whose file the disk has.
func fileInWayEntry(t *testing.T, cn *Pages, rel string) (at storage.Entry) {
	t.Helper()
	if !storetest.KeptWhole() {
		return at
	}
	if err := cn.FileStore().Entries(t.Context(), storage.Under(path.Dir(rel)), func(e storage.Entry) bool {
		if e.Rel == rel {
			at = e
		}
		return at.Rel == ""
	}); err != nil {
		t.Fatal(err)
	}
	return at
}

// fileInWayTold fails the test where err isn't the refusal that a file is
// in the way of slug (a page's, or the folder asked for).
func fileInWayTold(t *testing.T, what, slug string, err error) {
	t.Helper()
	if _, ok := refusal.RefusalOf(err); !ok || err.Error() != msgPageFileInWay.With(slug).String() {
		t.Errorf("%s past a file on the way: told %v, not %q", what, err, msgPageFileInWay.With(slug))
	}
}

func TestFileInWayIsSaidToEveryWrite(t *testing.T) {
	fileInWayIsSaidToEveryWrite(t)
}

// TestFileInWayIsSaidToEveryWrite on SQLite.
func TestOnSQLiteFileInWayIsSaidToEveryWrite(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestFileInWayIsSaidToEveryWrite")
	fileInWayIsSaidToEveryWrite(t)
}

// fileInWayIsSaidToEveryWrite: TestFileInWayIsSaidToEveryWrite, on the store in use.
func fileInWayIsSaidToEveryWrite(t *testing.T) {
	alice := access.AsUser("alice")
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	writes := []struct {
		name, file, slug string
		run              func(ph shared.PagesHeld, cn *Pages) error
	}{
		{"create", "main/raw", "main/raw/x", func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.WritePagesOp(ph, alice, PagesWrite{Pages: []PageWrite{{Slug: "main/raw/x", Text: "# X\n", IsNew: true}}, Message: "Create x"})
			return err
		}},
		{"rename", "main/raw", "main/raw/x", func(ph shared.PagesHeld, cn *Pages) error { return cn.CheckTarget(alice, "main/f/x", "main/raw/x", "") }},
		{"folder move", "main/raw", "main/raw/g", func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.checkFolderPages(alice, "main/f", "main/raw/g", "")
			return err
		}},
		{"import", "main/raw", "main/raw/vault", func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.checkImportFolder(alice, "main/raw/vault")
			return err
		}},
		{"private home", "", "", func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.EnsurePrivateHome(ph, alice, "")
			return err
		}},
		{"quick note", "", "", func(ph shared.PagesHeld, cn *Pages) error {
			_, err := cn.CreateQuicknote(ph, alice, "Idea", nil, "")
			return err
		}},
	}
	for _, w := range writes {
		t.Run(w.name, func(t *testing.T) {
			cn := moveHistoryContent(t)
			ph := sharedtest.HoldPages(t, cn)
			moveCommitText(t, cn, "alice", "main/f/x.md", "# X\n", "Create x")
			cn.Clock = func() time.Time { return at }
			file, slug := w.file, w.slug
			if file == "" { // the private folder a file
				file = cn.PrivateFolder(alice)
				slug = cn.PrivateHomeSlug(alice)
				if w.name == "quick note" {
					slug = file + "/" + at.Format("2006-01-02_15-04-05") + "_idea"
				}
			}
			fileInWayAt(t, cn, file)
			before := fileInWayEntry(t, cn, file)
			fileInWayTold(t, w.name, slug, w.run(ph, cn))
			if storetest.KeptWhole() {
				if now := fileInWayEntry(t, cn, file); now.Rel != file || now != before {
					t.Errorf("the file in the way: %+v, before %+v", now, before)
				}
			} else if b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(file))); err != nil || string(b) != "raw" {
				t.Errorf("the file in the way: %q, %v", b, err)
			}
		})
	}
}

// Who may not write there is told what they were before, of a place they
// can't write: nothing of the file.
func TestFileInWayIsNotSaidToWhoMayNotWrite(t *testing.T) {
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	moveCommitText(t, cn, "bob", "main/b.md", "# B\n", "Create b")
	folder := cn.PrivateFolder(alice)
	fileInWayAt(t, cn, folder)
	slug := path.Join(folder, "x")
	_, err := cn.WritePagesOp(ph, bob, PagesWrite{Pages: []PageWrite{{Slug: slug, Text: "# X\n", IsNew: true}}, Message: "Create x"})
	if err == nil || strings.Contains(err.Error(), "a file is where") {
		t.Errorf("create in another's folder past a file: told %v", err)
	}
	if err := cn.CheckTarget(bob, "main/b", slug, ""); err == nil || strings.Contains(err.Error(), "a file is where") {
		t.Errorf("rename into another's folder past a file: told %v", err)
	}
}
