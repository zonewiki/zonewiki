package wiki

import (
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pages"
)

// Not parallel: it lowers the limits every wiki's kept texts are cut to.
func TestBases(t *testing.T) {
	wk := NewWiki()
	oldCount, oldBytes := pages.BaseCount, pages.BaseBytes
	t.Cleanup(func() { pages.BaseCount, pages.BaseBytes = oldCount, oldBytes })
	pages.BaseCount, pages.BaseBytes = 3, 100
	a := wk.Pages.KeepBase("a")
	if got, ok := wk.Pages.BaseText(a); !ok || got != "a" || a != mdtext.ContentHash("a") {
		t.Fatal("kept")
	}
	wk.Pages.KeepBase("b")
	wk.Pages.KeepBase("c")
	wk.Pages.KeepBase("a") // the most recent again
	wk.Pages.KeepBase("d") // b goes, the oldest
	if _, ok := wk.Pages.BaseText(mdtext.ContentHash("b")); ok {
		t.Error("b kept past the count")
	}
	for _, s := range []string{"a", "c", "d"} {
		if _, ok := wk.Pages.BaseText(mdtext.ContentHash(s)); !ok {
			t.Errorf("%s gone", s)
		}
	}
	wk.Pages.KeepBase(strings.Repeat("x", 100)) // past the bytes: all but it go
	if _, ok := wk.Pages.BaseText(mdtext.ContentHash("d")); ok {
		t.Error("kept past the bytes")
	}
	if _, ok := wk.Pages.BaseText(mdtext.ContentHash(strings.Repeat("x", 100))); !ok {
		t.Error("the newest gone")
	}
	if _, ok := wk.Pages.BaseText("0123456789abcdef"); ok {
		t.Error("an unknown hash")
	}
}

// A busy page's saves don't push out the text an editor was given.
func TestGivenBasesOutlastSaves(t *testing.T) {
	t.Parallel()
	wk := NewWiki()
	given := wk.Pages.KeepGivenBase("the text an idle editor started from")
	for i := range 2 * pages.BaseCount {
		wk.Pages.KeepBase(strings.Repeat("x", i))
	}
	if _, ok := wk.Pages.BaseText(given); !ok {
		t.Error("given base pushed out by saves")
	}
}
