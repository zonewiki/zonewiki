package taskfiles

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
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
// be told, a write's read is refused (ErrCorrupt) and a reader reads
// without the old copies the last told moves took (never both copies).
// That answer is kept only for the write in progress: a read outside a
// write asks again, and so does the next write.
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
		if fail != nil {
			return nil, fail
		}
		return []OpenMove{{Placed: []string{"spaces/dev/_tasks/tasks.json"}, Open: []string{"_tasks/tasks.json"}, Moved: []string{"x"}}}, nil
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
	lenient("not told", "a")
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

// A read operation outside a write (Open, over the shared file and
// alice's own) asks the open moves once, not once per file; the next
// operation asks again.
func TestOpenMovesAskedOncePerRead(t *testing.T) {
	f := newStore(t, "alice")
	for id, rel := range map[string]string{"a": "_tasks/tasks.json", "b": "spaces/~/alice/_tasks/tasks.json"} {
		path := filepath.Join(f.root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(`[{"id":"`+id+`","title":"A"}]`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	asked := 0
	f.OpenMoves = func() ([]OpenMove, error) { asked++; return nil, nil }
	for i := 1; i <= 2; i++ {
		if got := openMoves4g3IDs(f.Open(asker.User("alice"))); got != "a b" && got != "b a" {
			t.Errorf("alice reads %q, want a and b", got)
		}
		if asked != i {
			t.Errorf("after %d reads the open moves were asked %d times, want %d", i, asked, i)
		}
	}
}

// Where the open moves can't be told from the first read on (nothing
// told since the server started, or an intent that can't be read), no
// reader reads a task twice (its copy in the file an open move took it
// from and its copy in the file it went to): a read keeps one copy of
// each id; a write's read is refused, an unreadable intent's with its
// own words, never as "retry".
func TestOpenMoves4b1NeverToldReadsOnce(t *testing.T) {
	for _, fail := range []error{fmt.Errorf("the sequence s1: %w", ErrMoveUnreadable), errors.New("the sequences can't be listed")} {
		f := newStore(t, "alice")
		for rel, body := range map[string]string{"_tasks/tasks.json": `[{"id":"a","title":"A"},{"id":"x","title":"X"}]`, "spaces/~/alice/_tasks/tasks.json": `[{"id":"x","title":"X moved"}]`} {
			path := filepath.Join(f.root, filepath.FromSlash(rel))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		f.OpenMoves = func() ([]OpenMove, error) { return nil, fail }
		n := 0
		for _, tk := range f.Every() {
			if tk.ID == "x" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%v: x read %d times, want once", fail, n)
		}
		_, err := f.ReadStrict(filepath.Join(f.root, "_tasks", "tasks.json"))
		if errors.Is(fail, ErrMoveUnreadable) != errors.Is(err, ErrMoveUnreadable) || err == nil {
			t.Errorf("%v: a write's read answers %v", fail, err)
		}
		if errors.Is(fail, ErrMoveUnreadable) && strings.Contains(err.Error(), "retry") {
			t.Errorf("a write's read says %q, want no retry", err)
		}
	}
}

// An open move whose files a landing took over is closed only where its
// task files can be read and hold none of the tasks it still hides: one
// that can't be read keeps it open, never read as holding none.
func TestOpenMoves4b5UnreadableFileKeepsTheMove(t *testing.T) {
	for _, body := range []string{`[{"id":"a","title":"A"}]`, `not a task list`, `[{"id":"x","title":"X"}]`} {
		f := newStore(t, "alice")
		path := filepath.Join(f.root, "_tasks", "tasks.json")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		f.OpenMoves = func() ([]OpenMove, error) {
			return []OpenMove{{ID: "s1", Open: []string{"_tasks/tasks.json", "_tasks/files/x/_assets/a.png"}, Moved: []string{"x"}}}, nil
		}
		var closed []string
		f.CloseMove = func(id string) error { closed = append(closed, id); return nil }
		f.closeGivenBack(storage.Landing{Writes: []storage.Write{{Rel: "_tasks/tasks.json"}}, Expect: []storage.Expect{{Rel: "_tasks/files/x/_assets/a.png"}}})
		if want := strings.HasPrefix(body, `[{"id":"a"`); want != (len(closed) == 1) {
			t.Errorf("%s: closed %v, want closed %v", body, closed, want)
		}
	}
}
