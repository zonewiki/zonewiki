package content

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"

	"zonewiki/internal/commitwords"
	"zonewiki/internal/taskmodel"
)

// TestSaysListCameToReadsTheSubjectsAsBefore: the subjects that tell a
// reader a list came to a place they see, as Zonewiki has written them
// (tasklists_place_test.go's fixtures), say so, and nothing else does:
// not a suffix after them, another list, another place or another verb.
func TestSaysListCameToReadsTheSubjectsAsBefore(t *testing.T) {
	dev, shared, alice := taskmodel.SpaceOwner("dev"), taskmodel.SharedOwner, taskmodel.UserOwner("alice")
	shed := taskmodel.PrivateSpaceOwner("alice", "shed")
	for _, c := range []struct {
		msg   string
		owner access.Owner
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
		if got := access.SaysListCameTo(c.msg, "board", c.owner); got != c.want {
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
		if got := access.NamesList(msg, "board"); got != want {
			t.Errorf("namesList(%q, board) = %v, want %v", msg, got, want)
		}
	}
}

// oldStatusMessage and oldMovedMessage: tasklogic.StatusMessage and tasklogic.MovedMessage
// as they were before the table.
func oldStatusMessage(data jsonobj.Obj, st tasklogic.StatusChange, didSkip bool) string {
	switch {
	case didSkip:
		return "Skip task"
	case data.Has("wont_do"):
		if !st.WontDo {
			return "Reopen task"
		}
		return "Close task as won't do"
	case data.Has("completed"):
		if !st.Done {
			return "Uncomplete task"
		}
		return "Complete task"
	}
	return "Update task"
}

func oldMovedMessage(msg string, tasks bool) string {
	words := "Move task to another space"
	if tasks {
		words = "Move tasks to another space"
	}
	if msg == "Update task" || msg == "Update tasks" {
		return words
	}
	return words + " and " + strings.ToLower(msg[:1]) + msg[1:]
}

// TestTaskUpdateSubjectsAreSpelledAsBefore: a task's update, said in
// steps (tasklogic.StatusMessage, then tasklogic.MovedMessage when it went to another space,
// then the suffix of who wrote it), is byte for byte what it was, for
// every status asked and any suffix; the batches' words of the web
// (commitwords.TasksUpdated and the rest) go through tasklogic.MovedMessage the same way.
func TestTaskUpdateSubjectsAreSpelledAsBefore(t *testing.T) {
	var datas []jsonobj.Obj
	for _, keys := range [][]string{nil, {"wont_do"}, {"completed"}, {"wont_do", "completed"}} {
		d := jsonobj.Obj{}
		for _, k := range keys {
			d.Set(k, true)
		}
		datas = append(datas, d)
	}
	var said []string
	for _, d := range datas {
		for _, st := range []tasklogic.StatusChange{{}, {WontDo: true}, {Done: true}, {WontDo: true, Done: true}} {
			for _, skip := range []bool{false, true} {
				if got, want := tasklogic.StatusMessage(d, st, skip), oldStatusMessage(d, st, skip); got != want {
					t.Errorf("StatusMessage(%v, %+v, %v) = %q, was %q", d, st, skip, got, want)
				}
				said = append(said, tasklogic.StatusMessage(d, st, skip))
			}
		}
	}
	for _, w := range []commitwords.Word{commitwords.TasksUpdated, commitwords.TasksReopened, commitwords.TasksClosedWontDo, commitwords.TasksCompleted} {
		said = append(said, w.Say())
	}
	for _, msg := range said {
		for _, tasks := range []bool{false, true} {
			for _, suffix := range hostileNames {
				if got, want := tasklogic.MovedMessage(msg, tasks)+suffix, oldMovedMessage(msg, tasks)+suffix; got != want {
					t.Errorf("MovedMessage(%q, %v)+%q = %q, was %q", msg, tasks, suffix, got, want)
				}
			}
		}
	}
}

// hostileNames: names a writer may give a slot that look like the words
// around it, a slot, a mark, a line break or a regular expression.
var hostileNames = []string{
	"recipes", "", "%s", "a%sb", "x to #y", "#", "##x", "x\ny", "café", "Update task",
	`$1\`, " with the group dev", ": via the assistant (connection x)",
}
