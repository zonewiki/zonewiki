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
	const dev = "dev"
	for _, c := range []struct {
		name string
		in   Scope
		want Scope
		ok   bool
	}{
		{"whole", Whole(), Whole(), true},
		{"under the folder itself", Under("dev"), Whole(), true},
		{"under a folder below", Under("dev/notes"), Under("notes"), true},
		{"under a folder beside", Under("devs"), Scope{}, false},
		{"under a folder beside, of the same start", Under("de"), Scope{}, false},
		{"in the folder", In("dev"), In(""), true},
		{"in a folder below", In("dev/notes"), In("notes"), true},
		{"in the top", In(""), Scope{}, false},
		{"a part each", Under("main").And(In("dev/a")).And(Under("dev/b")), In("a").And(Under("b")), true},
		{"but below", Whole().But("dev/private", "main/x"), Whole().But("private"), true},
		{"but below, under the folder", Under("dev").But("dev/a/b"), Whole().But("a/b"), true},
		{"but the folder itself", Whole().But("dev"), Scope{}, false},
		{"but one part only", Under("dev/a").But("dev/a").And(Under("dev/b")), Under("a").But("a").And(Under("b")), true},
		{"zero", Scope{}, Scope{}, false},
		{"in another case", Under("Dev/notes"), Scope{}, false},
		{"folded", Under("Dev/Notes").But("DEV/Notes/X").Folded(), Under("notes").But("notes/x"), true},
	} {
		got, ok := c.in.Below(dev)
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v; want %+v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	const home = "~/alice/home"
	for _, c := range []struct {
		name string
		in   Scope
		want Scope
		ok   bool
	}{
		{"under a folder above", Under("~"), Whole(), true},
		{"under the user's folder", Under("~/alice").But("~/alice/journal"), Whole(), true},
		{"in a folder above", In("~/alice"), Scope{}, false},
		{"but a folder above", Under("~").But("~/alice"), Scope{}, false},
	} {
		got, ok := c.in.Below(home)
		if ok != c.ok || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v; want %+v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	got, ok := Under("~/Alice/Home/x").Folded().Below(FoldRel("~/Alice/Home"))
	if want := Under("x"); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("a folded scope below a folded prefix: %+v, %v; want %+v", got, ok, want)
	}
	bad, ok := under(false, []string{""}).Below(dev)
	if !ok || !errors.Is(bad.Valid(rules, AnyFile), ErrBadScope) {
		t.Errorf("a refused scope below a folder: %+v, %v; want refused, reaching the store", bad, ok)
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
