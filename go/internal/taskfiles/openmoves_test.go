package taskfiles

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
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

// openMovesBackStore: alice's x moved to her file from the shared one,
// beside a, by the open move s1, its loss (the shared file) left, or
// pending for the start; GiveBack noted in *calls ("s1 x given") and
// failing for the move named fail, a move given x back no longer naming
// it (its intent); CloseMove noted in *closed.
func openMovesBackStore(t *testing.T, pending bool, fail string) (f *fixture, calls, closed *[]string) {
	f = newStore(t, "alice")
	f.put(t, "_tasks/tasks.json", `[{"id":"a","title":"A"},{"id":"x","title":"X"}]`)
	f.put(t, "spaces/~/alice/_tasks/tasks.json", `[{"id":"x","title":"X"}]`)
	m := OpenMove{ID: "s1", Placed: []string{"spaces/~/alice/_tasks/tasks.json"}, Open: []string{"_tasks/tasks.json"}, Moved: []string{"x"}}
	if pending {
		m.Pending = m.Open
	}
	moves := []OpenMove{m}
	f.OpenMoves = func() ([]OpenMove, error) { return slices.Clone(moves), nil }
	calls, closed = new([]string), new([]string)
	f.GiveBack = func(id string, ids []string, given bool) error {
		*calls = append(*calls, fmt.Sprintf("%s %s %v", id, strings.Join(ids, " "), given))
		if id == fail {
			return errors.New("the intent can't be written")
		}
		for i := range moves {
			if moves[i].ID == id && given {
				moves[i].Moved = slices.DeleteFunc(slices.Clone(moves[i].Moved), func(m string) bool { return slices.Contains(ids, m) })
			}
		}
		return nil
	}
	f.CloseMove = func(id string) error { *closed = append(*closed, id); return nil }
	return f, calls, closed
}

// openMovesBackWrite: alice files x back under the shared owner, beside a.
func openMovesBackWrite(f *fixture) error {
	return durableMovesWrite(f, []*Task{task("a", taskmodel.SharedOwner(), ""), task("x", taskmodel.SharedOwner(), "")}, nil)
}

// A task moved back into the file an open move took it from is given
// back in the move's intent as the write lands (its copy put back no
// longer hidden), and the move, left nothing to do, is closed: the
// shared file holds x again, read once, the shared owner's.
func TestOpenMovesATaskMovedBackIsGivenBackAndItsMoveClosed(t *testing.T) {
	f, calls, closed := openMovesBackStore(t, false, "")
	if err := openMovesBackWrite(f); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(*calls, []string{"s1 x true"}) || !slices.Equal(*closed, []string{"s1"}) {
		t.Errorf("given back %v, closed %v; want s1 x given and s1 closed", *calls, *closed)
	}
	if got := f.ids(t, "_tasks/tasks.json"); !slices.Equal(got, []string{"a", "x"}) {
		t.Errorf("the shared file holds %v, want a x", got)
	}
	if tk := f.Find("x"); tk == nil || tk.Owner != taskmodel.SharedOwner() {
		t.Errorf("x found as %v, want the shared owner's", tk)
	}
}

// A task moved back into a file whose old copy the start may still take
// away (Pending) is refused (ErrMoveUnfinished) before anything is
// noted or landed.
func TestOpenMovesAMoveBackWaitsForAPendingStart(t *testing.T) {
	f, calls, closed := openMovesBackStore(t, true, "")
	landings := landingCaught(f)
	if err := openMovesBackWrite(f); !errors.Is(err, ErrMoveUnfinished) {
		t.Errorf("moved back over a pending loss: %v, want ErrMoveUnfinished", err)
	}
	if len(*calls)+len(*closed)+len(*landings) > 0 {
		t.Errorf("given back %v, closed %v, %d landings; want none", *calls, *closed, len(*landings))
	}
}

