package taskfiles

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// handEdit: every task file of garden rewritten compact, the same tasks,
// by hand (fixture.put). Fails where it rewrote none: the cases need one.
func handEdit(t *testing.T, f *fixture) {
	t.Helper()
	var rels []string
	err := f.lander.Files().Entries(context.Background(), storage.Under(keptIn(garden)), func(e storage.Entry) bool {
		if _, ok := f.FileOwner(e.Rel); ok && strings.HasSuffix(e.Rel, ".json") {
			rels = append(rels, e.Rel)
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	edited := 0
	for _, rel := range rels {
		raw := f.text(t, rel)
		var b bytes.Buffer
		if json.Compact(&b, []byte(raw)) == nil && b.String() != raw {
			f.put(t, rel, b.String())
			edited++
		}
	}
	if edited == 0 {
		t.Fatal("no task file of garden to edit by hand")
	}
}

var moreRefused = []partCase{
	{name: "a close", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		x := pick(a, c, "g1")
		x.ClosedAt = "2026-07-02T10:00:00"
		return slices.DeleteFunc(a, func(t *Task) bool { return t == x }), append(c, x)
	}},
	{name: "a delete of a closed one", ids: []string{"gc"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		return a, slices.DeleteFunc(c, func(t *Task) bool { return t.ID == "gc" })
	}},
	{name: "a delete of an open one", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		return slices.DeleteFunc(a, func(t *Task) bool { return t.ID == "g1" }), c
	}},
	{name: "an edit of a closed one", ids: []string{"gc"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		retitle(a, c, "gc")
		return a, c
	}},
	{name: "a comment on a closed one", ids: []string{"gc"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		x := pick(a, c, "gc")
		x.Comments = append(slices.Clone(x.Comments), taskmodel.Comment{ID: "k-n", At: "2026-07-01T11:00:00", By: "alice", Text: "x"})
		return a, c
	}},
	{name: "a follow", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		pick(a, c, "g1").Followers = []string{"alice"}
		return a, c
	}},
	{name: "a tag", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		pick(a, c, "g1").Tags = []string{"x"}
		return a, c
	}},
	{name: "a manual order", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		v := 3.0
		pick(a, c, "g1").SortOrder = &v
		return a, c
	}},
	{name: "a reorder", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		x := pick(a, c, "g1")
		return append(slices.DeleteFunc(a, func(t *Task) bool { return t == x }), x), c
	}},
	{name: "a move within garden", ids: []string{"g1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		pick(a, c, "g1").List = "herbs"
		return a, c
	}},
	{name: "a closed one moved out", ids: []string{"gc"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "gc", taskmodel.SharedOwner(), "board")
		return a, c
	}},
	{name: "a closed one moved in", ids: []string{"c1"}, reads: []Owner{garden}, change: func(f *fixture, a, c []*Task) ([]*Task, []*Task) {
		moveTo(a, c, "c1", garden, "beds")
		return a, c
	}},
}

// Every change of garden's tasks by a reader is refused whole once
// garden's housekeeping is due too (a month ended, its files hand-edited).
func TestARealChangeIsNeverRefiledOnly(t *testing.T) {
	for _, edit := range []bool{false, true} {
		for _, c := range slices.Concat(readerRefused, moreRefused) {
			if !slices.Contains(c.reads, garden) {
				continue
			}
			c.now = july
			if edit {
				ch := c.change
				c.change = func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
					handEdit(t, f)
					return ch(f, a, cl)
				}
			}
			for _, all := range []bool{false, true} {
				r := c.run(t, all, 0, partKill)
				changed := []string{}
				for rel, raw := range r.after.bytes {
					if strings.HasPrefix(rel, keptIn(garden)+"/") && r.before.bytes[rel] != raw && !edit {
						changed = append(changed, rel)
					}
				}
				if r.err == nil || r.commits != 0 || r.writes != 0 || len(changed) > 0 || (!edit && !maps.Equal(r.before.bytes, r.after.bytes)) {
					t.Errorf("%s (all %v, hand-edited %v): err %v, commits %d, garden changed %v", c.name, all, edit, r.err, r.commits, changed)
				}
			}
		}
	}
}

// A reader's own edit beside garden's due housekeeping (hand-edited too):
// goes through, commits nothing of garden; a writer's next write then
// files garden's closed task in its month, nothing lost.
func TestRefilingLeftIsDoneByTheNextWriter(t *testing.T) {
	for _, edit := range []bool{false, true} {
		c := partCase{name: "edit", ids: []string{"o1"}, reads: []Owner{garden}, now: july, change: func(f *fixture, a, cl []*Task) ([]*Task, []*Task) {
			if edit {
				handEdit(t, f)
			}
			retitle(a, cl, "o1")
			return a, cl
		}}
		for _, all := range []bool{false, true} {
			r := c.run(t, all, 0, partKill)
			if r.err != nil || r.commits != 1 {
				t.Fatalf("edit %v all %v: %v %d", edit, all, r.err, r.commits)
			}
			for _, p := range r.committed {
				if strings.Contains(p, keptIn(garden)) {
					t.Errorf("committed %s", p)
				}
			}
			if got := r.after.tasks["gc"]; len(got) != 1 {
				t.Errorf("gc held %v", got)
			}
		}
	}
}
