package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
)

func mergeWiki(t *testing.T) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	wk.cfg.GitEnabled = true
	return wk
}

func TestMergeText(t *testing.T) {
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
		got, clean, err := wk.mergeText(c.base, c.theirs, c.mine, "bob")
		if err != nil || got != c.want || clean != c.clean {
			t.Errorf("%s: %q %v %v", c.name, got, clean, err)
		}
	}
	// Its temporary files go.
	if entries, _ := os.ReadDir(filepath.Join(wk.cfg.Data, ".zone", "tmp")); len(entries) != 0 {
		t.Errorf("left %d files", len(entries))
	}
	wk.cfg.GitEnabled = false
	if _, _, err := wk.mergeText(base, base, base, "bob"); err != errNoMerge {
		t.Errorf("without git: %v", err)
	}
}

func TestBases(t *testing.T) {
	wk := newWiki()
	oldCount, oldBytes := baseCount, baseBytes
	t.Cleanup(func() { baseCount, baseBytes = oldCount, oldBytes })
	baseCount, baseBytes = 3, 100
	a := wk.keepBase("a")
	if got, ok := wk.baseText(a); !ok || got != "a" || a != mdtext.ContentHash("a") {
		t.Fatal("kept")
	}
	wk.keepBase("b")
	wk.keepBase("c")
	wk.keepBase("a") // the most recent again
	wk.keepBase("d") // b goes, the oldest
	if _, ok := wk.baseText(mdtext.ContentHash("b")); ok {
		t.Error("b kept past the count")
	}
	for _, s := range []string{"a", "c", "d"} {
		if _, ok := wk.baseText(mdtext.ContentHash(s)); !ok {
			t.Errorf("%s gone", s)
		}
	}
	wk.keepBase(strings.Repeat("x", 100)) // past the bytes: all but it go
	if _, ok := wk.baseText(mdtext.ContentHash("d")); ok {
		t.Error("kept past the bytes")
	}
	if _, ok := wk.baseText(mdtext.ContentHash(strings.Repeat("x", 100))); !ok {
		t.Error("the newest gone")
	}
	if _, ok := wk.baseText("0123456789abcdef"); ok {
		t.Error("an unknown hash")
	}
}

// A busy page's saves don't push out the text an editor was given.
func TestGivenBasesOutlastSaves(t *testing.T) {
	wk := newWiki()
	given := wk.keepGivenBase("the text an idle editor started from")
	for i := range 2 * baseCount {
		wk.keepBase(strings.Repeat("x", i))
	}
	if _, ok := wk.baseText(given); !ok {
		t.Error("given base pushed out by saves")
	}
}

// A git that doesn't start is an error, not a conflict with no text.
func TestMergeTextWithoutAGitThatRuns(t *testing.T) {
	wk := mergeWiki(t)
	t.Setenv("PATH", t.TempDir())
	if _, _, err := wk.mergeText("a\n", "b\n", "c\n", "bob"); err == nil {
		t.Error("no error")
	}
}
