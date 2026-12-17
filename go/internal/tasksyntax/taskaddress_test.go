package tasksyntax

import (
	"encoding/json"
	"os"
	"testing"
	"zonewiki/internal/taskmodel"
)

// A list's address taken apart and put together: a plain name, a made
// space's, the personal space's, a private space's and the main space's,
// as a list's name is matched (CleanList); one not a private space's is
// cut at its first slash, whose name no list has. The cases the browser's
// listParts runs through too (go/testdata/address_cases.json,
// tests/test_tasks_core.py).
func TestListAddressParses(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../testdata/address_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ In, Space, Name, Out string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		a := ParseListAddress(c.In)
		if a.Space != c.Space || a.Name != c.Name || a.String() != c.Out {
			t.Errorf("%q: %+v %q, want %q %q %q", c.In, a, a.String(), c.Space, c.Name, c.Out)
		}
	}
}

// Where there is no page a list is written with its space but for the main
// space's; on a page its own space's by its name alone, the main space's
// from another space as main/<name>.
func TestListAddressIsWritten(t *testing.T) {
	t.Parallel()
	main, dev, anna := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("anna")
	journal := taskmodel.PrivateSpaceOwner("anna", "journal")
	for _, c := range []struct {
		owner, home    taskmodel.Owner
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
	main, dev, anna := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("anna")
	journal := taskmodel.PrivateSpaceOwner("anna", "journal")
	for _, owner := range []taskmodel.Owner{main, dev, anna, journal} {
		ref := ListRefOnAnyPage(owner, "todo")
		for _, home := range []taskmodel.Owner{main, dev, anna, journal, taskmodel.SpaceOwner("ops")} {
			if got, name, ok := AddressedList(ref, home, anna); !ok || got != owner || name != "todo" {
				t.Errorf("%q (%q) on a page of %q: %q %q %v", owner, ref, home, got, name, ok)
			}
		}
	}
}

// What an address names: a plain name never another space's list than the
// one it is read in; private only for one who has a personal space.
func TestAddressedList(t *testing.T) {
	t.Parallel()
	main, dev, anna := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.UserOwner("anna")
	journal := taskmodel.PrivateSpaceOwner("anna", "journal")
	for _, c := range []struct {
		ref       string
		home, own taskmodel.Owner
		owner     taskmodel.Owner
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
		// No one's space (the zero Owner) names no list, not the main
		// space's: a plain name read in it is none.
		{"todo", taskmodel.Owner{}, anna, taskmodel.Owner{}, "todo", false},
	} {
		owner, name, ok := AddressedList(c.ref, c.home, c.own)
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

// The zero Owner (no one's) has no space: its list's address, a plain name
// read in it and its space are none of the main space's, so a zero home
// that reaches the lists resolves to no list rather than the main space's.
func TestTheZeroOwnersListIsNoSpacesList(t *testing.T) {
	t.Parallel()
	zero, main := taskmodel.Owner{}, taskmodel.SharedOwner()
	lists := map[string]ListInfo{ListRef(main, "todo"): {Name: "todo", Owner: main}}
	if got := ListRef(zero, "todo"); got == ListRef(main, "todo") {
		t.Errorf("ListRef(zero, todo) = %q, the main space's list's address", got)
	}
	if got := ListRefIn("todo", zero); got == ListRefIn("todo", main) {
		t.Errorf("ListRefIn(todo, zero) = %q, the main space's list", got)
	}
	if got := ListSpace(zero); got == ListSpace(main) {
		t.Errorf("ListSpace(zero) = %q, the main space", got)
	}
	if l, ok := ResolveListIn("todo", zero, lists); ok {
		t.Errorf("todo read in no one's space resolves to %+v", l)
	}
}
