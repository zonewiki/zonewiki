package content

// Whose name a commit of a text not yet in a version carries, on a wiki
// kept in the SQLite store: the writer its entry names (Store.Writer,
// Writers), never the next writer's.

import (
	"context"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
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
	if writersSQLiteOpen == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	before := store.OpenStore
	o := &store.Opener{Caps: storage.Caps{History: true}, Open: writersSQLiteOpen(t)}
	store.OpenStore = o
	t.Cleanup(func() { store.OpenStore = before })
	cn := testContent(t, nil)
	cn.Cfg.Caps = o.Caps
	cn.PageStore()
	return cn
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
