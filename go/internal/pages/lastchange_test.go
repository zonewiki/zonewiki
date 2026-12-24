package pages

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// lastCommitsWiki: a wiki with users (alice, bob) in git, and LastCommits
// starting over in it; main's repository alone, their homes not made: the
// tests count what git is asked of one, and fail its log.
func lastCommitsWiki(t *testing.T) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	storetest.GitOn(t, cn.Store)
	storetest.Unmade(t, cn.Store, "~/alice/home", "~/bob/home")
	return cn
}

// writePageSaying writes a page whose text is what (each change another).
func writePageSaying(t *testing.T, cn *Pages, rel, what string) string {
	t.Helper()
	path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# P\n\n"+what+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}

// commitPage changes a page and commits it, by Zonewiki's GitCommit
// (storeCommit: landed through the store where it isn't git).
func commitPage(t *testing.T, cn *Pages, rel, user, msg string) string {
	t.Helper()
	if storetest.KeptWhole() {
		storeLand(t, cn, user, msg, map[string]string{rel: "# P\n\n" + msg + "\n"})
		return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	}
	path := writePageSaying(t, cn, rel, msg)
	if err := storeCommit(t, cn, user, msg, path); err != nil {
		t.Fatal(err)
	}
	return path
}

// byHand changes a page and commits it as a terminal would, by author.
func byHand(t *testing.T, cn *Pages, rel, author string) {
	t.Helper()
	writePageSaying(t, cn, rel, "by hand, "+author)
	key, in, _ := place.StoreOf(rel)
	if r := storetest.GitIn(t, cn.Store, key, "add", "--", in); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := storetest.GitIn(t, cn.Store, key, "commit", "-q", "--author", author+" <"+author+"@example.com>", "-m", "by hand", "--", in); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
}

// whoFor: who changed each page last, as WhoChanged tells user.
func whoFor(t *testing.T, cn *Pages, user access.Asker, slugs ...string) map[string]string {
	t.Helper()
	by := cn.WhoChanged(&shared.Req{User: user})
	if by == nil {
		t.Fatal("not known")
	}
	out := map[string]string{}
	for _, slug := range slugs {
		st, err := cn.PageStore().Stat(context.Background(), slug)
		if err != nil {
			t.Fatal(err)
		}
		out[slug] = by(slug, st.Modified)
	}
	return out
}

func wantWho(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	for slug, w := range want {
		if got[slug] != w {
			t.Errorf("%s: %s is %q, want %q", what, slug, got[slug], w)
		}
	}
}

// A page's last commit says who made it, and whether through an assistant
// and which: a user, a user's assistant, someone committing in a terminal;
// not Zonewiki's own commit, nor a page whose file changed since (whose that
// change is isn't known), nor one never committed. A visitor learns no
// user's name, but an assistant's, and that a visitor made a change.
func TestWhoChangedAPage(t *testing.T) {
	t.Parallel()
	whoChangedAPage(t)
}

// TestWhoChangedAPage on SQLite.
func TestOnSQLiteWhoChangedAPage(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestWhoChangedAPage")
	whoChangedAPage(t)
}

// whoChangedAPage: TestWhoChangedAPage, on the store in use.
func whoChangedAPage(t *testing.T) {
	cn := lastCommitsWiki(t)
	commitPage(t, cn, "main/p.md", "alice", "Update p")
	commitPage(t, cn, "main/q.md", "bob", "Update q (MCP)"+history.CommitTrailers("Claude", ""))
	commitPage(t, cn, "main/r.md", "alice", "Update r (MCP)"+history.CommitTrailers("", ""))
	commitPage(t, cn, "main/s (MCP).md", "alice", "Update s (MCP)") // a person's: no trailer says an assistant's
	commitPage(t, cn, "main/z.md", "", "Update z")
	commitPage(t, cn, "main/y.md", "", "Update y (MCP)"+history.CommitTrailers("Claude", "")) // from before users
	x3ByHand(t, cn, "main/notes/h.md", "carol")
	commitPage(t, cn, "main/v.md", store.Visitor, "Update v")
	commitPage(t, cn, "main/c.md", "bob", "Update c (MCP)\n\n"+history.CommitTrailers("Claude", "")[2:]+"\n"+storage.CoWriterTrailer("carol"))
	commitPage(t, cn, "main/d.md", "bob", "Update d (MCP)\n\n"+history.CommitTrailers("Claude", "")[2:]+"\n"+storage.CoWriterTrailer("bob")+"\n"+storage.CoWriterTrailer("carol"))
	x3Draft(t, cn, "main/new.md", "# New\n")
	slugs := []string{"main/p", "main/q", "main/r", "main/s (MCP)", "main/z", "main/y", "main/notes/h", "main/v", "main/c", "main/d", "main/new"}
	toAlice := map[string]string{
		"main/p": "by alice", "main/q": "by bob through Claude", "main/r": "by alice's assistant", "main/s (MCP)": "by alice", "main/z": "", "main/y": "by an assistant through Claude",
		"main/notes/h": "by carol", "main/v": "by anonymous", "main/c": "by bob through Claude and carol", "main/d": "by bob through Claude and carol", "main/new": "",
	}
	toVisitor := map[string]string{
		"main/p": "", "main/q": "by an assistant through Claude", "main/r": "by an assistant", "main/s (MCP)": "", "main/z": "", "main/y": "by an assistant through Claude",
		"main/notes/h": "", "main/v": "by anonymous", "main/c": "by an assistant through Claude", "main/d": "by an assistant through Claude", "main/new": "",
	}
	// A file changed on disk since its commit (by its mtime) is git's
	// alone: whose that change is isn't known.
	if !storetest.KeptWhole() {
		later := commitPage(t, cn, "main/later.md", "alice", "Update later")
		writePageSaying(t, cn, "main/later.md", "Changed on disk")
		soon := time.Now().Add(5 * time.Second)
		if err := os.Chtimes(later, soon, soon); err != nil {
			t.Fatal(err)
		}
		slugs = append(slugs, "main/later")
		toAlice["main/later"], toVisitor["main/later"] = "", ""
	}
	wantWho(t, "alice", whoFor(t, cn, access.AsUser("alice"), slugs...), toAlice)
	wantWho(t, "a visitor", whoFor(t, cn, access.AsUser(store.Visitor), slugs...), toVisitor)
}

// Settings without users (every user removed) name a commit's author as
// with users: whoever committed by hand is named, Zonewiki's own commit
// names nobody, and an assistant's commit of no user (from a wiki before
// its users) says only that an assistant made it, and through what.
func TestWhoChangedNamesNoLessOnceTheUsersAreGone(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	commitPage(t, cn, "main/p.md", "", "Update p")
	commitPage(t, cn, "main/q.md", "", "Update q (MCP)"+history.CommitTrailers("Claude", ""))
	x3ByHand(t, cn, "main/h.md", "carol")
	cn.Settings().Users = nil
	wantWho(t, "no users", whoFor(t, cn, access.AsUser("alice"), "main/p", "main/q", "main/h"), map[string]string{
		"main/p": "", "main/q": "by an assistant through Claude", "main/h": "by carol",
	})
}

// The history is read once, and only as far back as the pages need: here
// not the commit that made both pages, since later ones changed each. Then
// git is asked again only when the repository moved, by Zonewiki's commit or
// one made in a terminal, for the commits since; a reset to an older
// commit reads the history again; a page deleted has no last change.
func TestLastCommitsFollowTheRepository(t *testing.T) {
	t.Parallel()
	lastCommitsFollowTheRepository(t)
}

// TestLastCommitsFollowTheRepository on SQLite.
func TestOnSQLiteLastCommitsFollowTheRepository(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestLastCommitsFollowTheRepository")
	lastCommitsFollowTheRepository(t)
}

// lastCommitsFollowTheRepository: TestLastCommitsFollowTheRepository, on the store in use.
func lastCommitsFollowTheRepository(t *testing.T) {
	cn := lastCommitsWiki(t)
	a, b := writePageSaying(t, cn, "main/a.md", "main/a"), writePageSaying(t, cn, "main/b.md", "main/b")
	if err := storeCommit(t, cn, "bob", "Make a and b", a, b); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		commitPage(t, cn, "main/other.md", "bob", "Update other "+store.Itoa(i))
	}
	commitPage(t, cn, "main/a.md", "alice", "Update a")
	commitPage(t, cn, "main/b.md", "alice", "Update b")
	x3Delete(t, cn, "bob", "Delete other", "main/other.md")
	before, scanned := cn.lastCommitGits.Load(), cn.scannedCommits.Load()
	alice := access.AsUser("alice")
	wantWho(t, "scanned", whoFor(t, cn, alice, "main/a", "main/b"), map[string]string{"main/a": "by alice", "main/b": "by alice"})
	if n := cn.scannedCommits.Load() - scanned; n != 3 {
		t.Errorf("the scan read %d commits, want 3 (the deletion, b, a)", n)
	}
	if n := cn.lastCommitGits.Load() - before; n != 2 {
		t.Errorf("the scan asked git %d times, want 2 (the head, the log)", n)
	}
	asked := func() int64 {
		before := cn.lastCommitGits.Load()
		if cn.WhoChanged(&shared.Req{User: alice}) == nil {
			t.Fatal("not known")
		}
		return cn.lastCommitGits.Load() - before
	}
	if n := asked(); n != 0 {
		t.Errorf("nothing moved: git asked %d times", n)
	}
	commitPage(t, cn, "main/a.md", "bob", "Update a (MCP)"+history.CommitTrailers("Claude", ""))
	x3ByHand(t, cn, "main/b.md", "carol")
	commitPage(t, cn, "main/c.md", "alice", "Update c")
	x3Delete(t, cn, "bob", "Delete b", "main/b.md")
	x3Draft(t, cn, "main/b.md", "# B\n") // there again, never committed
	wantWho(t, "moved", whoFor(t, cn, alice, "main/a", "main/b", "main/c"), map[string]string{
		"main/a": "by bob through Claude", "main/b": "", "main/c": "by alice",
	})
	if n := asked(); n != 0 {
		t.Errorf("seen the moves: git asked %d times", n)
	}
	if storetest.KeptWhole() {
		return // a reset of the history, and a file's time on disk: git's alone
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "main/b.md")); err != nil {
		t.Fatal(err)
	}
	// Back three commits (to bob's assistant's change of a): c is not in
	// git any more, b is alice's again (its file as old as her commit: a
	// checkout makes it newer, and then whose it is isn't said).
	if r := storetest.GitIn(t, cn.Store, place.MainSpaceName, "reset", "-q", "--hard", "HEAD~3"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(b, past, past); err != nil {
		t.Fatal(err)
	}
	scanned = cn.scannedCommits.Load()
	wantWho(t, "reset", whoFor(t, cn, alice, "main/a", "main/b"), map[string]string{"main/a": "by bob through Claude", "main/b": "by alice"})
	if cn.scannedCommits.Load() == scanned {
		t.Error("a reset didn't read the history again")
	}
}
