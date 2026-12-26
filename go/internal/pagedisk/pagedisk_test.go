package pagedisk

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/pagefiles"
)

// ResolvePath follows symlinks as far as the path exists, so RelInside
// refuses what only a symlink, a "..", or an absolute path elsewhere puts
// outside the wiki, and keeps what is inside, a symlink within it too.
func TestResolvedPathsStayInsideTheWiki(t *testing.T) {
	t.Parallel()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "wiki")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{filepath.Join(root, "notes"), outside} {
		if err := os.MkdirAll(d, 0o777); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "notes"), filepath.Join(root, "in")); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[string]string{
		filepath.Join(root, "notes", "a.md"):    "notes/a.md",
		filepath.Join(root, "new", "b", "c.md"): "new/b/c.md",
		filepath.Join(root, "in", "a.md"):       "notes/a.md",
		filepath.Join(root, "x", "..", "y.md"):  "y.md",
		filepath.Join(root, "..wiki", "y.md"):   "..wiki/y.md",
		root + "/notes/../notes/./new.md":       "notes/new.md",
	} {
		rel, ok := pagefiles.RelInside(root, ResolvePath(p))
		if !ok || filepath.ToSlash(rel) != want {
			t.Errorf("RelInside(root, ResolvePath(%s)) = %q, %v, want %q inside", p, rel, ok, want)
		}
	}
	for _, p := range []string{
		filepath.Join(root, "out", "a.md"),
		filepath.Join(root, "out", "new", "a.md"),
		filepath.Join(root, "out"),
		root + "/../outside/a.md",
		root + "/notes/../../outside",
		"/etc/passwd",
		base,
	} {
		if r := ResolvePath(p); func() bool { _, ok := pagefiles.RelInside(root, r); return ok }() {
			t.Errorf("ResolvePath(%s) = %s, inside the wiki", p, r)
		}
	}
	if _, ok := pagefiles.RelInside(root, "notes/a.md"); ok {
		t.Error("a relative path taken as inside")
	}
	if got := ResolvePath("a.md"); got != "a.md" {
		t.Errorf("ResolvePath of a relative name: %q", got)
	}
}

// The disk's walk goes into ~/alice/home and takes its page; a "~"
// anywhere but in the users' folder is marked misplaced and not walked.
func TestSpacedCallersWalkPages(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.md"), []byte("# X\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		rel  string
		want bool // walked into
	}{
		{"~", true},
		{"~/alice/home", true},
		{"spaces/~/alice", false},
		{"main/~", false},
		{"dev/notes", true},
	} {
		var marks []string
		err := WalkPagesFolder(dir, c.rel, path.Base(c.rel), "", func(rel string) { marks = append(marks, rel) })
		if walked := err == nil; walked != c.want || walked == (len(marks) > 0) {
			t.Errorf("%s: walked %v (%v), marked %v; want walked %v", c.rel, walked, err, marks, c.want)
		}
	}
	var pages, marks []string
	page := func(p pagefiles.PageFile) bool { pages = append(pages, p.Slug); return true }
	mark := func(rel string) { marks = append(marks, rel) }
	for _, rel := range []string{"~/alice/home/x.md", "spaces/~/alice/x.md"} {
		if err := WalkPagesFile(filepath.Join(dir, "x.md"), rel, "x.md", "", page, mark); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(pages, []string{"~/alice/home/x"}) || !slices.Equal(marks, []string{"spaces/~/alice/x.md"}) {
		t.Errorf("pages %v, want ~/alice/home/x; marks %v, want spaces/~/alice/x.md", pages, marks)
	}
}
