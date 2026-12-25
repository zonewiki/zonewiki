package pages

import (
	"slices"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// A list's registry is let into an undo only as changed by a commit that
// says it renamed a tag or undid something, only by who writes tasks
// there, and always apart from the files, whose old text is written back
// whole: no way of asking puts it among those.
func TestAnUndoNeverTakesARegistryAsAFile(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/a": "# A\n"})
	accesstest.Groups(t, pg.Access, nil, "alice:dev,main", "bob:main")
	accesstest.WriteSpace(t, pg.Access, "dev", "members = alice:owns, bob:reads\n")
	const reg = "dev/_tasks/lists.json"
	undoMovedPartCommitSaying(t, pg, "dev", reg, `{"lists": []}`, "Rename tag #a to #b", "Zone-Step: 0123456789abcdef")
	if v, err := undoMovedPartAsked(t, pg, "alice", "dev"); err == nil {
		t.Errorf("%s made the registry: let through", v)
	}
	var all []storage.VersionAt
	for i, subject := range []string{"Rename tag #a to #b", "Merge tag #a into #b", "Undo 1a2b3c4: Rename tag #b to #a", "Undo 2 changes: 1a2b3c4 5d6e7f8"} {
		undoMovedPartCommitSaying(t, pg, "dev", reg, `{"lists": [{"name": "l`+string(rune('a'+i))+`"}]}`, subject, "Zone-Step: 0123456789abcdef")
		v, err := undoMovedPartAsked(t, pg, "alice", "dev")
		if err != nil {
			t.Errorf("%q: %v", subject, err)
		}
		if _, err := undoMovedPartAsked(t, pg, "bob", "dev"); err == nil {
			t.Errorf("%q: bob, who only reads dev, is let through", subject)
		} else if pe, ok := refusal.RefusalOf(err); !ok || pe.Kind != refusal.RefusedReadOnly {
			t.Errorf("%q, by bob: %v", subject, err)
		}
		all = append(all, v)
	}
	for _, asked := range [][]storage.VersionAt{all[:1], all} {
		a, err := pg.UndoAsked(access.AsUser("alice"), asked)
		if err != nil {
			t.Fatal(err)
		}
		if len(a.Files)+len(a.How)+len(a.Tasks) != 0 || len(a.Lists) != len(asked) || !slices.Equal(a.Changing(a.Lists), asked) {
			t.Errorf("asked %d: files %q, how %v, tasks %v, lists %v", len(asked), a.Files, a.How, a.Tasks, a.Lists)
		}
	}
	undoMovedPartCommitSaying(t, pg, "dev", reg, `{"lists": []}`, "Rename list #lc to #ld", "Zone-Step: 0123456789abcdef")
	if v, err := undoMovedPartAsked(t, pg, "alice", "dev"); err == nil {
		t.Errorf("%s renamed a list: let through", v)
	}
}
