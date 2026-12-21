package pages

import (
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
)

// On SQLite, the other writer a merge names is the draft's writer; where
// that can't be read, no one: never the last version's author, who may
// not have written the text pending.
func TestASQLiteMergesOtherAuthorIsNoOneWhereTheWriterCantBeRead(t *testing.T) {
	cn, fail := writersOnSQLiteUnreadable(t)
	writersLand(t, cn, "carol", "p.md", "# P\n", false)
	writersLand(t, cn, "alice", "p.md", "# P\n\nalice's line\n", true)
	path := filepath.Join(cn.Cfg.Data, "p.md")
	if got := cn.OtherAuthor(path, "bob"); got != "alice" {
		t.Errorf("the other author: %q, want alice", got)
	}
	*fail = true
	if got := cn.OtherAuthor(path, "bob"); got != "" {
		t.Errorf("the other author where the writer can't be read: %q, want no one", got)
	}
}

// On SQLite a page is not for sharing by its tags, read from the store,
// not for having no file: with noshare tags set, a page without one is
// shared and a page with one isn't; a name no page may have isn't, as on
// git.
func TestOnSQLiteNoshareReadsThePagesTags(t *testing.T) {
	cn := writersOnSQLite(t)
	writersLand(t, cn, "alice", "plain.md", "# Plain\n", false)
	writersLand(t, cn, "alice", "secret.md", "---\ntags: [noshare]\n---\n# Secret\n", false)
	cn.Settings().NoshareTags = map[string]bool{"noshare": true}
	if cn.IsNoshare("plain") || !cn.IsNoshare("secret") || cn.IsNoshare("bad\nname") {
		t.Errorf("noshare on SQLite: plain %v, secret %v, a bad name %v; want false, true, false",
			cn.IsNoshare("plain"), cn.IsNoshare("secret"), cn.IsNoshare("bad\nname"))
	}
}

// On SQLite the content's gates by a page's name take the name, not its
// file: a folder's move is checked page by page (not refused as no
// folder), a folder can be watched, and a page field names the page.
func TestOnSQLiteNameGatesTakeAPagesName(t *testing.T) {
	cn := writersOnSQLite(t)
	writersLand(t, cn, "alice", "notes/Ab.md", "# A\n", false)
	alice := access.AsUser("")
	if paths, err := cn.CheckFolderPages(alice, "notes", "ideas", ""); err != nil || len(paths) != 1 {
		t.Errorf("the check of a folder's move on SQLite: %v, %v", paths, err)
	}
	if !cn.WatchesFolder(alice, "notes") {
		t.Error("notes/ can't be watched on SQLite")
	}
	if got := cn.PageFromInput(alice, "/page/notes/Ab#top"); got != "notes/Ab" {
		t.Errorf("a page field naming notes/Ab on SQLite: %q", got)
	}
}

// OwnNewPage on a store whose writers can't be read: no proof, the
// conflict, even for the page's own writer.
func TestOwnNewPageWithAnUnreadableWriterIsNotOwn(t *testing.T) {
	cn, fail := writersOnSQLiteUnreadable(t)
	ph := sharedtest.HoldPages(t, cn)
	text := "# P\n\nalice's\n"
	if err := cn.WriteDraft(ph, access.AsUser("alice"), draftSaveRead(cn, "p"), text, false); err != nil {
		t.Fatal(err)
	}
	s := draftSaveRead(cn, "p")
	s.Text = text + "more\n"
	if !cn.OwnNewPage(s, "alice") {
		t.Fatal("alice's pending text, readable: not hers")
	}
	*fail = true
	if cn.OwnNewPage(s, "alice") {
		t.Error("an unreadable writer read as alice's")
	}
}
