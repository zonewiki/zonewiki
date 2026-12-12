package news

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/store"
)

// News reads a page's text now through the store, by the pages' name
// rules: a page's file that is a link (here to a file outside the wiki)
// is no page, so Updates names it by its slug and tells nothing of it,
// and a page that is there is read.
func TestNewsReadsNoPageThroughALink(t *testing.T) {
	t.Parallel()
	wk := testNews(t, map[string]string{"a": "# Alpha\n"})
	outside := filepath.Join(t.TempDir(), "x.md")
	if err := os.WriteFile(outside, []byte("# Outside @bob\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(wk.Cfg.Data, "l.md")); err != nil {
		t.Fatal(err)
	}
	if text, ok := wk.pageTextNow("l.md"); ok || text != "" {
		t.Errorf("read through a link: %q", text)
	}
	if title, _ := wk.shownTitle("l"); title == "Outside @bob" {
		t.Errorf("title through a link: %q", title)
	}
	if title, _ := wk.shownTitle("a"); title != "Alpha" {
		t.Errorf("a: %q", title)
	}
	if _, ok := wk.pageTextNow("_tasks/x.json"); ok {
		t.Error("a file that is no page was read")
	}
}

// A mention on a page whose text couldn't be read when its commit was told
// (a folder in its file's place) is kept, not taken as the page gone: the
// next commit tells it, once the page reads. One whose page went is let go.
func TestAMentionOnAPageThatCouldntBeReadIsToldLater(t *testing.T) {
	t.Parallel()
	wk := testNews(t, nil)
	newsWithUsers(t, wk, "alice", "bob")
	p := filepath.Join(wk.Cfg.Data, "x.md")
	if err := os.MkdirAll(p, 0o777); err != nil {
		t.Fatal(err)
	}
	wk.tellMentions("alice", "abc", map[string]string{"x.md": "x", "gone.md": "gone"}, nil)
	if m := wk.WatchesOf("bob").Mentions; len(m) != 0 {
		t.Fatalf("told of a page that couldn't be read: %v", m)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# X\n\n@bob, see this\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.TellCommit(store.Commit{})
	if m := wk.WatchesOf("bob").Mentions["x"]; m.By != "alice" || m.Sha != "abc" {
		t.Errorf("the mention kept isn't told at the next commit: %+v", wk.WatchesOf("bob").Mentions)
	}
	if n := len(wk.mentionsOwed.of); n != 0 {
		t.Errorf("%d mentions still owed", n)
	}
}

// A page whose file can't be looked at (a folder in its place) is no page
// to watch (WatchKey) and its mention isn't shown (MentionsFor), as one
// gone; a page there is both.
func TestAPageThatCantBeLookedAtIsNeitherWatchedNorShown(t *testing.T) {
	t.Parallel()
	wk := testNews(t, map[string]string{"a": "# A\n"})
	newsWithUsers(t, wk, "alice", "bob")
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "b.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	alice := access.AsUser("alice")
	if got := wk.WatchKey(alice, "b", ""); got != "" {
		t.Errorf("WatchKey(b): %q", got)
	}
	if got := wk.WatchKey(alice, "a", ""); got != "a" {
		t.Errorf("WatchKey(a): %q", got)
	}
	wk.ChangeWatches("alice", func(w *content.Watched) bool {
		w.Mentions = map[string]content.PageMention{"a": {At: 1, By: "bob"}, "b": {At: 2, By: "bob"}}
		return true
	})
	var shown []string
	for _, m := range wk.MentionsFor(alice) {
		shown = append(shown, m.Slug)
	}
	if len(shown) != 1 || shown[0] != "a" {
		t.Errorf("mentions shown: %v", shown)
	}
}
