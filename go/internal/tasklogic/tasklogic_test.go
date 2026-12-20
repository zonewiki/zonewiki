package tasklogic

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/place"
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

// A snapshot's task id is held to the one rule for a task's id
// (place.TaskFolderRE): no leading "_" or "-"; a comment's id keeps its
// own (commentIDRE).
func TestTaskIDRuleIsTheSnapshots(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"t1", "0b6e4f2a-1c3d-4e5f-8a9b-0c1d2e3f4a5b", "a_b-c", "_t", "-t", "", "a/b", strings.Repeat("a", 65)} {
		if got, want := SnapshotIDRE.MatchString(id), place.TaskFolderRE.MatchString(id); got != want {
			t.Errorf("SnapshotIDRE(%q) = %v, TaskFolderRE %v", id, got, want)
		}
	}
	if SnapshotIDRE.MatchString("_t") || SnapshotIDRE.MatchString("-t") {
		t.Error("a leading _ or - taken")
	}
	cs := CleanComments([]byte(`[{"id": "_c1", "text": "hi", "at": "2026-01-01T10:00"}]`))
	if len(cs) != 1 || cs[0].ID != "_c1" {
		t.Errorf("a comment's id: %+v", cs)
	}
}

// restoredUUIDRE: a UUID of version 5 and the RFC 9562 variant (10xx).
var restoredUUIDRE = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-5[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// TestRestoredID: a hand-made id comes back under a folder name, the same
// every time, and two hand-made ids under two.
func TestRestoredID(t *testing.T) {
	ids := []string{"_note1", "-a", "_"}
	for i := range 16 { // enough that a variant left to chance shows
		ids = append(ids, "_n"+strconv.Itoa(i))
	}
	for _, id := range ids {
		got := RestoredID(id)
		if !SnapshotIDRE.MatchString(got) {
			t.Errorf("RestoredID(%q) = %q, no folder name", id, got)
		}
		if !restoredUUIDRE.MatchString(got) {
			t.Errorf("RestoredID(%q) = %q, not a version 5 UUID with the RFC 9562 variant", id, got)
		}
		if again := RestoredID(id); again != got {
			t.Errorf("RestoredID(%q) gave %q, then %q", id, got, again)
		}
	}
	if RestoredID("_note1") == RestoredID("_note2") {
		t.Error("two hand-made ids came back under one")
	}
}
