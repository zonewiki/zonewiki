package content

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
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// fileInWayAt puts a file at rel, where a page's folder would be (on a
// store other than git's, landed in it by hand).
func fileInWayAt(t *testing.T, cn *Content, rel string) {
	t.Helper()
	if store.OpenStore != nil {
		storeByHand(t, cn, rel, storeText("raw"))
		return
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("raw"), 0o666); err != nil {
		t.Fatal(err)
	}
}

// fileInWayTold fails the test where err isn't the refusal that a file is
// in the way of slug (a page's, or the folder asked for).
func fileInWayTold(t *testing.T, what, slug string, err error) {
	t.Helper()
	if _, ok := refusal.RefusalOf(err); !ok || err.Error() != pages.MsgPageFileInWay.With(slug).String() {
		t.Errorf("%s past a file on the way: told %v, not %q", what, err, pages.MsgPageFileInWay.With(slug))
	}
}

func TestFileInWayIsSaidToEveryWrite(t *testing.T) {
	alice := access.AsUser("alice")
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	writes := []struct {
		name, file, slug string
		run              func(cn *Content) error
	}{
		{"create", "raw", "raw/x", func(cn *Content) error {
			_, err := cn.WritePagesOp(alice, pages.PagesWrite{Pages: []pages.PageWrite{{Slug: "raw/x", Text: "# X\n", IsNew: true}}, Message: "Create x"})
			return err
		}},
		{"rename", "raw", "raw/x", func(cn *Content) error { return cn.CheckTarget(alice, "f/x", "raw/x", "") }},
		{"folder move", "raw", "raw/g", func(cn *Content) error {
			_, err := cn.CheckFolderPages(alice, "f", "raw/g", "")
			return err
		}},
		{"import", "raw", "raw/vault", func(cn *Content) error {
			_, err := cn.CheckImportFolder(alice, "raw/vault")
			return err
		}},
		{"private home", "", "", func(cn *Content) error {
			_, err := cn.EnsurePrivateHome(alice, "")
			return err
		}},
		{"quick note", "", "", func(cn *Content) error {
			_, err := cn.CreateQuicknote(alice, "Idea", nil, "")
			return err
		}},
	}
	for _, w := range writes {
		t.Run(w.name, func(t *testing.T) {
			cn := moveHistoryContent(t)
			moveCommitText(t, cn, "alice", "f/x.md", "# X\n", "Create x")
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
			fileInWayTold(t, w.name, slug, w.run(cn))
			if store.OpenStore != nil {
				if text, ok := storeRead(cn, file); !ok || text != "raw" {
					t.Errorf("the file in the way: %q, %v", text, ok)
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
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	moveCommitText(t, cn, "bob", "b.md", "# B\n", "Create b")
	folder := cn.PrivateFolder(alice)
	fileInWayAt(t, cn, folder)
	slug := path.Join(folder, "x")
	_, err := cn.WritePagesOp(bob, pages.PagesWrite{Pages: []pages.PageWrite{{Slug: slug, Text: "# X\n", IsNew: true}}, Message: "Create x"})
	if err == nil || strings.Contains(err.Error(), "a file is where") {
		t.Errorf("create in another's folder past a file: told %v", err)
	}
	if err := cn.CheckTarget(bob, "b", slug, ""); err == nil || strings.Contains(err.Error(), "a file is where") {
		t.Errorf("rename into another's folder past a file: told %v", err)
	}
}
