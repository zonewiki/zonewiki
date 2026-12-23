package pagefiles

import (
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// R7f: the uploads' rels and links read under SpaceStores.

func TestSpacedCallersUploadRel(t *testing.T) {
	dev := place.Place{Kind: place.OfSpace, Name: "dev"}
	task := place.PlaceOfTask("t1")
	for _, c := range []struct {
		p    place.Place
		want string
	}{
		{place.Everyone(), "main/_assets/a.png"},
		{dev, "dev/_assets/a.png"},
		{task, ""}, // a task place has no upload rel: its files' rel is their owner's
		{place.Place{}, ""},
	} {
		if got := UploadRel(place.SpaceStores, c.p, "a.png"); got != c.want {
			t.Errorf("UploadRel(%v) = %q, want %q", c.p, got, c.want)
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
		{dev, "devx/a", "_assets/x.png", false}, // a folder that only begins like dev's
		{alice, "~/alice/journal/a", "_assets/x.png", false},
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
	if got := PageUploadURLIn(place.SpaceStores, dev, "dev/sub/a", "x.png"); got != "../_assets/x.png" {
		t.Errorf("SpaceStores: PageUploadURLIn = %q", got)
	}
}

func TestSpacedCallersNameRefused(t *testing.T) {
	for _, c := range []struct {
		slug    string
		refused bool
	}{
		{"spaces/~/alice/x", true},
		{"~/alice/home/x", false},
		{"main/~x", true},
		{"~alice/x", true},
	} {
		if _, got := NameRefusedIn(place.SpaceStores, c.slug); got != c.refused {
			t.Errorf("NameRefusedIn(%q) refused %v, want %v", c.slug, got, c.refused)
		}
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
		err := WalkPagesFolder(place.SpaceStores, dir, c.rel, path.Base(c.rel), "", func(rel string) { marks = append(marks, rel) })
		if walked := err == nil; walked != c.want || walked == (len(marks) > 0) {
			t.Errorf("%s: walked %v (%v), marked %v; want walked %v", c.rel, walked, err, marks, c.want)
		}
	}
	var pages, marks []string
	page := func(p PageFile) bool { pages = append(pages, p.Slug); return true }
	mark := func(rel string) { marks = append(marks, rel) }
	for _, rel := range []string{"~/alice/home/x.md", "spaces/~/alice/x.md"} {
		if err := WalkPagesFile(place.SpaceStores, filepath.Join(dir, "x.md"), rel, "x.md", "", page, mark); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(pages, []string{"~/alice/home/x"}) || !slices.Equal(marks, []string{"spaces/~/alice/x.md"}) {
		t.Errorf("pages %v, want ~/alice/home/x; marks %v, want spaces/~/alice/x.md", pages, marks)
	}
}
