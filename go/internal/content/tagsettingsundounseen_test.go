package content

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// Once alice is out of dev, a tab of hers on dev's list is none she sees:
// Changes doesn't count it in what her undo put back, and undoing the
// rename again says the same whether that tab is as before the rename or
// not.
func TestATagRenamesUndoTellsNothingOfAListNoLongerSeen(t *testing.T) {
	alice, own := access.AsUser("alice"), tagRenameSettingsRegs[2]
	registry := func(filter string) string {
		return `{"lists": [], "list_tabs": {"dev/l": [{"name": "T", "filter": "` + filter + `"}]}, "mine_tabs": [{"name": "T", "filter": "#old"}]}`
	}
	cn := tagSettingsUndoWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	tagSettingsUndoLand(t, cn, own, registry("#old"), "Change tabs")
	renamed := tagSettingsUndoRename(t, ph, cn, "old", "new")[2:]
	if done, err := cn.UndoChangesOp(ph, alice, renamed, "", nil); err != nil || done.Settings != 2 {
		t.Fatalf("the undo: %+v, %v", done, err)
	}
	undone := tagSettingsUndoAt(t, cn, own).String()
	says := func(when, want string) {
		t.Helper()
		if said := cn.UndoneSaid(alice, "", undone); !strings.Contains(said, want) {
			t.Errorf("%s Changes says %q, not %q", when, said, want)
		}
	}
	says("in dev,", "2 filter tabs")
	accesstest.Groups(t, cn.Access, nil, "alice", "bob")
	accesstest.WriteSpace(t, cn.Access, "dev", "members = bob:owns\n")
	says("out of dev,", "1 filter tab ")
	var said []string
	for _, filter := range []string{"#old", "#old @me"} {
		tagSettingsUndoLand(t, cn, own, registry(filter), "Change tabs")
		_, err := cn.UndoChangesOp(ph, alice, renamed, "", nil)
		if rf, ok := refusal.RefusalOf(err); !ok || rf.Kind != refusal.RefusedConflict {
			t.Fatalf("dev's tab at %q: %v", filter, err)
		}
		said = append(said, err.Error())
	}
	if said[0] != said[1] {
		t.Errorf("told apart: %q", said)
	}
}
