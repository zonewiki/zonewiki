package content

// Whose name a commit of a text not yet in a version carries, on a wiki
// kept in the SQLite store: the writer its entry names (Store.Writer,
// Writers), never the next writer's.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// writersSQLiteOpen: the SQLite store's opener for a test, set in the
// build with the tag sqlitestore alone (writers_sqlite_test.go); nil:
// the tests on it are skipped.
var writersSQLiteOpen func(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error)

// writersOnSQLite: testContent on the SQLite store (store.OpenStore, put
// back when the test ends), with what it can do (a history), its pages
// opened; skipped in
// a build without the tag. Not parallel: OpenStore is the process's.
func writersOnSQLite(t *testing.T) *Content {
	t.Helper()
	cn, _ := writersOnSQLiteUnreadable(t)
	return cn
}

// writersOnSQLiteUnreadable: writersOnSQLite, its store's Unversioned
// failing (so Writer and Writers fail) while *fail is set.
func writersOnSQLiteUnreadable(t *testing.T) (*Content, *bool) {
	t.Helper()
	fail := new(bool)
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return writersUnreadable{Store: s, fail: fail} })
	return cn, fail
}

// writersOnSQLiteAs: writersOnSQLite, each store opened handed out as
// wrap makes it (a test's double around it).
func writersOnSQLiteAs(t *testing.T, wrap func(storage.Store) storage.Store) *Content {
	t.Helper()
	if writersSQLiteOpen == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	before := store.OpenStore
	open := writersSQLiteOpen(t)
	o := &store.Opener{Caps: storage.Caps{History: true}, Open: func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
		s, err := open(db, rules, sync)
		if err != nil {
			return nil, err
		}
		return wrap(s), nil
	}}
	store.OpenStore = o
	t.Cleanup(func() { store.OpenStore = before })
	cn := testContent(t, nil)
	cn.Cfg.Caps = o.Caps
	cn.PageStore()
	return cn
}

// writersUnreadable: a store whose Unversioned fails while *fail is set.
type writersUnreadable struct {
	storage.Store
	fail *bool
}

// Unversioned: an error while *fail is set, else the store's.
func (u writersUnreadable) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if *u.fail {
		return nil, errors.New("the writers can't be read")
	}
	return u.Store.Unversioned(ctx, ask)
}

// writersLand: rel's text landed by user, as a draft or as a version.
func writersLand(t *testing.T, cn *Content, user, rel, text string, draft bool) {
	t.Helper()
	l := store.Landing{User: user, Message: "Edit " + rel, Draft: draft, Writes: []storage.Write{{Rel: rel, Text: &text}}}
	if _, err := cn.LandWrites(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

// writersLastAuthor: the author of rel's newest version.
func writersLastAuthor(t *testing.T, cn *Content, rel string) string {
	t.Helper()
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, rel), 1)
	if err != nil || len(log) == 0 {
		t.Fatalf("%s's history: %v, %d versions", rel, err, len(log))
	}
	return log[0].Author
}

