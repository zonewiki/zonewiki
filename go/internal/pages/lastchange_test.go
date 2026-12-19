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
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// lastCommitsWiki: a wiki with users (alice, bob) in git, and LastCommits
// starting over in it.
func lastCommitsWiki(t *testing.T) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	cn.Cfg.Caps.History = true
	cn.GitSetup()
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
	if store.OpenerInUse() != nil {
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
	if r := cn.RunGit("add", "--", rel); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := cn.RunGit("commit", "-q", "--author", author+" <"+author+"@example.com>", "-m", "by hand", "--", rel); r.Code != 0 {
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
	cn := lastCommitsWiki(t)
	commitPage(t, cn, "p.md", "alice", "Update p")
	commitPage(t, cn, "q.md", "bob", "Update q (MCP)"+history.CommitTrailers("Claude", ""))
	commitPage(t, cn, "r.md", "alice", "Update r (MCP)"+history.CommitTrailers("", ""))
	commitPage(t, cn, "s (MCP).md", "alice", "Update s (MCP)") // a person's: no trailer says an assistant's
	commitPage(t, cn, "z.md", "", "Update z")
	commitPage(t, cn, "y.md", "", "Update y (MCP)"+history.CommitTrailers("Claude", "")) // from before users
	x3ByHand(t, cn, "notes/h.md", "carol")
	commitPage(t, cn, "v.md", store.Visitor, "Update v")
	commitPage(t, cn, "c.md", "bob", "Update c (MCP)\n\n"+history.CommitTrailers("Claude", "")[2:]+"\n"+storage.CoWriterTrailer("carol"))
	commitPage(t, cn, "d.md", "bob", "Update d (MCP)\n\n"+history.CommitTrailers("Claude", "")[2:]+"\n"+storage.CoWriterTrailer("bob")+"\n"+storage.CoWriterTrailer("carol"))
	x3Draft(t, cn, "new.md", "# New\n")
	slugs := []string{"p", "q", "r", "s (MCP)", "z", "y", "notes/h", "v", "c", "d", "new"}
	toAlice := map[string]string{
		"p": "by alice", "q": "by bob through Claude", "r": "by alice's assistant", "s (MCP)": "by alice", "z": "", "y": "by an assistant through Claude",
		"notes/h": "by carol", "v": "by anonymous", "c": "by bob through Claude and carol", "d": "by bob through Claude and carol", "new": "",
	}
	toVisitor := map[string]string{
		"p": "", "q": "by an assistant through Claude", "r": "by an assistant", "s (MCP)": "", "z": "", "y": "by an assistant through Claude",
		"notes/h": "", "v": "by anonymous", "c": "by an assistant through Claude", "d": "by an assistant through Claude", "new": "",
	}
	// A file changed on disk since its commit (by its mtime) is git's
	// alone: whose that change is isn't known.
	if store.OpenerInUse() == nil {
		later := commitPage(t, cn, "later.md", "alice", "Update later")
		writePageSaying(t, cn, "later.md", "Changed on disk")
		soon := time.Now().Add(5 * time.Second)
		if err := os.Chtimes(later, soon, soon); err != nil {
			t.Fatal(err)
		}
		slugs = append(slugs, "later")
		toAlice["later"], toVisitor["later"] = "", ""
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
	commitPage(t, cn, "p.md", "", "Update p")
	commitPage(t, cn, "q.md", "", "Update q (MCP)"+history.CommitTrailers("Claude", ""))
	x3ByHand(t, cn, "h.md", "carol")
	cn.Settings().Users = nil
	wantWho(t, "no users", whoFor(t, cn, access.AsUser("alice"), "p", "q", "h"), map[string]string{
		"p": "", "q": "by an assistant through Claude", "h": "by carol",
	})
}

// The history is read once, and only as far back as the pages need: here
// not the commit that made both pages, since later ones changed each. Then
// git is asked again only when the repository moved, by Zonewiki's commit or
// one made in a terminal, for the commits since; a reset to an older
// commit reads the history again; a page deleted has no last change.
func TestLastCommitsFollowTheRepository(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	a, b := writePageSaying(t, cn, "a.md", "a"), writePageSaying(t, cn, "b.md", "b")
	if err := storeCommit(t, cn, "bob", "Make a and b", a, b); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		commitPage(t, cn, "other.md", "bob", "Update other "+store.Itoa(i))
	}
	commitPage(t, cn, "a.md", "alice", "Update a")
	commitPage(t, cn, "b.md", "alice", "Update b")
	x3Delete(t, cn, "bob", "Delete other", "other.md")
	before, scanned := cn.lastCommitGits.Load(), cn.scannedCommits.Load()
	alice := access.AsUser("alice")
	wantWho(t, "scanned", whoFor(t, cn, alice, "a", "b"), map[string]string{"a": "by alice", "b": "by alice"})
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
	commitPage(t, cn, "a.md", "bob", "Update a (MCP)"+history.CommitTrailers("Claude", ""))
	x3ByHand(t, cn, "b.md", "carol")
	commitPage(t, cn, "c.md", "alice", "Update c")
	x3Delete(t, cn, "bob", "Delete b", "b.md")
	x3Draft(t, cn, "b.md", "# B\n") // there again, never committed
	wantWho(t, "moved", whoFor(t, cn, alice, "a", "b", "c"), map[string]string{
		"a": "by bob through Claude", "b": "", "c": "by alice",
	})
	if n := asked(); n != 0 {
		t.Errorf("seen the moves: git asked %d times", n)
	}
	if store.OpenerInUse() != nil {
		return // a reset of the history, and a file's time on disk: git's alone
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "b.md")); err != nil {
		t.Fatal(err)
	}
	// Back three commits (to bob's assistant's change of a): c is not in
	// git any more, b is alice's again (its file as old as her commit: a
	// checkout makes it newer, and then whose it is isn't said).
	if r := cn.RunGit("reset", "-q", "--hard", "HEAD~3"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(b, past, past); err != nil {
		t.Fatal(err)
	}
	scanned = cn.scannedCommits.Load()
	wantWho(t, "reset", whoFor(t, cn, alice, "a", "b"), map[string]string{"a": "by bob through Claude", "b": "by alice"})
	if cn.scannedCommits.Load() == scanned {
		t.Error("a reset didn't read the history again")
	}
}
