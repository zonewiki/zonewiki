package news

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// newsChangeByHand writes text to the page rel and commits it as a terminal
// would, its author "name <email>"; the commit's sha.
func newsChangeByHand(t *testing.T, wk *newsWiki, rel, text, name, email string) string {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	key, inStore, _ := place.StoreOf(place.SpaceStores, rel)
	if r := storetest.GitIn(t, wk.Store, string(key), "commit", "-q", "--author", name+" <"+email+">", "-m", "by hand", "--", inStore); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	return storetest.HeadSHA(t, wk.Store, string(key))
}

// A change is the watcher's own, and no news to them, only when Zonewiki
// wrote it for them (alice <alice@zone>): a commit made by hand as
// "alice <other@x>", or as "alice <alice@leaf>" (Zonewiki's address for
// her from 2026-10-27 to 10-31), is news, as anyone else's.
func TestAChangeIsOnlyOwnAsZonewikiWroteIt(t *testing.T) {
	newsOnDiskOnly(t, "commits made and read with git by hand (RunGit), which only a git repository has")
	t.Parallel()
	wk := newsHistory(t)
	alice := access.AsUser("alice")
	saw := func(sha string) {
		wk.ChangeWatches("alice", func(w *shared.Watched) bool {
			if w.Seen == nil {
				w.Seen = map[string]shared.SeenAt{}
			}
			w.Seen[layouttest.Space("dev", "p")] = shared.SeenAt{At: 1, Sha: sha}
			return true
		})
	}
	seen := newsCommitText(t, wk, "alice", layouttest.Space("dev", "p.md"), "# P\n\none\n", "Create dev/p")
	wk.SetWatch(alice, layouttest.Space("dev", "p"), true)
	saw(seen)
	newsCommitText(t, wk, "alice", layouttest.Space("dev", "p.md"), "# P\n\ntwo\n", "Update dev/p")
	if news := wk.WatchNewsFor(alice, nil); len(news) != 0 {
		t.Fatalf("alice's own change through Zonewiki is news to her: %v", news)
	}
	for _, email := range []string{"other@x", "alice@leaf", ""} {
		saw(storetest.HeadSHA(t, wk.Store, "dev"))
		newsChangeByHand(t, wk, layouttest.Space("dev", "p.md"), "# P\n\n"+email+"\n", "alice", email)
		if news := wk.WatchNewsFor(alice, nil); len(news) != 1 {
			t.Errorf("a commit by alice <%s> is no news to alice: %v", email, news)
		}
		if n, by, _ := changesSince(wk.WatchesOf("alice"), wk.News, alice, layouttest.Space("dev", "p")); n != 1 || by != "alice" {
			t.Errorf("alice <%s>'s change: %d by %q", email, n, by)
		}
	}
}

// "your assistant" is said of an assistant's commit Zonewiki wrote in the
// reader's name, not of one by hand as "alice <other@x>".
func TestYourAssistantIsOnlyZonewikisCommitForTheReader(t *testing.T) {
	t.Parallel()
	wk := testNews(t, nil)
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

// A watcher's own change through Zonewiki is no news to them on every
// store (OwnChange): the SQLite store's version carries her address as
// git's commit does; carol's change is news.
func TestNewsOwnChangeIsNoNewsOnEveryStore(t *testing.T) {
	t.Parallel()
	wk := newsHistory(t)
	alice := access.AsUser("alice")
	seen := newsCommitText(t, wk, "alice", layouttest.Space("dev", "p.md"), "# P\n\none\n", "Create dev/p")
	wk.SetWatch(alice, layouttest.Space("dev", "p"), true)
	wk.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Seen = map[string]shared.SeenAt{layouttest.Space("dev", "p"): {At: 1, Sha: seen}}
		return true
	})
	newsCommitText(t, wk, "alice", layouttest.Space("dev", "p.md"), "# P\n\ntwo\n", "Update dev/p")
	if news := wk.WatchNewsFor(alice, nil); len(news) != 0 {
		t.Errorf("alice's own change is news to her: %v", news)
	}
	newsCommitText(t, wk, "carol", layouttest.Space("dev", "p.md"), "# P\n\nthree\n", "Update dev/p")
	if news := wk.WatchNewsFor(alice, nil); len(news) != 1 {
		t.Errorf("carol's change is no news to alice: %v", news)
	}
}

// A version another co-wrote is no watcher's own: alice's Done of a
// draft bob wrote into is news to her, told as bob's; who made a change
// names its co-writers but the reader.
func TestNewsACoWrittenChangeIsNews(t *testing.T) {
	t.Parallel()
	wk := newsHistory(t)
	alice := access.AsUser("alice")
	seen := newsCommitText(t, wk, "alice", layouttest.Space("dev", "p.md"), "# P\n\none\n", "Create dev/p")
	wk.SetWatch(alice, layouttest.Space("dev", "p"), true)
	wk.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Seen = map[string]shared.SeenAt{layouttest.Space("dev", "p"): {At: 1, Sha: seen}}
		return true
	})
	newsCommitText(t, wk, "alice", layouttest.Space("dev", "p.md"), "# P\n\ntwo\n", "Update dev/p\n\n"+storage.CoWriterTrailer("alice"))
	if news := wk.WatchNewsFor(alice, nil); len(news) != 0 {
		t.Errorf("alice's own change naming herself is news to her: %v", news)
	}
	newsCommitText(t, wk, "alice", layouttest.Space("dev", "p.md"), "# P\n\nthree\n", "Update dev/p\n\n"+storage.CoWriterTrailer("bob"))
	if news := wk.WatchNewsFor(alice, nil); len(news) != 1 {
		t.Errorf("alice's change bob co-wrote is no news to alice: %v", news)
	}
	if n, by, _ := changesSince(wk.WatchesOf("alice"), wk.News, alice, layouttest.Space("dev", "p")); n != 1 || by != "bob" {
		t.Errorf("alice's change bob co-wrote, to alice: %d by %q", n, by)
	}
	for _, c := range []struct {
		c    history.LastCommit
		want string
	}{
		{history.LastCommit{Author: "bob", Email: "bob@zone", With: []string{"alice", "carol"}}, "bob and carol"},
		{history.LastCommit{Author: "alice", Email: "alice@zone", With: []string{"bob"}}, "bob"},
		{history.LastCommit{Author: "alice", Email: "alice@zone", Assistant: "Claude", With: []string{"bob"}}, "your assistant (Claude) and bob"},
		{history.LastCommit{Author: "", With: []string{"bob"}}, "bob"},
	} {
		if got := wk.commitChangedBy(c.c, "alice"); got != c.want {
			t.Errorf("%+v, to alice: %q, want %q", c.c, got, c.want)
		}
	}
}
