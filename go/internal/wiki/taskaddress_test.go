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
	main, dev, anna := taskmodel.SharedOwner, taskmodel.GroupOwner("dev"), taskmodel.UserOwner("anna")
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
		{taskmodel.GroupOwner("ops"), dev, "ops/todo", "ops/todo"},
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
	main, dev, anna := taskmodel.SharedOwner, taskmodel.GroupOwner("dev"), taskmodel.UserOwner("anna")
	for _, owner := range []Owner{main, dev, anna} {
		ref := ListRefOnAnyPage(owner, "todo")
		for _, home := range []Owner{main, dev, anna, taskmodel.GroupOwner("ops")} {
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
	main, dev, anna := taskmodel.SharedOwner, taskmodel.GroupOwner("dev"), taskmodel.UserOwner("anna")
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