// A move back whose landing is refused whole is no longer given back
// (the old copy hidden again); one that can't be noted in its move's
// intent refuses the write, those noted before it taken back, nothing
// landed; with no one to note it, refused too.
func TestOpenMovesAMoveBackRefusedIsTakenBack(t *testing.T) {
	f, calls, closed := openMovesBackStore(t, false, "")
	f.Land = func(string, string, Touches, storage.Landing) (storage.Landed, error) {
		return storage.Landed{}, errors.New("the disk is full")
	}
	if err := openMovesBackWrite(f); err == nil {
		t.Error("a refused landing answered saved")
	}
	if !slices.Equal(*calls, []string{"s1 x true", "s1 x false"}) || len(*closed) > 0 {
		t.Errorf("refused whole: given back %v, closed %v; want s1 given, then not", *calls, *closed)
	}

	f, calls, _ = openMovesBackStore(t, false, "s2")
	landings := landingCaught(f)
	if err := f.giveBack(map[string][]string{"s1": {"x"}, "s2": {"y"}}, true); err == nil || !strings.Contains(err.Error(), "can't be noted") {
		t.Errorf("s2 not noted: %v", err)
	}
	if !slices.Equal(*calls, []string{"s1 x true", "s2 y true", "s1 x false"}) || len(*landings) > 0 {
		t.Errorf("s2 not noted: %v, %d landings; want s1 taken back", *calls, len(*landings))
	}

	f, _, _ = openMovesBackStore(t, false, "")
	f.GiveBack = nil
	landings = landingCaught(f)
	if err := openMovesBackWrite(f); err == nil || len(*landings) > 0 {
		t.Errorf("no one to note it: %v, %d landings; want refused", err, len(*landings))
	}
}

// OldCopyAt: a file of an open move's part not in place holds an old
// copy, pending where the start may still take it; a file in place, or
// of no move, none; where the moves can't be told, the error.
func TestOpenMovesOldCopyAt(t *testing.T) {
	f := newStore(t, "alice")
	var fail error
	f.OpenMoves = func() ([]OpenMove, error) {
		return []OpenMove{
			{ID: "s1", Placed: []string{"new"}, Open: []string{"left", "pending"}, Pending: []string{"pending"}},
			{ID: "s2", Placed: []string{"both"}, Open: []string{"both"}},
		}, fail
	}
	for rel, want := range map[string][2]bool{"left": {true, false}, "pending": {true, true}, "new": {}, "both": {}, "none": {}} {
		open, pending, err := f.OldCopyAt(rel)
		if err != nil || [2]bool{open, pending} != want {
			t.Errorf("%s: open %v, pending %v, %v; want %v", rel, open, pending, err, want)
		}
	}
	fail = errors.New("the sequences can't be listed")
	if open, _, err := f.OldCopyAt("left"); err == nil || open {
		t.Errorf("not told: open %v, %v; want the error", open, err)
	}
}

// MovesWord changes where the open moves do: "" for none (or one store),
// a word of its own where they can't be told.
func TestOpenMovesWord(t *testing.T) {
	f := newStore(t, "alice")
	if w := f.MovesWord(); w != "" {
		t.Errorf("one store: %q", w)
	}
	var moves []OpenMove
	var fail error
	f.OpenMoves = func() ([]OpenMove, error) { return moves, fail }
	if w := f.MovesWord(); w != "" {
		t.Errorf("no open move: %q", w)
	}
	moves = []OpenMove{{ID: "s1", Open: []string{"_tasks/tasks.json"}, Moved: []string{"x"}}}
	one := f.MovesWord()
	moves[0].Moved = []string{"x", "y"}
	if two := f.MovesWord(); one == "" || two == "" || one == two {
		t.Errorf("two moves' words %q and %q, want two words", one, two)
	}
	fail = errors.New("the sequences can't be listed")
	if w := f.MovesWord(); w != "unknown" || w == one {
		t.Errorf("not told: %q", w)
	}
}
