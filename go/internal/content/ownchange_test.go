package content

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/store"
)

// ownChangeCommit changes a page and commits it as a terminal would, its
// author "name <email>", with msg.
func ownChangeCommit(t *testing.T, cn *Content, rel, name, email, msg string) {
	t.Helper()
	writePageSaying(t, cn, rel, msg+" "+email)
	if r := cn.RunGit("add", "--", rel); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := cn.RunGit("commit", "-q", "--author", name+" <"+email+">", "-m", msg, "--", rel); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
}

// A commit by hand as "alice <other@x>" is not alice's own: in a conflict
// it is named as another's change, alice's own through Zonewiki is not.
func TestOtherAuthorNamesAHandCommitInTheUsersName(t *testing.T) {
	storeNotYet(t, "a SQLite version carries no author email, so no version is its user's own (history.WrittenFor), and a hand landing has no address of its own; owed b6-8b3h")
	t.Parallel()
	cn := lastCommitsWiki(t)
	at := filepath.Join(cn.Cfg.Data, "p.md")
	commitPage(t, cn, "p.md", "alice", "Update p")
	if got := cn.OtherAuthor(at, "alice"); got != "" {
		t.Errorf("alice's own commit through Zonewiki: %q", got)
	}
	ownChangeCommit(t, cn, "p.md", "alice", "other@x", "by hand")
	if got := cn.OtherAuthor(at, "alice"); got != "alice" {
		t.Errorf("a commit by alice <other@x>, to alice: %q", got)
	}
	ownChangeCommit(t, cn, "p.md", "alice", "alice@zone", "by hand as Zonewiki writes it")
	if got := cn.OtherAuthor(at, "alice"); got != "" {
		t.Errorf("a commit by alice <alice@zone>, to alice: %q", got)
	}
}

// A public wiki's visitor is told a commit's author only for one Zonewiki
// wrote for a visitor (anonymous <anonymous@zone>): not for one by hand as
// "anonymous <other@x>", nor as "alice <other@x>": not as who changed a
// page last, not in its history.
func TestAVisitorIsToldOnlyTheVisitorsAuthor(t *testing.T) {
	storeNotYet(t, "a SQLite version carries no author email, so no version is its user's own (history.WrittenFor), and a hand landing has no address of its own; owed b6-8b3h")
	t.Parallel()
	cn := lastCommitsWiki(t)
	commitPage(t, cn, "v.md", store.Visitor, "Update v")
	ownChangeCommit(t, cn, "a.md", "anonymous", "other@x", "by hand")
	ownChangeCommit(t, cn, "h.md", "alice", "other@x", "by hand")
	wantWho(t, "a visitor", whoFor(t, cn, access.AsUser(store.Visitor), "v", "a", "h"), map[string]string{
		"v": "by anonymous", "a": "", "h": "",
	})
	for rel, want := range map[string]string{"v.md": "anonymous", "a.md": "", "h.md": ""} {
		log, err := cn.PageLog(access.AsUser(store.Visitor), filepath.Join(cn.Cfg.Data, rel))
		if err != nil || len(log) != 1 || log[0].Author != want {
			t.Errorf("%s's history, to a visitor: %+v %v, want the author %q", rel, log, err, want)
		}
	}
	wantWho(t, "alice", whoFor(t, cn, access.AsUser("alice"), "v", "a", "h"), map[string]string{
		"v": "by anonymous", "a": "by anonymous", "h": "by alice",
	})
}

// Undo all of an assistant's run takes the commits Zonewiki wrote for its
// user through that connection: a commit by hand as "alice <other@x>",
// with the same Assistant trailer, is no part of alice's assistant's run.
func TestAnAssistantsRunTakesNoHandCommitInItsUsersName(t *testing.T) {
	storeOnDiskOnly(t, "a commit made by hand with git, under another address")
	t.Parallel()
	cn := moveHistoryContent(t)
	alice := access.AsUser("alice")
	trailers := history.CommitTrailers("Claude", "")
	first := moveCommitText(t, cn, "alice", "a.md", "# A\n", "Create a"+trailers)
	second := moveCommitText(t, cn, "alice", "b.md", "# B\n", "Create b"+trailers)
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "c.md"), []byte("# C\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if r := cn.RunGit("add", "--", "c.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := cn.RunGit("commit", "-q", "--author", "alice <other@x>", "-m", "Create c"+trailers, "--", "c.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	hand := storeHead(t, cn)
	entries, err := cn.WikiChanges(alice, history.ChangesOf{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	offers := cn.UndoOffers(alice, entries, cn.TasksOfChanges(alice, entries, false))
	if got := offers[hand].Session; len(got) != 0 {
		t.Errorf("the hand commit leads a run: %v", got)
	}
	if got := offers[second].Session; len(got) != 2 || got[0] != second || got[1] != first {
		t.Errorf("alice's assistant's run: %v, want %s, %s", got, second, first)
	}
}
