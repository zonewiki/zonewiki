package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// lastCommitsWiki: a wiki with users (alice, bob) in git, and LastCommits
// starting over in it.
func lastCommitsWiki(t *testing.T, users bool) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	text := ""
	if users {
		text = "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n[user bob]\npassword = " + people.HashPassword("bob-pw") + "\n"
	}
	wk, _ := configWiki(t, text)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	return wk
}

// writePageSaying writes a page whose text is what (each change another).
func writePageSaying(t *testing.T, wk *Wiki, rel, what string) string {
	t.Helper()
	path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("# P\n\n"+what+"\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return path
}

// commitPage changes a page and commits it, by Zonewiki's GitCommit.
func commitPage(t *testing.T, wk *Wiki, rel, user, msg string) string {
	t.Helper()
	path := writePageSaying(t, wk, rel, msg)
	if err := wk.GitCommit(user, msg, path); err != nil {
		t.Fatal(err)
	}
	return path
}

// byHand changes a page and commits it as a terminal would, by author.
func byHand(t *testing.T, wk *Wiki, rel, author string) {
	t.Helper()
	writePageSaying(t, wk, rel, "by hand, "+author)
	if r := wk.RunGit("add", "--", rel); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := wk.RunGit("commit", "-q", "--author", author+" <"+author+"@example.com>", "-m", "by hand", "--", rel); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
}

// whoFor: who changed each page last, as WhoChanged tells user.
func whoFor(t *testing.T, wk *Wiki, user access.Asker, slugs ...string) map[string]string {
	t.Helper()
	by := wk.WhoChanged(&Req{User: user})
	if by == nil {
		t.Fatal("not known")
	}
	out := map[string]string{}
	for _, slug := range slugs {
		st, err := os.Stat(filepath.Join(wk.Cfg.Data, slug+".md"))
		if err != nil {
			t.Fatal(err)
		}
		out[slug] = by(slug, st.ModTime())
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
	wk := lastCommitsWiki(t, true)
	commitPage(t, wk, "p.md", "alice", "Update p")
	commitPage(t, wk, "q.md", "bob", "Update q (MCP)"+history.CommitTrailers("Claude", ""))
	commitPage(t, wk, "r.md", "alice", "Update r (MCP)"+history.CommitTrailers("", ""))
	commitPage(t, wk, "s (MCP).md", "alice", "Update s (MCP)") // a person's: no trailer says an assistant's
	commitPage(t, wk, "z.md", "", "Update z")
	byHand(t, wk, "notes/h.md", "carol")
	commitPage(t, wk, "v.md", store.Visitor, "Update v")
	later := commitPage(t, wk, "later.md", "alice", "Update later")
	writeTestPage(t, wk, "new.md")
	writePageSaying(t, wk, "later.md", "Changed on disk")
	soon := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(later, soon, soon); err != nil {
		t.Fatal(err)
	}
	slugs := []string{"p", "q", "r", "s (MCP)", "z", "notes/h", "v", "later", "new"}
	wantWho(t, "alice", whoFor(t, wk, access.AsUser("alice"), slugs...), map[string]string{
		"p": "by alice", "q": "by bob through Claude", "r": "by alice's assistant", "s (MCP)": "by alice", "z": "",
		"notes/h": "by carol", "v": "by anonymous", "later": "", "new": "",
	})
	wantWho(t, "a visitor", whoFor(t, wk, access.AsUser(store.Visitor), slugs...), map[string]string{
		"p": "", "q": "by an assistant through Claude", "r": "by an assistant", "s (MCP)": "", "z": "",
		"notes/h": "", "v": "by anonymous", "later": "", "new": "",
	})
}

// Without users there is nobody to name: only whether an assistant made it.
func TestWhoChangedWithoutUsers(t *testing.T) {
	t.Parallel()
	wk := lastCommitsWiki(t, false)
	commitPage(t, wk, "p.md", "", "Update p")
	commitPage(t, wk, "q.md", "", "Update q (MCP)"+history.CommitTrailers("Claude", ""))
	byHand(t, wk, "h.md", "carol")
	wantWho(t, "no users", whoFor(t, wk, access.AsUser(""), "p", "q", "h"), map[string]string{
		"p": "", "q": "by an assistant through Claude", "h": "",
	})
}

// The history is read once, and only as far back as the pages need: here
// not the commit that made both pages, since later ones changed each. Then
// git is asked again only when the repository moved, by Zonewiki's commit or
// one made in a terminal, for the commits since; a reset to an older
// commit reads the history again; a page deleted has no last change.
func TestLastCommitsFollowTheRepository(t *testing.T) {
	t.Parallel()
	wk := lastCommitsWiki(t, true)
	a, b := writePageSaying(t, wk, "a.md", "a"), writePageSaying(t, wk, "b.md", "b")
	if err := wk.GitCommit("bob", "Make a and b", a, b); err != nil {
		t.Fatal(err)
	}
	for i := range 20 {
		commitPage(t, wk, "other.md", "bob", "Update other "+store.Itoa(i))
	}
	commitPage(t, wk, "a.md", "alice", "Update a")
	commitPage(t, wk, "b.md", "alice", "Update b")
	if err := os.Remove(filepath.Join(wk.Cfg.Data, "other.md")); err != nil {
		t.Fatal(err)
	}
	if err := wk.GitCommit("bob", "Delete other", filepath.Join(wk.Cfg.Data, "other.md")); err != nil {
		t.Fatal(err)
	}
	before, scanned := wk.LastCommitGits.Load(), wk.ScannedCommits.Load()
	alice := access.AsUser("alice")
	wantWho(t, "scanned", whoFor(t, wk, alice, "a", "b"), map[string]string{"a": "by alice", "b": "by alice"})
	if n := wk.ScannedCommits.Load() - scanned; n != 3 {
		t.Errorf("the scan read %d commits, want 3 (the deletion, b, a)", n)
	}
	if n := wk.LastCommitGits.Load() - before; n != 2 {
		t.Errorf("the scan asked git %d times, want 2 (the head, the log)", n)
	}
	asked := func() int64 {
		before := wk.LastCommitGits.Load()
		if wk.WhoChanged(&Req{User: alice}) == nil {
			t.Fatal("not known")
		}
		return wk.LastCommitGits.Load() - before
	}
	if n := asked(); n != 0 {
		t.Errorf("nothing moved: git asked %d times", n)
	}
	commitPage(t, wk, "a.md", "bob", "Update a (MCP)"+history.CommitTrailers("Claude", ""))
	byHand(t, wk, "b.md", "carol")
	commitPage(t, wk, "c.md", "alice", "Update c")
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	if err := wk.GitCommit("bob", "Delete b", b); err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, wk, "b.md") // there again, never committed
	wantWho(t, "moved", whoFor(t, wk, alice, "a", "b", "c"), map[string]string{
		"a": "by bob through Claude", "b": "", "c": "by alice",
	})
	if n := asked(); n != 0 {
		t.Errorf("seen the moves: git asked %d times", n)
	}
	if err := os.Remove(filepath.Join(wk.Cfg.Data, "b.md")); err != nil {
		t.Fatal(err)
	}
	// Back three commits (to bob's assistant's change of a): c is not in
	// git any more, b is alice's again (its file as old as her commit: a
	// checkout makes it newer, and then whose it is isn't said).
	if r := wk.RunGit("reset", "-q", "--hard", "HEAD~3"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(b, past, past); err != nil {
		t.Fatal(err)
	}
	scanned = wk.ScannedCommits.Load()
	wantWho(t, "reset", whoFor(t, wk, alice, "a", "b"), map[string]string{"a": "by bob through Claude", "b": "by alice"})
	if wk.ScannedCommits.Load() == scanned {
		t.Error("a reset didn't read the history again")
	}
}
