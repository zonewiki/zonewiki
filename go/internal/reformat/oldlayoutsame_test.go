package reformat

// The format's copy of the old layout's reading held to the one a running
// wiki still has (access, place): as long as both are there, over every path
// put together from the names below. The tables beside it (oldlayout_test.go,
// oldlinks_test.go) hold the copy alone once that one goes.

import (
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// oldSameNames: names of a path: the old folders', spaces' and users', in
// their spellings, and what no space or user may be called.
var oldSameNames = []string{"spaces", "Spaces", "ſpaces", "spaces.md", "~", "~alice", "alice", "Alice", "bob", "ghost", "dev", "Dev", "ops",
	"main", "home", "index", "journal", "Journal", "shed", "attic", "x_y", "_tasks", "_assets", ".x", "..", ".", "", "a.md"}

// oldSameRels: every path of up to three of those names, of four where the
// first is a spelling of spaces, and longer ones below a user's folder.
func oldSameRels() []string {
	var rels []string
	var below func(rel string, more int)
	below = func(rel string, more int) {
		rels = append(rels, rel)
		if more == 0 {
			return
		}
		for _, name := range oldSameNames {
			below(rel+"/"+name, more-1)
		}
	}
	for _, name := range oldSameNames {
		more := 2
		if strings.EqualFold(name, "spaces") {
			more = 3
		}
		below(name, more)
	}
	for _, a := range oldSameNames {
		for _, b := range oldSameNames {
			rels = append(rels, "spaces/~/alice/"+a+"/"+b, "spaces/~/bob/"+a+"/"+b, "spaces/~/alice/journal/"+a+"/"+b, "spaces/~/"+a+"/"+b+"/x/y.md")
		}
	}
	return rels
}

func TestOldLayoutReadAsTheRunningWikiReadsIt(t *testing.T) {
	t.Parallel()
	s := reformatPlanSettings(t, []string{"alice", "bob"}, map[string]string{ // shed is closed, attic can't be read
		"dev": "members = alice:owns\n", "~alice/journal": "title = Journal\n",
		"~alice/shed": "ended = yes\n", "~bob/shed": "title = Shed\nended = yes\n",
		"~alice/attic": "nonsense = 1\n", "~bob/attic": "nonsense = 1\n",
	})
	kinds, owners := map[place.PlaceKind]int{}, 0
	for _, rel := range oldSameRels() {
		got, want := oldPlaceOf(s, rel), access.OneStorePlaceOf(s, rel)
		if got != want {
			t.Fatalf("%q is %+v, the running wiki reads %+v", rel, got, want)
		}
		kinds[got.Kind]++
		if folder, was := oldFolder(got), place.OneStore.LinkedFolder(want); folder != was {
			t.Fatalf("the folder of %q: %q, was %q", rel, folder, was)
		}
		owner, ok := oldTaskFolderOwner(rel)
		if was, had := access.OneStoreTaskFolderOwner(rel); owner != was || ok != had {
			t.Fatalf("the task folder %q: %v %v, was %v %v", rel, owner, ok, was, had)
		}
		if ok {
			owners++
		}
		if placed, was := OldUserMarkPlaced(rel), place.OneStore.UserMarkPlaced(rel); placed != was {
			t.Fatalf("a ~ placed in %q: %v, was %v", rel, placed, was)
		}
		if folder, was := oldAddressed(rel); folder != was {
			t.Fatalf("the address %q: %q, was %q", rel, folder, was)
		}
	}
	for _, kind := range []place.PlaceKind{place.OfEveryone, place.OfNoOne, place.OfSpace, place.OfUser} {
		if kinds[kind] == 0 {
			t.Errorf("no path is of kind %v: the paths compare too little", kind)
		}
	}
	if owners < 5 {
		t.Errorf("only %d task folders have an owner: the paths compare too little", owners)
	}
	if globs, was := OldUploadGlobs(), place.OneStore.UploadFolderGlobs(); !slices.Equal(globs, was) {
		t.Errorf("the uploads' folders %q, were %q", globs, was)
	}
	if users, _ := place.OneStore.UsersFolder(); users != oldUsersDir {
		t.Errorf("the users' folder %q, was %q", oldUsersDir, users)
	}
	if uploads, _ := place.OneStore.Uploads(place.Everyone()); uploads != oldUploadsName {
		t.Errorf("the uploads' folder %q, was %q", oldUploadsName, uploads)
	}
}

// oldAddressed: both answers for an address's space name.
func oldAddressed(name string) (folder, was string) {
	was, _ = place.OneStore.AddressedFolder(name)
	return oldAddressedFolder(name), was
}

func TestOldLinksResolvedAsTheRunningWikiResolvesThem(t *testing.T) {
	t.Parallel()
	hrefs := []string{"", "#top", "?q", "mailto:a@b", "a:b.md", "http://x/y.md", "https://x", "//x/y.md", "/x", "/x.md", "/page/", "/page/x.md",
		"/page/spaces/dev/x", "/page/../x", "/page//x", ".md", "../.md", "%2e%2e/x", "a\\b", " x ", "Big Idea.md", "#a.md", "x.MD"}
	for _, a := range oldSameNames {
		for _, b := range oldSameNames {
			hrefs = append(hrefs, a+"/"+b, "../"+a+"/"+b+".md", "../../../"+a+"/"+b, "/"+a+"/"+b)
		}
	}
	for _, page := range []string{"", "p", "a/b/p", "spaces/dev/notes/p", "spaces/~/alice/x", "../a/p", "/p", "a//b/./p", "Meeting Notes/x"} {
		was, ok := place.FromPage(place.OneStore, page)
		if !ok {
			t.Fatalf("no From for %q", page)
		}
		oldLinksSame(t, page, oldFromPage(page), was, hrefs)
	}
	oldLinksSame(t, "the top", oldFromTop(), place.FromNowhere(place.OneStore), hrefs)
	oldLinksSame(t, "a task", oldFromTop(), place.FromOwner(place.OneStore, taskmodel.SpaceOwner("dev")), hrefs)
	oldLinksSame(t, "the zero From", oldFrom{}, place.From{}, hrefs)
}

// oldLinksSame: each of links, as a wikilink and as an href, resolves from f
// as from was.
func oldLinksSame(t *testing.T, name string, f oldFrom, was place.From, links []string) {
	t.Helper()
	for _, link := range links {
		for _, isPage := range []func(string) bool{
			func(string) bool { return false }, func(string) bool { return true }, func(rel string) bool { return rel == link },
		} {
			rel, ok := f.resolveLink(link, isPage)
			if wasRel, wasOK := place.ResolveLink(was, link, isPage); rel != wasRel || ok != wasOK {
				t.Fatalf("[[%s]] from %s: %q %v, was %q %v", link, name, rel, ok, wasRel, wasOK)
			}
		}
		rel, form, ok := f.resolveHref(link)
		if wasRel, wasForm, wasOK := place.ResolveHref(was, link); rel != wasRel || form != wasForm || ok != wasOK {
			t.Fatalf("(%s) from %s: %q %v %v, was %q %v %v", link, name, rel, form, ok, wasRel, wasForm, wasOK)
		}
	}
}
