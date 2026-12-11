package tasklogic

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
)

// oldStatusMessage and oldMovedMessage: StatusMessage and MovedMessage
// as they were before the table.
func oldStatusMessage(data jsonobj.Obj, st StatusChange, didSkip bool) string {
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
// steps (StatusMessage, then MovedMessage when it went to another space,
// then the suffix of who wrote it), is byte for byte what it was, for
// every status asked and any suffix; the batches' words of the web
// (commitwords.TasksUpdated and the rest) go through MovedMessage the same way.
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
		for _, st := range []StatusChange{{}, {WontDo: true}, {Done: true}, {WontDo: true, Done: true}} {
			for _, skip := range []bool{false, true} {
				if got, want := StatusMessage(d, st, skip), oldStatusMessage(d, st, skip); got != want {
					t.Errorf("StatusMessage(%v, %+v, %v) = %q, was %q", d, st, skip, got, want)
				}
				said = append(said, StatusMessage(d, st, skip))
			}
		}
	}
	for _, w := range []commitwords.Word{commitwords.TasksUpdated, commitwords.TasksReopened, commitwords.TasksClosedWontDo, commitwords.TasksCompleted} {
		said = append(said, w.Say())
	}
	for _, msg := range said {
		for _, tasks := range []bool{false, true} {
			for _, suffix := range hostileNames {
				if got, want := MovedMessage(msg, tasks)+suffix, oldMovedMessage(msg, tasks)+suffix; got != want {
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

func TestRenamedTags(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in, want []string
		changed  bool
	}{
		{[]string{"a", "Shop", "b"}, []string{"a", "food", "b"}, true},
		{[]string{"food", "shop"}, []string{"food"}, true},
		{[]string{"Food", "shop"}, []string{"Food"}, true},
		{[]string{"a"}, []string{"a"}, false},
		{[]string{}, []string{}, false},
	} {
		got, changed := RenamedTags(c.in, "shop", "food")
		if !slices.Equal(got, c.want) || changed != c.changed {
			t.Errorf("%q: got %q %v", c.in, got, changed)
		}
	}
}
