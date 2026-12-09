package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/content"
	"zonewiki/internal/mdtext"
)

func mergeWiki(t *testing.T) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	return wk
}

func TestMergeText(t *testing.T) {
	t.Parallel()
	wk := mergeWiki(t)
	base := "# Plans\n\n## One\n\nFirst.\n\n## Two\n\nSecond.\n"
	for _, c := range []struct {
		name, base, theirs, mine, want string
		clean                          bool
	}{
		{"different sections", base,
			strings.Replace(base, "First.", "First, by Bob.", 1),
			strings.Replace(base, "Second.", "Second, by Alice.", 1),
			"# Plans\n\n## One\n\nFirst, by Bob.\n\n## Two\n\nSecond, by Alice.\n", true},
		{"the same change on both sides", base,
			strings.Replace(base, "First.", "Same.", 1), strings.Replace(base, "First.", "Same.", 1),
			strings.Replace(base, "First.", "Same.", 1), true},
		{"mine only", base, base, base + "\nMore.\n", base + "\nMore.\n", true},
		{"no final newline", "a\nb\nc", "A\nb\nc", "a\nb\nC", "A\nb\nC", true},
		{"empty base", "", "", "New.\n", "New.\n", true},
		{"the same line", base,
			strings.Replace(base, "First.", "Bob's.", 1), strings.Replace(base, "First.", "Alice's.", 1),
			"# Plans\n\n## One\n\n<<<<<<< yours\nAlice's.\n=======\nBob's.\n>>>>>>> bob\n\n## Two\n\nSecond.\n", false},
	} {
		got, clean, err := wk.MergeText(c.base, c.theirs, c.mine, "bob")
		if err != nil || got != c.want || clean != c.clean {
			t.Errorf("%s: %q %v %v", c.name, got, clean, err)
		}
	}
	// Its temporary files go.
	if entries, _ := os.ReadDir(filepath.Join(wk.Cfg.Data, ".zone", "tmp")); len(entries) != 0 {
		t.Errorf("left %d files", len(entries))
	}
	wk.Cfg.GitEnabled = false
	if _, _, err := wk.MergeText(base, base, base, "bob"); err != content.ErrNoMerge {
		t.Errorf("without git: %v", err)
	}
}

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

// A git that doesn't start is an error, not a conflict with no text.
func TestMergeTextWithoutAGitThatRuns(t *testing.T) {
	wk := mergeWiki(t)
	t.Setenv("PATH", t.TempDir())
	if _, _, err := wk.MergeText("a\n", "b\n", "c\n", "bob"); err == nil {
		t.Error("no error")
	}
}
