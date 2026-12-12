package news

import (
	"os"
	"path/filepath"
	"testing"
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
