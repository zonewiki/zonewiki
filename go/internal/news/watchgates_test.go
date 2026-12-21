package news

// WatchKey's gate by a page's name on whichever store keeps the wiki
// (Access.PageNamed, as content's since B6.8c3), SQLite too, which keeps
// no page as a file.

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
)

// A page there is watched by its slug on every store; one that isn't
// there, a name no page may have and a page alice doesn't see are none.
func TestAPageIsWatchedOnEveryStore(t *testing.T) {
	t.Parallel()
	wk := testNews(t, map[string]string{"main/a": "# A\n", "main/secret/s": "# S\n", layouttest.Own("bob", "s"): "# S\n"})
	newsWithUsers(t, wk, "alice", "bob")
	alice := access.AsUser("alice")
	if got := wk.WatchKey(access.AsUser("bob"), layouttest.Own("bob", "s"), ""); got != layouttest.Own("bob", "s") {
		t.Fatalf("bob's own page: %q, want it watched", got)
	}
	// bob's page is there but alice can't see it: no key, as for a page
	// that isn't there.
	for page, want := range map[string]string{"main/a": "main/a", "main/a.md": "main/a", "main/b": "", "main/_x/a": "", layouttest.Own("bob", "a"): "", layouttest.Own("bob", "s"): ""} {
		if got := wk.WatchKey(alice, page, ""); got != want {
			t.Errorf("WatchKey(%q): %q, want %q", page, got, want)
		}
	}
}

// A watched page's news (changesSince) is read from its history on every
// store: bob's change since alice looked is told, by him, and the version
// she saw is the base.
func TestAWatchedPagesNewsIsToldOnEveryStore(t *testing.T) {
	t.Parallel()
	wk := newsHistory(t)
	alice := access.AsUser("alice")
	seen := newsCommitText(t, wk, "alice", layouttest.Space("dev", "p.md"), "# P\n\none\n", "Create dev/p")
	wk.SetWatch(alice, layouttest.Space("dev", "p"), true)
	wk.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Seen = map[string]shared.SeenAt{layouttest.Space("dev", "p"): {At: 1, Sha: seen}}
		return true
	})
	newsCommitText(t, wk, "bob", layouttest.Space("dev", "p.md"), "# P\n\ntwo\n", "Update dev/p")
	if n, by, base := changesSince(wk.WatchesOf("alice"), wk.News, alice, layouttest.Space("dev", "p")); n != 1 || by != "bob" || base != seen {
		t.Errorf("news of the page: %d by %q since %q, want 1 by bob since %q", n, by, base, seen)
	}
}