// On SQLite, alice's draft is committed in her name: before bob writes
// the page (CommitOthersDraft), and before the exit (CommitDrafts), each
// by the writer its entry names; bob's own draft stays his. Where the
// writers can't be read, neither goes on (never "no writer"). Before, the
// writers were git's drafts in memory, which a SQLite landing never
// notes: alice's text went into the next writer's version.
func TestASQLiteDraftIsCommittedInItsWritersName(t *testing.T) {
	cn := writersOnSQLite(t)
	writersLand(t, cn, "carol", "p.md", "# P\n", false)
	writersLand(t, cn, "carol", "q.md", "# Q\n", false)
	writersLand(t, cn, "alice", "p.md", "# P\n\nalice's line\n", true)
	if got, err := cn.Writer("p.md"); got != "alice" || err != nil {
		t.Fatalf("p's writer: %q, %v; want alice", got, err)
	}
	bob := access.AsUser("bob")
	if err := cn.CommitOthersDraft(bob, "p", filepath.Join(cn.Cfg.Data, "p.md")); err != nil {
		t.Fatal(err)
	}
	if got := writersLastAuthor(t, cn, "p.md"); got != "alice" {
		t.Errorf("alice's draft committed before bob's write as %q's", got)
	}
	writersLand(t, cn, "alice", "q.md", "# Q\n\nalice's\n", true)
	writersLand(t, cn, "bob", "p.md", "# P\n\nbob's line\n", true)
	ws, err := cn.Writers()
	if err != nil || len(ws) != 2 || ws["q.md"] != "alice" || ws["p.md"] != "bob" {
		t.Fatalf("writers %v, %v; want q alice's, p bob's", ws, err)
	}
	if err := cn.CommitDrafts(); err != nil {
		t.Fatal(err)
	}
	if a, b := writersLastAuthor(t, cn, "q.md"), writersLastAuthor(t, cn, "p.md"); a != "alice" || b != "bob" {
		t.Errorf("committed before the exit as q %q's, p %q's; want alice's, bob's", a, b)
	}
	if ws, err := cn.Writers(); err != nil || len(ws) != 0 {
		t.Errorf("writers after the commits: %v, %v", ws, err)
	}
	writersLand(t, cn, "alice", "p.md", "# P\n\nalice's again\n", true)
	cn.Side().(interface{ Close() error }).Close()
	if err := cn.CommitOthersDraft(bob, "p", filepath.Join(cn.Cfg.Data, "p.md")); err == nil {
		t.Error("bob's write went on where alice's draft's writer couldn't be read")
	}
	if err := cn.CommitDrafts(); err == nil {
		t.Error("the drafts' commit before the exit answered done where their writers couldn't be read")
	}
}

// draftWriterOf: Writer of the file at path ("" outside the wiki), its
// error said in the answer, which no test's name matches.
func draftWriterOf(cn *Content, path string) string {
	w, err := cn.pathWriter(path)
	if err != nil {
		return "error: " + err.Error()
	}
	return w
}

// On SQLite, where the writers can't be read, a task write refuses to
// go on rather than land another writer's leftover in the task file in
// its own name (catchUpTasks); once they can be read, the leftover is
// committed in its writer's name first.
func TestASQLiteTaskWriteRefusesWhereTheLeftoversWritersCantBeRead(t *testing.T) {
	cn, fail := writersOnSQLiteUnreadable(t)
	first := newTestTask(t, cn, "carol", "first", false)
	rel, ok := cn.WikiRel(cn.TaskFiles.OpenPath(""))
	if !ok {
		t.Fatal("the task file isn't in the wiki")
	}
	writersLand(t, cn, "alice", rel, `[{"id": "`+first.ID+`", "title": "alice's"}]`+"\n", true)
	*fail = true
	if _, err := cn.CreateTask(access.AsUser("bob"), writersTaskData("second"), "Create"); err == nil {
		t.Error("bob's task write went on where the leftover's writer couldn't be read")
	}
	*fail = false
	if ws, err := cn.Writers(); err != nil || ws[rel] != "alice" {
		t.Errorf("the writers after the refused write: %v, %v; want alice's leftover still pending", ws, err)
	}
	if _, err := cn.CreateTask(access.AsUser("bob"), writersTaskData("third"), "Create"); err != nil {
		t.Fatal(err)
	}
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, rel), 2)
	if err != nil || len(log) != 2 || log[0].Author != "bob" || log[1].Author != "alice" {
		t.Errorf("the task file's last versions: %+v, %v; want bob's on alice's", log, err)
	}
}

// writersTaskData: a new task's data, titled title.
func writersTaskData(title string) jsonobj.Obj {
	data := jsonobj.Obj{}
	data.Set("title", title)
	return data
}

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

// Close: the store's.
func (u writersUnreadable) Close() error { return u.Store.(interface{ Close() error }).Close() }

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
	if got := cn.PageFromInput("/page/notes/Ab#top"); got != "notes/Ab" {
		t.Errorf("a page field naming notes/Ab on SQLite: %q", got)
	}
}

// OwnNewPage on a store whose writers can't be read: no proof, the
// conflict, even for the page's own writer.
func TestOwnNewPageWithAnUnreadableWriterIsNotOwn(t *testing.T) {
	cn, fail := writersOnSQLiteUnreadable(t)
	text := "# P\n\nalice's\n"
	if err := cn.WriteDraft(access.AsUser("alice"), draftSaveRead(cn, "p"), text, false); err != nil {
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
