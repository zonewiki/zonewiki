package pagefiles

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
)

// A name a person may have typed is refused with what is wrong with it
// (a device's name, a ':', a "~" outside the users' folder); a plain name,
// and a "~" where the users' folder is, are not.
func TestNameRefused(t *testing.T) {
	t.Parallel()
	tilde := func(slug string) string {
		return msgPageNameTilde.With(slug, place.OneStore.UserFolder("<name>")).String()
	}
	for _, c := range []struct{ slug, want string }{
		{"con", msgPageNameDevice.With("con").String()},
		{"notes/NUL.md", msgPageNameDevice.With("NUL.md").String()},
		{"notes/a:b", msgPageNameColon.With("a:b").String()},
		{"spaces/~alice/x", tilde("spaces/~alice/x")},
		{"notes/~x", tilde("notes/~x")},
		{"spaces/~/alice/~x", tilde("spaces/~/alice/~x")},
		{"spaces/~/alice/~", tilde("spaces/~/alice/~")}, // "~" placed only right after spaces/
	} {
		why, ok := NameRefusedIn(place.OneStore, c.slug)
		if got := why.String(); !ok || got != c.want {
			t.Errorf("NameRefused(%q) = %q, %v, want %q", c.slug, got, ok, c.want)
		}
	}
	if !strings.Contains(tilde("x"), `"~"`) || !strings.Contains(msgPageNameDevice.With("con").String(), `"con"`) {
		t.Error("the refusals don't name what they refuse")
	}
	for _, slug := range []string{"notes/a", "spaces/~/alice/x", "console", "a/com10", "lpt"} {
		if why, ok := NameRefusedIn(place.OneStore, slug); ok {
			t.Errorf("NameRefused(%q) refused: %q", slug, why.String())
		}
	}
}

// What SafePath refuses is told as a refusal of a bad request: a name a
// person may have typed with its own reason, any other (a folder of
// Zonewiki's own, a hidden one) as a hidden folder, its name quoted or
// as Go quotes it.
func TestUnsafeRefusal(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		quoted bool
		want   string
	}{
		{"_x/a", false, "“_x/a”: pages can't go in folders starting with '_' or '.'"},
		{".git/a\n", true, `".git/a\n": pages can't go in folders starting with '_' or '.'`},
		{"aux", false, msgPageNameDevice.With("aux").String()},
		{"a:b", true, msgPageNameColon.With("a:b").String()},
	} {
		err := UnsafeRefusal(place.OneStore, c.name, c.quoted)
		r, ok := refusal.RefusalOf(err)
		if !ok || r.Kind != refusal.RefusedInvalid {
			t.Errorf("UnsafeRefusal(%q) = %v, not a refusal of a bad request", c.name, err)
			continue
		}
		if got := r.Text(); got != c.want {
			t.Errorf("UnsafeRefusal(%q, %v) says %q, want %q", c.name, c.quoted, got, c.want)
		}
	}
}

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
		rel, ok := RelInside(root, ResolvePath(p))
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
		if r := ResolvePath(p); func() bool { _, ok := RelInside(root, r); return ok }() {
			t.Errorf("ResolvePath(%s) = %s, inside the wiki", p, r)
		}
	}
	if _, ok := RelInside(root, "notes/a.md"); ok {
		t.Error("a relative path taken as inside")
	}
	if got := ResolvePath("a.md"); got != "a.md" {
		t.Errorf("ResolvePath of a relative name: %q", got)
	}
}

// A title with a line break in it (any of mdtext's, \u2028 too) is refused
// as a bad request, since it would be a title and lines of its own; one
// line is a title, spaces and all.
func TestTitleRefused(t *testing.T) {
	t.Parallel()
	for _, title := range []string{"a\nb", "a\r\nb", "a\u2028b"} {
		r, ok := refusal.RefusalOf(TitleRefused(title))
		if !ok || r.Kind != refusal.RefusedInvalid || r.Text() != msgPageTitleLines.With().String() {
			t.Errorf("TitleRefused(%q) = %v, want %q", title, r, msgPageTitleLines.With().String())
		}
	}
	for _, title := range []string{"Soup", "Soup and bread  ", ""} {
		if err := TitleRefused(title); err != nil {
			t.Errorf("TitleRefused(%q) = %v, want nil", title, err)
		}
	}
}
