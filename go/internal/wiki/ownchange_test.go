package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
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
