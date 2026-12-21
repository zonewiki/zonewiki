package reformat

// The readers check (readers.go): who reads each file before and where
// the plan lays it out, never read as the same where it can't be told.

import (
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/people"
)

// reformatReadersRels: one file for each row of section 2's table that a
// space keeps, and some no space keeps.
var reformatReadersRels = []string{"notes/a.md", "index.md", "_tasks/open.json", "_assets/x.png", "spaces/dev/a.md",
	"spaces/dev/_tasks/open.json", "spaces/~/alice/a.md", "spaces/~/alice/journal/a.md", "spaces/~/bob/journal/a.md",
	"spaces/~/ghost/a.md", "spaces/x_y/a.md", "spaces/a.md", "spaces/~/a.md"}

// Over every row of the plan, the main space's with a visitor in it and
// renamed spaces' among them, every file keeps its readers where the
// settings after are the same, a renamed space's file under its new key.
func TestReadersSameOverPlanRows(t *testing.T) {
	users := []string{"alice", "bob", "carol"}
	files := map[string]string{
		"dev": "members = alice:owns, bob:reads\n", "ops": "members = everyone:reads\n", "~alice/journal": "title = Journal\n",
		"main": "members = everyone:reads, alice:owns, bob:writes\n",
	}
	s := reformatPlanSettings(t, users, files)
	renamed := map[string]string{"dev": files["dev"], "garden2": files["ops"], "~alice/diary": files["~alice/journal"], "main": files["main"]}
	rels := append(slices.Clone(reformatReadersRels), "spaces/ops/a.md", "spaces/garden/a.md")
	for _, c := range []struct {
		renames map[string]string
		after   *people.Settings
	}{{nil, s}, {map[string]string{"ops": "garden2", "~alice/journal": "diary"}, reformatPlanSettings(t, users, renamed)}} {
		pl := reformatPlanOf(t, s, rels, c.renames)
		changed, err := pl.ReadersChanged(rels, c.after)
		if err != nil || len(changed) != 0 {
			t.Errorf("renames %v: changed %+v, error %v; want none", c.renames, changed, err)
		}
	}
}

// Settings after that the format wrote otherwise are caught: a space's
// member list changed, a renamed space's file left under its old key
// (its files then no one's).
func TestReadersStagedSettingsChangeListed(t *testing.T) {
	users := []string{"alice", "bob"}
	s := reformatPlanSettings(t, users, map[string]string{"dev": "members = alice:owns\n", "ops": "members = bob:owns\n"})
	rels := []string{"spaces/dev/a.md", "spaces/ops/a.md"}
	for _, c := range []struct {
		name    string
		renames map[string]string
		after   map[string]string
		want    ReadersChange
	}{
		{"members", nil, map[string]string{"dev": "members = alice:owns, bob:reads\n", "ops": "members = bob:owns\n"},
			ReadersChange{Rel: "spaces/dev/a.md", Moved: "dev/a.md", Before: []string{"alice"}, After: []string{"alice", "bob"}}},
		{"old key", map[string]string{"ops": "garden"}, map[string]string{"dev": "members = alice:owns\n", "ops": "members = bob:owns\n"},
			ReadersChange{Rel: "spaces/ops/a.md", Moved: "garden/a.md", Before: []string{"bob"}}},
	} {
		pl := reformatPlanOf(t, s, rels, c.renames)
		changed, err := pl.ReadersChanged(rels, reformatPlanSettings(t, users, c.after))
		if err != nil || len(changed) != 1 || changed[0].Rel != c.want.Rel || changed[0].Moved != c.want.Moved ||
			!slices.Equal(changed[0].Before, c.want.Before) || !slices.Equal(changed[0].After, c.want.After) {
			t.Errorf("%s: changed %+v, error %v; want %+v", c.name, changed, err, c.want)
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
	changed, err := pl.ReadersChanged(rels, s)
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
// as the same: no files, no settings after, a space's file that can't be
// read now or after.
func TestReadersErrorIsNotSame(t *testing.T) {
	s := reformatPlanSettings(t, []string{"alice"}, map[string]string{"dev": "members = alice:owns\n"})
	rels := []string{"spaces/dev/a.md"}
	unread := reformatPlanSettings(t, []string{"alice"}, map[string]string{"dev": "nonsense = 1\n"})
	for _, c := range []struct {
		name  string
		rels  []string
		now   *people.Settings
		after *people.Settings
		want  string
	}{
		{"no files", nil, s, s, "lists no file"},
		{"no settings after", rels, s, nil, "no settings as the format writes them"},
		{"space file unread now", rels, unread, s, ".zone/spaces/dev can't be read"},
		{"space file unread after", rels, s, unread, ".zone/spaces/dev can't be read"},
	} {
		pl := reformatPlanOf(t, s, rels, nil)
		pl.settings = c.now
		changed, err := pl.ReadersChanged(c.rels, c.after)
		if err == nil || !strings.Contains(err.Error(), c.want) || changed != nil {
			t.Errorf("%s: changed %+v, error %v; want an error saying %q", c.name, changed, err, c.want)
		}
	}
}
