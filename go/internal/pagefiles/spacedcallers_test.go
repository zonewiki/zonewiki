package pagefiles

import (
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
