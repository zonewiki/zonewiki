package news

// WatchKey's gate by a page's name on whichever store keeps the wiki
// (Access.PageNamed, as content's since B6.8c3), SQLite too, which keeps
// no page as a file.

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
)

// A page there is watched by its slug on every store; one that isn't
// there, a name no page may have and a page alice doesn't see are none.
func TestAPageIsWatchedOnEveryStore(t *testing.T) {
	t.Parallel()
	wk := testNews(t, map[string]string{"a": "# A\n", "secret/s": "# S\n"})
	newsWithUsers(t, wk, "alice")
	alice := access.AsUser("alice")
	for page, want := range map[string]string{"a": "a", "a.md": "a", "b": "", "_x/a": "", "spaces/~/bob/a": ""} {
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
	seen := newsCommitText(t, wk, "alice", "spaces/dev/p.md", "# P\n\none\n", "Create spaces/dev/p")
	wk.SetWatch(alice, "spaces/dev/p", true)
	wk.ChangeWatches("alice", func(w *content.Watched) bool {
		w.Seen = map[string]content.SeenAt{"spaces/dev/p": {At: 1, Sha: seen}}
		return true
	})
	newsCommitText(t, wk, "bob", "spaces/dev/p.md", "# P\n\ntwo\n", "Update spaces/dev/p")
	if n, by, base := changesSince(wk.WatchesOf("alice"), wk.News, alice, "spaces/dev/p"); n != 1 || by != "bob" || base != seen {
		t.Errorf("news of the page: %d by %q since %q, want 1 by bob since %q", n, by, base, seen)
	}
}
