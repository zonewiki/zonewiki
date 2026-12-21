package news

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
)

// News reads a page's text now through the store, by the pages' name
// rules: a page's file that is a link (here to a file outside the wiki)
// is no page, so Updates names it by its slug and tells nothing of it,
// and a page that is there is read.
func TestNewsReadsNoPageThroughALink(t *testing.T) {
	t.Parallel()
	wk := testNews(t, map[string]string{"main/a": "# Alpha\n"})
	outside := filepath.Join(t.TempDir(), "x.md")
	if err := os.WriteFile(outside, []byte("# Outside @bob\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "main"), 0o777); err != nil { // no folder there where the pages aren't files on disk
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(wk.Cfg.Data, "main", "l.md")); err != nil {
		t.Fatal(err)
	}
	if text, ok := wk.pageTextNow("main/l.md"); ok || text != "" {
		t.Errorf("read through a link: %q", text)
	}
	if title, _ := wk.shownTitle("main/l"); title == "Outside @bob" {
		t.Errorf("title through a link: %q", title)
	}
	if title, _ := wk.shownTitle("main/a"); title != "Alpha" {
		t.Errorf("a: %q", title)
	}
	if _, ok := wk.pageTextNow(layouttest.Tasks(layouttest.Main, "x.json")); ok {
		t.Error("a file that is no page was read")
	}
}

// A page whose file can't be looked at (a folder in its place) is no page
// to watch (WatchKey) and its mention isn't shown (MentionsFor), as one
// gone; a page there is both.
func TestAPageThatCantBeLookedAtIsNeitherWatchedNorShown(t *testing.T) {
	newsOnDiskOnly(t, "a folder in a page's file's place, and WatchKey judges a page by its file's path (SafePath), which a store with no files never gives")
	t.Parallel()
	wk := testNews(t, map[string]string{"main/a": "# A\n"})
	newsWithUsers(t, wk, "alice", "bob")
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "main", "b.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	alice := access.AsUser("alice")
	if got := wk.WatchKey(alice, "main/b", ""); got != "" {
		t.Errorf("WatchKey(b): %q", got)
	}
	if got := wk.WatchKey(alice, "main/a", ""); got != "main/a" {
		t.Errorf("WatchKey(a): %q", got)
	}
	wk.ChangeWatches("alice", func(w *shared.Watched) bool {
		w.Mentions = map[string]shared.PageMention{"main/a": {At: 1, By: "bob"}, "main/b": {At: 2, By: "bob"}}
		return true
	})
	var shown []string
	for _, m := range wk.MentionsFor(alice) {
		shown = append(shown, m.Slug)
	}
	if len(shown) != 1 || shown[0] != "main/a" {
		t.Errorf("mentions shown: %v", shown)
	}
}
