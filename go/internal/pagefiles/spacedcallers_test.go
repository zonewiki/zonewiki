package pagefiles

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// R7f: the uploads' rels and links read under SpaceStores, the OneStore
// answers unchanged beside them.

func TestSpacedCallersUploadRel(t *testing.T) {
	dev := place.Place{Kind: place.OfSpace, Name: "dev"}
	task := place.PlaceOfTask("t1")
	for _, c := range []struct {
		l    place.StoreLayout
		p    place.Place
		want string
	}{
		{place.OneStore, place.Everyone(), "_assets/a.png"},
		{place.SpaceStores, place.Everyone(), "main/_assets/a.png"},
		{place.OneStore, dev, "spaces/dev/_assets/a.png"},
		{place.SpaceStores, dev, "dev/_assets/a.png"},
		{place.OneStore, task, "_tasks/files/t1/_assets/a.png"},
		{place.SpaceStores, task, ""}, // a task place has no upload rel: its files' rel is their owner's
		{place.SpaceStores, place.Place{}, ""},
	} {
		if got := UploadRel(c.l, c.p, "a.png"); got != c.want {
			t.Errorf("UploadRel(%v, %v) = %q, want %q", c.l, c.p, got, c.want)
		}
	}
	// The task's address stays: it names no rel.
	if got := UploadAddressURL(task, "a.png"); got != "/uploads/_tasks/t1/a.png" {
		t.Errorf("a task's upload address %q", got)
	}
}

func TestSpacedCallersResolveUpload(t *testing.T) {
	dev := place.Place{Kind: place.OfSpace, Name: "dev"}
	alice := place.Place{Kind: place.OfUser, Name: "alice"}
	for _, c := range []struct {
		p       place.Place
		pageRel string
		href    string
		ok      bool
	}{
		{place.Everyone(), "main/a", "_assets/x.png", true},
		{place.Everyone(), "main/sub/a", "../_assets/x.png", true},
		{place.Everyone(), "main/a", "../_assets/x.png", false}, // above main's folder
		{place.Everyone(), "a", "_assets/x.png", false},         // no page of main's
		{place.Everyone(), "main/a/../x", "_assets/x.png", false},
		{place.Place{Kind: place.OfGuide}, "main/wiki-guide", "_assets/x.png", true},
		{dev, "dev/a", "_assets/x.png", true},
		{dev, "main/a", "_assets/x.png", false},
		{alice, "~/alice/home/a", "_assets/x.png", true},
		{alice, "~/alice/a", "_assets/x.png", false},
		{place.PlaceOfTask("t1"), "main/a", "_assets/x.png", false},
		// a store is its folder as spelled (StoreOf): no other case is it
		{place.Everyone(), "MAIN/a", "_assets/x.png", false},
		{dev, "Dev/a", "_assets/x.png", false},
		{alice, "~/Alice/home/a", "_assets/x.png", false},
		{alice, "~/alice/Home/a", "_assets/x.png", false},
	} {
		name, ok := ResolveUploadIn(place.SpaceStores, c.p, c.pageRel, c.href)
		if ok != c.ok || ok && name != "x.png" {
			t.Errorf("SpaceStores: ResolveUploadIn(%v, %q, %q) = %q, %v; want ok %v", c.p, c.pageRel, c.href, name, ok, c.ok)
		}
		if c.href != "_assets/x.png" {
			continue // a link written from the page's folder: its own, below
		}
		if href, ok := UploadHref(place.SpaceStores, c.p, c.pageRel, "x.png"); ok != c.ok || ok && href != "_assets/x.png" {
			t.Errorf("SpaceStores: UploadHref(%v, %q) = %q, %v; want ok %v", c.p, c.pageRel, href, ok, c.ok)
		}
	}
	// OneStore unchanged: the top is the main space's folder.
	if name, ok := ResolveUploadIn(place.OneStore, place.Everyone(), "a", "_assets/x.png"); !ok || name != "x.png" {
		t.Errorf("OneStore: a main page's upload: %q, %v", name, ok)
	}
	// OneStore folds a space's folder, as PlaceOf does.
	if href, ok := UploadHref(place.OneStore, dev, "Spaces/DEV/a", "x.png"); !ok || href != "_assets/x.png" {
		t.Errorf("OneStore: a folded space folder's upload href: %q, %v", href, ok)
	}
	if got := PageUploadURLIn(place.SpaceStores, dev, "dev/sub/a", "x.png"); got != "../_assets/x.png" {
		t.Errorf("SpaceStores: PageUploadURLIn = %q", got)
	}
}

func TestSpacedCallersNameRefused(t *testing.T) {
	for _, c := range []struct {
		slug       string
		one, split bool // refused
	}{
		{"spaces/~/alice/x", false, true},
		{"~/alice/home/x", true, false},
		{"main/~x", true, true},
		{"~alice/x", true, true},
	} {
		if _, got := NameRefusedIn(place.OneStore, c.slug); got != c.one {
			t.Errorf("OneStore: NameRefusedIn(%q) refused %v, want %v", c.slug, got, c.one)
		}
		if _, got := NameRefusedIn(place.SpaceStores, c.slug); got != c.split {
			t.Errorf("SpaceStores: NameRefusedIn(%q) refused %v, want %v", c.slug, got, c.split)
		}
	}
}

// The disk's walk goes into ~/alice/home and takes its page under
// SpaceStores, where OneStore marks the "~" there misplaced and walks
// neither; spaces/~/alice the other way round. A "~" deeper is marked
// under both.
func TestSpacedCallersWalkPages(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "x.md"), []byte("# X\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		rel      string
		one, spd bool // walked into under OneStore, SpaceStores
	}{
		{"~", false, true},
		{"~/alice/home", false, true},
		{"spaces/~/alice", true, false},
		{"main/~", false, false},
		{"dev/notes", true, true},
	} {
		for _, l := range []struct {
			l    place.StoreLayout
			want bool
		}{{place.OneStore, c.one}, {place.SpaceStores, c.spd}} {
			var marks []string
			err := WalkPagesFolder(l.l, dir, c.rel, path.Base(c.rel), "", func(rel string) { marks = append(marks, rel) })
			if walked := err == nil; walked != l.want || walked == (len(marks) > 0) {
				t.Errorf("%v %s: walked %v (%v), marked %v; want walked %v", l.l == place.SpaceStores, c.rel, walked, err, marks, l.want)
			}
		}
	}
	var pages, marks []string
	page := func(p PageFile) bool { pages = append(pages, p.Slug); return true }
	mark := func(rel string) { marks = append(marks, rel) }
	for _, l := range []place.StoreLayout{place.OneStore, place.SpaceStores} {
		if err := WalkPagesFile(l, filepath.Join(dir, "x.md"), "~/alice/home/x.md", "x.md", "", page, mark); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(pages, []string{"~/alice/home/x"}) || !slices.Equal(marks, []string{"~/alice/home/x.md"}) {
		t.Errorf("~/alice/home/x: pages %v (SpaceStores'), marks %v (OneStore's)", pages, marks)
	}
}
