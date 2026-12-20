package access

import (
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// TestSaysListCameToReadsTheSubjectsAsBefore: the subjects that tell a
// reader a list came to a place they see, as Zonewiki has written them
// (tasklists_place_test.go's fixtures), say so, and nothing else does:
// not a suffix after them, another list, another place or another verb.
func TestSaysListCameToReadsTheSubjectsAsBefore(t *testing.T) {
	dev, shared, alice := taskmodel.SpaceOwner("dev"), taskmodel.SharedOwner(), taskmodel.UserOwner("alice")
	shed := taskmodel.PrivateSpaceOwner("alice", "shed")
	for _, c := range []struct {
		msg   string
		owner Owner
		want  bool
	}{
		{"Move list #board to the space dev", dev, true},
		{"Move list #board to the main space", shared, true},
		{"Move list #board to the main space", alice, true},
		{"Move list #board to the private space shed", shed, true}, // Make private
		{"Move list #board to the main space", shed, false},
		{"Move list #board to the private space shed", alice, false},
		{"Move list #board to the private space garden", shed, false},
		{"Share list #board with the group dev", dev, true},
		{"Move list #board in from another space", dev, true}, // the part in dev's store of a move across stores
		{"Move list #board out to another space", shared, false},
		{"Move list #boards in from another space", dev, false},
		{"Share list #board", shared, true},
		{"Share list #board", alice, false},
		{"Share list #board", dev, false},
		{"Share list #board with the group dev", shared, false},
		{"Move list #board to the space dev: via the assistant", dev, false},
		{"Move list #board to the space ops", dev, false},
		{"Move list #boards to the space dev", dev, false},
		{"Rename list #board to the space dev", dev, false},
		{"Revert \"Move list #board to the space dev\"", dev, false},
	} {
		if got := SaysListCameTo(c.msg, "board", c.owner); got != c.want {
			t.Errorf("saysListCameTo(%q, board, %q) = %v, want %v", c.msg, c.owner, got, c.want)
		}
	}
	// Make private's list moves (carryList) say the private space by its name.
	if got := commitwords.ListMovedTo.Say("board", tasksyntax.PlaceWords(shed).String()); got != "Move list #board to the private space shed" {
		t.Errorf("a move into a private space says %q", got)
	}
	for msg, want := range map[string]bool{
		"Create list #board":                 true,
		"Rename list #old to #board":         true,
		"Move list #board-2 to dev":          false,
		"Move list #boarding to dev":         false,
		"Delete list #board, #x":             true,
		"Update notes/board":                 false,
		"Restore a task moved out of #board": true,
	} {
		if got := NamesList(msg, "board"); got != want {
			t.Errorf("namesList(%q, board) = %v, want %v", msg, got, want)
		}
	}
}
