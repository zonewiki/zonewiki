package content

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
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
