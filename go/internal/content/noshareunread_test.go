package content

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
)

// noshareUnreadAsk: whether sharing mode hides notes/plain from alice, by
// IsNoshare, HiddenPage and the folder's list.
func noshareUnreadAsk(cn *Content) (noshare, hidden, listed bool) {
	rq := &Req{User: access.AsUser("alice"), Sharing: true}
	l, _ := cn.ListFolder(rq, "notes", pagefiles.FolderAsk{})
	return cn.IsNoshare("notes/plain"), cn.HiddenPage(rq, "notes/plain"), slices.Contains(pastContentSlugsOf(l), "notes/plain")
}

// A page whose file can't be read (its file, or its folder, unreadable)
// is not known to be for sharing: sharing mode hides it, and the failure
// is not kept, so once the file reads again the page is shown again.
func TestSharingModeHidesAPageItCantRead(t *testing.T) {
	if store.OpenStore != nil {
		x3SharingModeHidesAPageTheStoreCantRead(t)
		return
	}
	t.Parallel()
	for _, what := range []string{"file", "folder"} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			cn := testContent(t, map[string]string{"notes/index": "# Notes\n", "notes/plain": "# Plain\n\nNothing secret.\n"})
			withUsers(t, cn, "alice")
			p := filepath.Join(cn.Cfg.Data, "notes", "plain.md")
			if what == "folder" {
				p = filepath.Dir(p)
			}
			listsContentUnreadable(t, p)
			if noshare, hidden, listed := noshareUnreadAsk(cn); !noshare || !hidden || listed {
				t.Errorf("unreadable %s: noshare %v, hidden %v, listed %v", what, noshare, hidden, listed)
			}
			if err := os.Chmod(p, 0o700); err != nil {
				t.Fatal(err)
			}
			if noshare, hidden, listed := noshareUnreadAsk(cn); noshare || hidden || !listed {
				t.Errorf("readable again: noshare %v, hidden %v, listed %v (the failure kept)", noshare, hidden, listed)
			}
		})
	}
}

// A page with no file (deleted, as Changes still names it) keeps the
// answer of a page without the noshare tag: there is nothing to read.
func TestSharingModeJudgesAPageWithNoFileByItsFolder(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"notes/index": "# Notes\n"})
	if cn.IsNoshare("notes/gone") {
		t.Error("a page with no file is noshare outside a noshare folder")
	}
	if !cn.IsNoshare("secret/gone") {
		t.Error("a page with no file in a noshare folder is shared")
	}
}

// A page whose file reads with an error even for root (with DAC_OVERRIDE,
// where the unreadable cases above skip): a folder named as the page's
// file (EISDIR), and a file where the page's folder should be (ENOTDIR).
// Sharing mode hides both, and again on a second ask (nothing kept).
func TestSharingModeHidesAPageWhoseFileIsNoFile(t *testing.T) {
	storeOnDiskOnly(t, "a folder named as a page's file, a file where its folder goes")
	t.Parallel()
	cn := testContent(t, map[string]string{"notes/index": "# Notes\n"})
	withUsers(t, cn, "alice")
	if err := os.Mkdir(filepath.Join(cn.Cfg.Data, "notes", "dir.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "notes", "file"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	rq := &Req{User: access.AsUser("alice"), Sharing: true}
	for _, slug := range []string{"notes/dir", "notes/file/x"} {
		// A file on the way: SafePath opens nothing (the store can't judge
		// the path); the folder: a path, whose read fails.
		if (cn.SafePath(slug) == "") != (slug == "notes/file/x") {
			t.Fatalf("%s: path %q", slug, cn.SafePath(slug))
		}
		for range 2 {
			if !cn.IsNoshare(slug) || !cn.HiddenPage(rq, slug) {
				t.Errorf("%s: noshare %v, hidden %v", slug, cn.IsNoshare(slug), cn.HiddenPage(rq, slug))
			}
		}
	}
	// The folder made a plain page of the same mtime: shown, so the
	// failed read was not kept for that mtime.
	dir := filepath.Join(cn.Cfg.Data, "notes", "dir.md")
	st, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("# Dir\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(dir, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if cn.IsNoshare("notes/dir") || cn.HiddenPage(rq, "notes/dir") {
		t.Error("notes/dir readable at the same mtime: still hidden (the failure kept)")
	}
}

// x3SharingModeHidesAPageTheStoreCantRead: the SQLite store's half of
// TestSharingModeHidesAPageItCantRead: a page whose text the store fails
// to read is hidden in sharing mode, and shown again once it reads.
func x3SharingModeHidesAPageTheStoreCantRead(t *testing.T) {
	cn, fail := x3FailingWiki(t, "", nil)
	withUsers(t, cn, "alice")
	storeLand(t, cn, "alice", "Create", map[string]string{"notes/index.md": "# Notes\n", "notes/plain.md": "# Plain\n\nNothing secret.\n"})
	*fail = "Read notes/plain"
	if noshare, hidden, listed := noshareUnreadAsk(cn); !noshare || !hidden || listed {
		t.Errorf("unreadable: noshare %v, hidden %v, listed %v", noshare, hidden, listed)
	}
	*fail = ""
	if noshare, hidden, listed := noshareUnreadAsk(cn); noshare || hidden || !listed {
		t.Errorf("readable again: noshare %v, hidden %v, listed %v (the failure kept)", noshare, hidden, listed)
	}
}
