package wiki

import (
	"testing"
	"zonewiki/internal/taskmodel"
)

// A list's address taken apart and put together: a plain name, a made
// space's, the personal space's and the main space's, as a list's name is
// matched (CleanList).
func TestListAddressParses(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, space, name, out string }{
		{"todo", "", "todo", "todo"},
		{"recipes/todo", "recipes", "todo", "recipes/todo"},
		{"private/todo", "private", "todo", "private/todo"},
		{"main/todo", "main", "todo", "main/todo"},
		{" #Recipes/Todo ", "recipes", "todo", "recipes/todo"},
		{"private/journal/todo", "private/journal", "todo", "private/journal/todo"},
		{"Private/Journal/Todo", "private/journal", "todo", "private/journal/todo"},
		// Not a private space's: a first-slash cut, whose name no list has.
		{"private/journal/a/b", "private", "journal/a/b", "private/journal/a/b"},
		{"private/../bob/todo", "private", "../bob/todo", "private/../bob/todo"},
		{"private/index/todo", "private", "index/todo", "private/index/todo"},
		{"private/_tasks/todo", "private", "_tasks/todo", "private/_tasks/todo"},
		{"dev/x/todo", "dev", "x/todo", "dev/x/todo"},
		// Cleaning makes no space's name of one changed in more than case.
		{"private/my journal/todo", "private", "my-journal/todo", "private/my-journal/todo"},
		{"private/-journal-/todo", "private", "-journal-/todo", "private/-journal-/todo"},
		{"private/\u212Aitchen/todo", "private", "kitchen/todo", "private/kitchen/todo"},
		{"#Private/Journal/My Todo", "private/journal", "my-todo", "private/journal/my-todo"},
		{"", "", "", ""},
	} {
		a := ParseListAddress(c.in)
		if a.Space != c.space || a.Name != c.name || a.String() != c.out {
			t.Errorf("%q: %+v %q, want %q %q %q", c.in, a, a.String(), c.space, c.name, c.out)
		}
	}
}

// Where there is no page a list is written with its space but for the main
// space's; on a page its own space's by its name alone, the main space's
// from another space as main/<name>.
func TestListAddressIsWritten(t *testing.T) {
	t.Parallel()
	main, dev, anna := taskmodel.SharedOwner, taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("anna")
	journal := taskmodel.PrivateSpaceOwner("anna", "journal")
	for _, c := range []struct {
		owner, home    Owner
		ref, refOnPage string
	}{
		{main, main, "todo", "todo"},
		{dev, main, "dev/todo", "dev/todo"},
		{anna, main, "private/todo", "private/todo"},
		{main, dev, "todo", "main/todo"},
		{dev, dev, "dev/todo", "todo"},
		{anna, anna, "private/todo", "todo"},
		{main, anna, "todo", "main/todo"},
		{taskmodel.SpaceOwner("ops"), dev, "ops/todo", "ops/todo"},
		{journal, main, "private/journal/todo", "private/journal/todo"},
		{journal, journal, "private/journal/todo", "todo"},
		{journal, anna, "private/journal/todo", "private/journal/todo"},
		{anna, journal, "private/todo", "private/todo"},
		{main, journal, "todo", "main/todo"},
	} {
		if got := ListRef(c.owner, "todo"); got != c.ref {
			t.Errorf("%q: ListRef %q, want %q", c.owner, got, c.ref)
		}
		if got := ListRefOn(c.owner, "todo", c.home); got != c.refOnPage {
			t.Errorf("%q on %q: %q, want %q", c.owner, c.home, got, c.refOnPage)
		}
		if got := ListRefIn(c.refOnPage, c.home); got != c.ref {
			t.Errorf("%q read on %q: %q, want %q", c.refOnPage, c.home, got, c.ref)
		}
	}
}

// The address an answer hands out for a page names the list on a page of
// any space: the main space's, a made space's and one's own.
func TestListRefOnAnyPage(t *testing.T) {
	t.Parallel()
	main, dev, anna := taskmodel.SharedOwner, taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("anna")
	journal := taskmodel.PrivateSpaceOwner("anna", "journal")
	for _, owner := range []Owner{main, dev, anna, journal} {
		ref := ListRefOnAnyPage(owner, "todo")
		for _, home := range []Owner{main, dev, anna, journal, taskmodel.SpaceOwner("ops")} {
			if got, name, ok := addressedList(ref, home, anna); !ok || got != owner || name != "todo" {
				t.Errorf("%q (%q) on a page of %q: %q %q %v", owner, ref, home, got, name, ok)
			}
		}
	}
}

// What an address names: a plain name never another space's list than the
// one it is read in; private only for one who has a personal space.
func TestAddressedList(t *testing.T) {
	t.Parallel()
	main, dev, anna := taskmodel.SharedOwner, taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("anna")
	journal := taskmodel.PrivateSpaceOwner("anna", "journal")
	for _, c := range []struct {
		ref       string
		home, own Owner
		owner     Owner
		name      string
		ok        bool
	}{
		{"todo", main, anna, main, "todo", true},
		{"todo", dev, anna, dev, "todo", true},
		{"main/todo", dev, anna, main, "todo", true},
		{"dev/todo", main, anna, dev, "todo", true},
		{"private/todo", main, anna, anna, "todo", true},
		{"private/todo", main, main, main, "todo", false}, // no personal space: no list
		// A private space is the reader's own of that name, read by anyone
		// of that user's (the owner of a private space's page too).
		{"private/journal/todo", main, anna, journal, "todo", true},
		{"private/journal/todo", main, journal, journal, "todo", true},
		{"private/todo", journal, journal, anna, "todo", true},
		{"todo", journal, anna, journal, "todo", true},
		{"private/journal/todo", main, main, main, "todo", false},
		{"private/journal/todo", dev, dev, main, "todo", false},
		{"private/journal/a/b", main, anna, anna, "journal/a/b", true}, // a name no list has
		{"", main, anna, main, "", false},
	} {
		owner, name, ok := addressedList(c.ref, c.home, c.own)
		if ok != c.ok || ok && (owner != c.owner || name != c.name) {
			t.Errorf("%q in %q: %q %q %v, want %q %q %v", c.ref, c.home, owner, name, ok, c.owner, c.name, c.ok)
		}
	}
}

// A list's link keeps the slash of its address readable.
func TestListHrefKeepsTheSlash(t *testing.T) {
	t.Parallel()
	if got := ListHref("recipes/todo"); got != "/tasks?list=recipes/todo" {
		t.Errorf("%q", got)
	}
	if got := ListHref("a&b"); got != "/tasks?list=a%26b" {
		t.Errorf("%q", got)
	}
}
