package wiki

import (
	"strings"
	"testing"
	"zonewiki/internal/content"
	"zonewiki/internal/mdtext"
)

// Not parallel: it lowers the limits every wiki's kept texts are cut to.
func TestBases(t *testing.T) {
	wk := NewWiki()
	oldCount, oldBytes := content.BaseCount, content.BaseBytes
	t.Cleanup(func() { content.BaseCount, content.BaseBytes = oldCount, oldBytes })
	content.BaseCount, content.BaseBytes = 3, 100
	a := wk.KeepBase("a")
	if got, ok := wk.BaseText(a); !ok || got != "a" || a != mdtext.ContentHash("a") {
		t.Fatal("kept")
	}
	wk.KeepBase("b")
	wk.KeepBase("c")
	wk.KeepBase("a") // the most recent again
	wk.KeepBase("d") // b goes, the oldest
	if _, ok := wk.BaseText(mdtext.ContentHash("b")); ok {
		t.Error("b kept past the count")
	}
	for _, s := range []string{"a", "c", "d"} {
		if _, ok := wk.BaseText(mdtext.ContentHash(s)); !ok {
			t.Errorf("%s gone", s)
		}
	}
	wk.KeepBase(strings.Repeat("x", 100)) // past the bytes: all but it go
	if _, ok := wk.BaseText(mdtext.ContentHash("d")); ok {
		t.Error("kept past the bytes")
	}
	if _, ok := wk.BaseText(mdtext.ContentHash(strings.Repeat("x", 100))); !ok {
		t.Error("the newest gone")
	}
	if _, ok := wk.BaseText("0123456789abcdef"); ok {
		t.Error("an unknown hash")
	}
}

// A busy page's saves don't push out the text an editor was given.
func TestGivenBasesOutlastSaves(t *testing.T) {
	t.Parallel()
	wk := NewWiki()
	given := wk.KeepGivenBase("the text an idle editor started from")
	for i := range 2 * content.BaseCount {
		wk.KeepBase(strings.Repeat("x", i))
	}
	if _, ok := wk.BaseText(given); !ok {
		t.Error("given base pushed out by saves")
	}
}
