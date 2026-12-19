package storage

import (
	"errors"
	"reflect"
	"testing"
)

// A scope below a store's folder: a part at or above it is the store's
// whole, one below it its folder there, one beside it dropped; of what a
// part leaves out, a rel below the folder is kept there, one beside it
// dropped, and one that leaves the folder out drops the part.
func TestAScopeBelowAStoresFolder(t *testing.T) {
	t.Parallel()
	const dev, home = "dev", "~/alice/home"
	for _, c := range []struct {
		name, prefix string
		in, want     Scope
		ok           bool
	}{
		{"whole", dev, Whole(), Whole(), true},
		{"under the folder itself", dev, Under("dev"), Whole(), true},
		{"under a folder below", dev, Under("dev/notes"), Under("notes"), true},
		{"under a folder beside", dev, Under("devs"), Scope{}, false},
		{"under a folder beside, of the same start", dev, Under("de"), Scope{}, false},
		{"in the folder", dev, In("dev"), In(""), true},
		{"in a folder below", dev, In("dev/notes"), In("notes"), true},
		{"in the top", dev, In(""), Scope{}, false},
		{"a part each", dev, Under("main").And(In("dev/a")).And(Under("dev/b")), In("a").And(Under("b")), true},
		{"but below", dev, Whole().But("dev/private", "main/x"), Whole().But("private"), true},
		{"but below, under the folder", dev, Under("dev").But("dev/a/b"), Whole().But("a/b"), true},
		{"but the folder itself", dev, Whole().But("dev"), Scope{}, false},
		{"but one part only", dev, Under("dev/a").But("dev/a").And(Under("dev/b")), Under("a").But("a").And(Under("b")), true},
		{"zero", dev, Scope{}, Scope{}, false},
		{"in another case", dev, Under("Dev/notes"), Scope{}, false},
		{"folded", dev, Under("Dev/Notes").But("DEV/Notes/X").Folded(), Under("notes").But("notes/x"), true},
		{"under a folder above", home, Under("~"), Whole(), true},
		{"under the user's folder", home, Under("~/alice").But("~/alice/journal"), Whole(), true},
		{"in a folder above", home, In("~/alice"), Scope{}, false},
		{"but a folder above", home, Under("~").But("~/alice"), Scope{}, false},
	} {
		got, ok := c.in.Below(c.prefix)
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v; want %+v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	got, ok := Under("~/Alice/Home/x").Folded().Below(FoldRel("~/Alice/Home"))
	if want := Under("x"); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("a folded scope below a folded prefix: %+v, %v; want %+v", got, ok, want)
	}
}

// A scope the wiki refuses stays refused below any store's folder, and
// reaches the store, which answers ErrBadScope: never a scope the store
// takes (In("dev/") as In("")), nor nothing (Under("dev/") as no part).
func TestAScopeBelowAStoresFolderStaysRefused(t *testing.T) {
	t.Parallel()
	for _, in := range []Scope{
		under(false, []string{""}), In("dev/"), Under("dev/"), In("dev//a"), Under("dev/./a"),
		In("../x"), Under("dev/../main"), Whole().But("dev/"), Under("dev").But("dev/a/"), Whole().But("../x"),
	} {
		if err := in.Valid(NameRules{}, AnyFile); !errors.Is(err, ErrBadScope) {
			t.Fatalf("%+v: the wiki takes it (%v); the case is wrong", in, err)
		}
		got, ok := in.Below("dev")
		if !ok || !errors.Is(got.Valid(NameRules{}, AnyFile), ErrBadScope) {
			t.Errorf("%+v below dev: %+v, %v; want refused, reaching the store", in, got, ok)
		}
	}
}

// The rules below a folder ask the wiki's of the wiki's name; a nil rule
// stays nil, "" is the rules as they are.
func TestNameRulesBelowAStoresFolder(t *testing.T) {
	t.Parallel()
	var asked []string
	wiki := NameRules{Page: func(slug string) bool { asked = append(asked, slug); return slug != "dev/no" }}
	below := wiki.Below("dev")
	if !below.Page("yes") || below.Page("no") || below.File != nil || below.FileOK("x") {
		t.Errorf("below dev: yes %v, no %v, File %v", below.Page("yes"), below.Page("no"), below.File != nil)
	}
	if want := []string{"dev/yes", "dev/no"}; !reflect.DeepEqual(asked[:2], want) {
		t.Errorf("asked %q; want %q first", asked, want)
	}
	if same := wiki.Below(""); !same.Page("dev/yes") || same.Page("dev/no") {
		t.Error(`Below("") changed the rules`)
	}
}
