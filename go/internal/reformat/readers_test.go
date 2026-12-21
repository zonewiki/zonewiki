package reformat

// The readers check (readers.go): who reads each file before and where
// the plan lays it out, never read as the same where it can't be told.

import (
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/place"
)

// reformatReadersRels: one file for each row of section 2's table that a
// space keeps, and some no space keeps.
var reformatReadersRels = []string{"notes/a.md", "index.md", "_tasks/open.json", "_assets/x.png", "spaces/dev/a.md",
	"spaces/dev/_tasks/open.json", "spaces/~/alice/a.md", "spaces/~/alice/journal/a.md", "spaces/~/bob/journal/a.md",
	"spaces/~/ghost/a.md", "spaces/x_y/a.md", "spaces/a.md", "spaces/~/a.md"}

// Over every row of the plan, the main space's with a visitor in it and
// renamed spaces' among them, every file keeps its readers.
func TestReadersSameOverPlanRows(t *testing.T) {
	s := reformatPlanSettings(t, []string{"alice", "bob", "carol"}, map[string]string{
		"dev": "members = alice:owns, bob:reads\n", "ops": "members = everyone:reads\n", "~alice/journal": "title = Journal\n",
		"main": "members = everyone:reads, alice:owns, bob:writes\n",
	})
	rels := append(slices.Clone(reformatReadersRels), "spaces/ops/a.md", "spaces/garden/a.md")
	for _, renames := range []map[string]string{nil, {"ops": "garden2", "~alice/journal": "diary"}} {
		pl := reformatPlanOf(t, s, rels, renames)
		changed, err := pl.ReadersChanged(rels)
		if err != nil || len(changed) != 0 {
			t.Errorf("renames %v: changed %+v, error %v; want none", renames, changed, err)
		}
	}
}

// A plan that lays a file out where others read it is caught: the file,
// where it goes, and both lists named; one no space keeps after that is
// read now is caught too.
func TestReadersChangeListed(t *testing.T) {
	s := reformatPlanSettings(t, []string{"alice", "bob"}, map[string]string{
		"dev": "members = alice:owns\n", "ops": "members = everyone:reads\n"})
	rels := []string{"notes/a.md", "spaces/dev/a.md", "spaces/ops/a.md"}
	pl := reformatPlanOf(t, s, rels, nil)
	pl.renames = map[string]string{"dev": "ops", "ops": "gone"} // dev laid out in ops' store, ops in none
	changed, err := pl.ReadersChanged(rels)
	if err != nil {
		t.Fatal(err)
	}
	want := []ReadersChange{
		{Rel: "spaces/dev/a.md", Moved: "ops/a.md", Before: []string{"alice"}, After: []string{"alice", "bob"}},
		{Rel: "spaces/ops/a.md", Moved: "", Before: []string{"alice", "bob"}},
	}
	if len(changed) != len(want) {
		t.Fatalf("changed %+v, want %+v", changed, want)
	}
	for i, c := range changed {
		if c.Rel != want[i].Rel || c.Moved != want[i].Moved || !slices.Equal(c.Before, want[i].Before) || !slices.Equal(c.After, want[i].After) {
			t.Errorf("change %d: %+v, want %+v", i, c, want[i])
		}
	}
}

// Where who reads a file can't be told, the check fails, never reads it
// as the same: no files, a space's file that can't be read, a renamed
// space whose old place has no store.
func TestReadersErrorIsNotSame(t *testing.T) {
	s := reformatPlanSettings(t, []string{"alice"}, map[string]string{"dev": "members = alice:owns\n"})
	rels := []string{"spaces/dev/a.md"}
	unread := reformatPlanSettings(t, []string{"alice"}, map[string]string{"dev": "nonsense = 1\n"})
	for _, c := range []struct {
		name string
		bend func(pl *Plan) []string
		want string
	}{
		{"no files", func(pl *Plan) []string { return nil }, "lists no file"},
		{"space file unread", func(pl *Plan) []string { pl.settings = unread; return rels }, ".zone/spaces/dev can't be read"},
		{"renamed with no old store", func(pl *Plan) []string {
			pl.Spaces[slices.IndexFunc(pl.Spaces, func(sp Space) bool { return sp.Key == "dev" })].Renamed = true
			pl.Spaces[slices.IndexFunc(pl.Spaces, func(sp Space) bool { return sp.Key == "dev" })].Place = place.Place{Kind: place.OfNoOne}
			return rels
		}, "no store under its old name"},
	} {
		pl := reformatPlanOf(t, s, rels, nil)
		changed, err := pl.ReadersChanged(c.bend(pl))
		if err == nil || !strings.Contains(err.Error(), c.want) || changed != nil {
			t.Errorf("%s: changed %+v, error %v; want an error saying %q", c.name, changed, err, c.want)
		}
	}
}
