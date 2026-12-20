package news

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// watchSpacedHead: the newest version of the store key's repository.
func watchSpacedHead(t *testing.T, wk *newsWiki, key string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(wk.Cfg.Data, key), "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

// On two roots a watched page of dev has news for alice once bob changed
// it: Updates (WatchedShown) shows its row, told as bob's, its diff from
// what she saw; Changes marks dev's row new; once she looked, it is read.
// Carol, who isn't in dev, has no news of it, though she watches it.
func TestWatchSpacedDevsPageHasNewsForItsWatchers(t *testing.T) {
	wk := testNewsOn(t, map[string]string{"main/a": "# A\n", "dev/x": "# X\n"}, []storage.StoreKey{"main", "dev"})
	newsWithGroups(t, wk, nil, "alice:dev", "bob:dev", "carol")
	alice, carol := access.AsUser("alice"), access.AsUser("carol")
	seen := watchSpacedHead(t, wk, "dev")
	for _, name := range []string{"alice", "carol"} {
		wk.ChangeWatches(name, func(w *shared.Watched) bool {
			w.Watch = map[string]int64{"dev/x": 1}
			w.Seen = map[string]shared.SeenAt{"dev/x": {At: 1, Sha: seen}}
			return true
		})
	}
	newsCommitText(t, wk, "bob", "dev/x.md", "# X\n\nbob's\n", "Update dev/x")
	head := watchSpacedHead(t, wk, "dev")
	news := wk.WatchNewsFor(alice, nil)
	if c, ok := news["dev/x"]; !ok || len(news) != 1 || c.Sha != head {
		t.Fatalf("alice's news: %+v; want dev/x at %s", news, head)
	}
	shown, more := wk.WatchedShown(&shared.Req{User: alice})
	if len(shown) != 1 || more != 0 || shown[0].Slug != "dev/x" || shown[0].By != "bob" || shown[0].Changes != 1 ||
		shown[0].DiffHref != "/diff/dev/x/"+history.ShortID(head) {
		t.Errorf("alice's Updates: %+v, %d more", shown, more)
	}
	if n, by, base := changesSince(wk.WatchesOf("alice"), wk.News, alice, "dev/x"); n != 1 || by != "bob" || base != seen {
		t.Errorf("what changed on dev/x since alice looked: %d by %q from %q; want 1 by bob from %s", n, by, base, seen)
	}
	rows, err := wk.WikiChanges(alice, history.ChangesOf{}, 10)
	if err != nil || len(rows) == 0 || rows[0].Sha != (storage.VersionAt{Store: "dev", ID: storage.Version(head)}) {
		t.Fatalf("alice's Changes: %+v, %v; want dev's %s first", rows, err, head)
	}
	if fresh := wk.FreshFor(alice, news); fresh == nil || !fresh(rows[0]) {
		t.Error("alice's Changes: bob's change of dev/x isn't marked new")
	}
	if news := wk.WatchNewsFor(carol, nil); len(news) != 0 {
		t.Errorf("carol, not in dev, has news of it: %+v", news)
	}
	if shown, _ := wk.WatchedShown(&shared.Req{User: carol}); len(shown) != 0 {
		t.Errorf("carol's Updates shows dev's page: %+v", shown)
	}
	wk.LookedAt(&shared.Req{User: alice}, "dev/x")
	if news := wk.WatchNewsFor(alice, nil); len(news) != 0 {
		t.Errorf("alice's news after she looked at dev/x: %+v", news)
	}
}
