package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
)

// ownChangeByHand writes text to the page rel and commits it as a terminal
// would, its author "name <email>"; the commit's sha.
func ownChangeByHand(t *testing.T, wk *Wiki, rel, text, name, email string) string {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if r := wk.RunGit("commit", "-q", "--author", name+" <"+email+">", "-m", "by hand", "--", rel); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return headOf(t, wk)
}

// A change is the watcher's own, and no news to them, only when Zonewiki
// wrote it for them (alice <alice@zone>): a commit made by hand as
// "alice <other@x>", or as "alice <alice@leaf>" (Zonewiki's address for
// her from 2026-10-27 to 10-31), is news, as anyone else's.
func TestAChangeIsOnlyOwnAsZonewikiWroteIt(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice := access.AsUser("alice")
	saw := func(sha string) {
		wk.ChangeWatches("alice", func(w *Watched) bool {
			if w.Seen == nil {
				w.Seen = map[string]SeenAt{}
			}
			w.Seen["spaces/dev/p"] = SeenAt{At: 1, Sha: sha}
			return true
		})
	}
	seen := commitText(t, wk, "alice", "spaces/dev/p.md", "# P\n\none\n", "Create spaces/dev/p")
	wk.SetWatch(alice, "spaces/dev/p", true)
	saw(seen)
	commitText(t, wk, "alice", "spaces/dev/p.md", "# P\n\ntwo\n", "Update spaces/dev/p")
	if news := wk.WatchNewsFor(alice, nil); len(news) != 0 {
		t.Fatalf("alice's own change through Zonewiki is news to her: %v", news)
	}
	for _, email := range []string{"other@x", "alice@leaf", ""} {
		saw(headOf(t, wk))
		ownChangeByHand(t, wk, "spaces/dev/p.md", "# P\n\n"+email+"\n", "alice", email)
		if news := wk.WatchNewsFor(alice, nil); len(news) != 1 {
			t.Errorf("a commit by alice <%s> is no news to alice: %v", email, news)
		}
		if n, by, _ := changesSince(wk.WatchesOf("alice"), wk, alice, "spaces/dev/p"); n != 1 || by != "alice" {
			t.Errorf("alice <%s>'s change: %d by %q", email, n, by)
		}
	}
}

// "your assistant" is said of an assistant's commit Zonewiki wrote in the
// reader's name, not of one by hand as "alice <other@x>".
func TestYourAssistantIsOnlyZonewikisCommitForTheReader(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	for email, want := range map[string]string{
		"alice@zone": "your assistant (Claude)",
		"other@x":    "alice's assistant (Claude)",
		"":           "alice's assistant (Claude)",
	} {
		c := history.LastCommit{Author: "alice", Email: email, Assistant: "Claude"}
		if got := wk.commitChangedBy(c, "alice"); got != want {
			t.Errorf("an assistant's commit by alice <%s>, to alice: %q, want %q", email, got, want)
		}
	}
}

// Undo all of an assistant's run takes the commits Zonewiki wrote for its
// user through that connection: a commit by hand as "alice <other@x>",
// with the same Assistant trailer, is no part of alice's assistant's run.
func TestAnAssistantsRunTakesNoHandCommitInItsUsersName(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice := access.AsUser("alice")
	trailers := history.CommitTrailers("Claude", "")
	first := commitText(t, wk, "alice", "a.md", "# A\n", "Create a"+trailers)
	second := commitText(t, wk, "alice", "b.md", "# B\n", "Create b"+trailers)
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, "c.md"), []byte("# C\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if r := wk.RunGit("add", "--", "c.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := wk.RunGit("commit", "-q", "--author", "alice <other@x>", "-m", "Create c"+trailers, "--", "c.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	hand := headOf(t, wk)
	entries, err := wk.WikiChanges(alice, ChangesOf{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	offers := wk.UndoOffers(alice, entries, wk.TasksOfChanges(alice, entries, false))
	if got := offers[hand].Session; len(got) != 0 {
		t.Errorf("the hand commit leads a run: %v", got)
	}
	if got := offers[second].Session; len(got) != 2 || got[0] != second || got[1] != first {
		t.Errorf("alice's assistant's run: %v, want %s, %s", got, second, first)
	}
}
