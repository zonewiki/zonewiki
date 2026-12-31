package pages

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared/sharedtest"
)

// On SQLite, the other writer a merge names is the draft's writer; where
// that can't be read, no one: never the last version's author, who may
// not have written the text pending. Nor does a save with no hash go over it
// then, read as nobody else's.
func TestASQLiteMergesOtherAuthorIsNoOneWhereTheWriterCantBeRead(t *testing.T) {
	cn, fail := writersOnSQLiteUnreadable(t)
	accesstest.LandEdit(t, cn.Access, "carol", "main/p.md", "# P\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", "main/p.md", "# P\n\nalice's line\n", true)
	path, s := filepath.Join(cn.Cfg.Data, "main/p.md"), draftSaveRead(cn, "main/p")
	if got := cn.OtherAuthor(path, "bob"); got != "alice" {
		t.Errorf("the other author: %q, want alice", got)
	}
	*fail = true
	if got := cn.OtherAuthor(path, "bob"); got != "" {
		t.Errorf("the other author where the writer can't be read: %q, want no one", got)
	}
	err := cn.WriteDraft(sharedtest.HoldPages(t, cn), access.AsUser("bob"), s, "# P\n\nbob's\n", false)
	if got := accesstest.Text(cn.Access, "main/p.md"); err == nil || got != "# P\n\nalice's line\n" {
		t.Errorf("a save with no hash where the writer can't be read: %v, the page holds %q; want it refused, alice's text there", err, got)
	}
}

// On SQLite a page is not for sharing by its tags, read from the store,
// not for having no file: with noshare tags set, a page without one is
// shared and a page with one isn't; a name no page may have isn't, as on
// git.
func TestOnSQLiteNoshareReadsThePagesTags(t *testing.T) {
	cn := writersOnSQLite(t)
	accesstest.LandEdit(t, cn.Access, "alice", "main/plain.md", "# Plain\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", "main/secret.md", "---\ntags: [noshare]\n---\n# Secret\n", false)
	cn.Settings().NoshareTags = map[string]bool{"noshare": true}
	if cn.IsNoshare("main/plain") || !cn.IsNoshare("main/secret") || cn.IsNoshare("bad\nname") {
		t.Errorf("noshare on SQLite: plain %v, secret %v, a bad name %v; want false, true, false",
			cn.IsNoshare("main/plain"), cn.IsNoshare("main/secret"), cn.IsNoshare("bad\nname"))
	}
}

// On SQLite the content's gates by a page's name take the name, not its
// file: a folder's move is checked page by page (not refused as no
// folder), a folder can be watched, and a page field names the page.
func TestOnSQLiteNameGatesTakeAPagesName(t *testing.T) {
	cn := writersOnSQLite(t)
	accesstest.LandEdit(t, cn.Access, "alice", "main/notes/Ab.md", "# A\n", false)
	alice := access.AsUser("")
	if paths, err := cn.checkFolderPages(alice, "main/notes", "main/ideas", ""); err != nil || len(paths) != 1 {
		t.Errorf("the check of a folder's move on SQLite: %v, %v", paths, err)
	}
	if !cn.WatchesFolder(alice, "main/notes") {
		t.Error("notes/ can't be watched on SQLite")
	}
	if got := cn.PageFromInput(alice, "/page/main/notes/Ab#top"); got != "main/notes/Ab" {
		t.Errorf("a page field naming notes/Ab on SQLite: %q", got)
	}
}

// OwnNewPage on a store whose writers can't be read: no proof, the
// conflict, even for the page's own writer.
func TestOwnNewPageWithAnUnreadableWriterIsNotOwn(t *testing.T) {
	cn, fail := writersOnSQLiteUnreadable(t)
	ph := sharedtest.HoldPages(t, cn)
	text := "# P\n\nalice's\n"
	if err := cn.WriteDraft(ph, access.AsUser("alice"), draftSaveRead(cn, "main/p"), text, false); err != nil {
		t.Fatal(err)
	}
	s := draftSaveRead(cn, "main/p")
	s.Text = text + "more\n"
	if !cn.OwnNewPage(s, "alice") {
		t.Fatal("alice's pending text, readable: not hers")
	}
	*fail = true
	if cn.OwnNewPage(s, "alice") {
		t.Error("an unreadable writer read as alice's")
	}
}
