package web

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// While one page of dev can't be read, the pages and lists that show
// Backlinks say to bob, who finds it, that some may be missing, beside the
// links of the others and where there is none, and name no page; to alice,
// who isn't in dev, they are as before. Once it can be read the line is gone.
func TestBacklinksSayAPageThatCantBeRead(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a page's file with a mode")
	wk, do := linksUnreadWeb(t)
	embed := "# Q\n\n[[tasks: list=main/team]]\n"
	wikitest.LandTexts(t, wk, "bob", "Embed", map[string]*string{"zeta/q.md": &embed})
	if w := do("bob", "POST", "/tasks/new-list", map[string][]string{"name": {"team"}}); w.Code != 302 {
		t.Fatalf("new-list: %d %s", w.Code, w.Body)
	}
	unsaid := func(user, target string) string {
		t.Helper()
		w := do(user, "GET", target, nil)
		if w.Code != 200 || strings.Contains(w.Body.String(), "links-unread") {
			t.Errorf("%s's %s: %d, or the line", user, target, w.Code)
		}
		return brokenPastAgo.ReplaceAllString(w.Body.String(), "ago")
	}
	linked := map[string]bool{"/page/zeta/p": true, "/edit/main/p": true, "/tasks?list=team": true, "/page/zeta/q": false, "/edit/zeta/q": false}
	before := map[string]string{}
	for target := range linked {
		before[target] = unsaid("alice", target)
	}
	text := "# Hidden plan\n\n[[/zeta/q]]\n" // of a stamp no entry is kept for
	wikitest.ByHand(t, wk, "dev/f/hush.md", &text)
	shut := filepath.Join(wk.Store.Cfg.Data, "dev", "f", "hush.md")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(shut); err == nil {
		t.Skip("a file of mode 0 is read all the same here")
	}
	for target, links := range linked {
		w, lines := do("bob", "GET", target, nil), 1
		got := w.Body.String()
		if strings.HasPrefix(target, "/page/") {
			lines = 2 // at the page's end, and the right column's copy
		}
		if n := strings.Count(got, linksUnreadLine); w.Code != 200 || n != lines || strings.Contains(got, `class="bl-count"`) != links || strings.Contains(got, ">Backlinks<") != links {
			t.Errorf("bob's %s: %d, %d lines, want %d; its backlinks, want %v", target, w.Code, n, lines, links)
		}
		if strings.Contains(strings.ToLower(got), "hush") {
			t.Errorf("bob's %s names the page", target)
		}
		if now := unsaid("alice", target); now != before[target] {
			t.Errorf("alice's %s changed", target)
		}
	}
	if err := os.Chmod(shut, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := unsaid("bob", "/page/zeta/q"); !strings.Contains(got, ">Backlinks<") {
		t.Error("read again, bob's zeta/q has no backlinks")
	}
}
