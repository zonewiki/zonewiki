package taskfiles

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// openMoves4g3IDs: the ids of tasks, in their order.
func openMoves4g3IDs(tasks []*Task) string {
	var ids []string
	for _, t := range tasks {
		ids = append(ids, t.ID)
	}
	return strings.Join(ids, " ")
}

// The old copy of a task an open move took to another file (x, moved
// out of the shared file) is read by no one; where the open moves can't
// be told, a write's read is refused (ErrCorrupt) and a reader sees
// both copies. That answer is kept only for the write in progress: a
// read outside a write asks again, and so does the next write.
func TestOpenMovesHideTheOldCopyAndFailClosed(t *testing.T) {
	f := newStore(t, "alice")
	path := filepath.Join(f.root, "_tasks", "tasks.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`[{"id":"a","title":"A"},{"id":"x","title":"X"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	var fail error
	f.OpenMoves = func() ([]OpenMove, error) {
		return []OpenMove{{Placed: []string{"spaces/dev/_tasks/tasks.json"}, Open: []string{"_tasks/tasks.json"}, Moved: []string{"x"}}}, fail
	}
	strict := func(when, want string) {
		t.Helper()
		got, err := f.ReadStrict(path)
		switch {
		case want == "" && !errors.Is(err, ErrCorrupt):
			t.Errorf("%s: a write reads %q, %v; want it refused", when, openMoves4g3IDs(got), err)
		case want != "" && (err != nil || openMoves4g3IDs(got) != want):
			t.Errorf("%s: a write reads %q, %v; want %q", when, openMoves4g3IDs(got), err, want)
		}
	}
	lenient := func(when, want string) {
		t.Helper()
		if got := openMoves4g3IDs(f.ReadLenient(path)); got != want {
			t.Errorf("%s: a reader reads %q, want %q", when, got, want)
		}
	}
	strict("open move", "a")
	lenient("open move", "a")
	fail = errors.New("the sequences can't be listed")
	strict("not told", "")
	lenient("not told", "a x")
	fail = nil
	strict("told again", "a")
	f.Lock()
	fail = errors.New("the sequences can't be listed")
	strict("not told in a write", "")
	fail = nil
	strict("the same write", "")
	f.Unlock()
	strict("the next read", "a")
	f.Lock()
	strict("the next write", "a")
	f.Unlock()
}
