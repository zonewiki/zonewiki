package gitstore

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// gitBarrierStore: a git store of a task "t" in a.md and nothing in
// b.md, its failAt noting each placing, sync and put-back asked (by
// the file's base, "sync" and "backsync" by their step) and failing the
// ones named in fail; what it noted.
func gitBarrierStore(t *testing.T, fail ...string) (*Store, *[]string) {
	t.Helper()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "t\n", "main/b.md": "\n"})
	var asked []string
	st.failAt = func(what, path string) error {
		if what == "look" {
			return nil
		}
		step := what + " " + filepath.Base(path)
		if what == "sync" || what == "backsync" {
			step = what
		}
		asked = append(asked, step)
		if slices.Contains(fail, step) {
			return errors.New("the disk refused " + step)
		}
		return nil
	}
	return st, &asked
}

// gitBarrierOpen: a git store keeping no history over dir, or over a
// new folder of a task "t" in a.md and nothing in b.md where dir is "".
func gitBarrierOpen(t *testing.T, dir string) *Store {
	t.Helper()
	if dir == "" {
		return gitstoreWith(t, storagetest.Rules(), map[string]string{"main/a.md": "t\n", "main/b.md": "\n"})
	}
	st, err := Open(dir, storagetest.Rules(), Options{NoHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// gitBarrierTexts: a.md's and b.md's texts ("-" for none).
func gitBarrierTexts(t *testing.T, st *Store) [2]string {
	t.Helper()
	var out [2]string
	for i, name := range []string{"main/a.md", "main/b.md"} {
		b, err := os.ReadFile(filepath.Join(st.root, name))
		switch {
		case errors.Is(err, os.ErrNotExist):
			out[i] = "-"
		case err != nil:
			t.Fatal(err)
		default:
			out[i] = string(b)
		}
	}
	return out
}

// gitBarrierMove: the task's move from a.md to b.md, b.md's gain the
// barrier, then a.md's loss and the writes after.
func gitBarrierMove(after ...storage.Write) storage.Landing {
	return storage.Landing{User: "alice", Message: "Move t", Writes: append([]storage.Write{
		{Rel: "main/b.md", Text: storagetest.Text("t\n"), Durable: true}, {Rel: "main/a.md", Text: storagetest.Text("\n")},
	}, after...)}
}

// A barrier syncs the folders of what was placed before any write after
// it is placed, though the store doesn't sync (ZONE_SYNC off); a
// segment's move after its texts' barrier is placed after it (the move
// pass runs per segment).
func TestGitstoreLandSyncsAtItsBarrier(t *testing.T) {
	t.Parallel()
	st, asked := gitBarrierStore(t)
	if _, err := st.Land(context.Background(), gitBarrierMove(storage.Write{Rel: "main/c.md", From: "main/a.md"})); err == nil {
		t.Fatal("a.md written and moved in one segment landed") // NamedTwice
	}
	*asked = nil
	l := gitBarrierMove()
	l.Writes = append(l.Writes[:1], storage.Write{Rel: "main/c.md", From: "main/a.md", Text: storagetest.Text("\n")})
	if _, err := st.Land(context.Background(), l); err != nil {
		t.Fatal(err)
	}
	if want := []string{"write b.md", "sync", "write c.md"}; !slices.Equal(*asked, want) {
		t.Errorf("asked %q, want %q", *asked, want)
	}
}

// A barrier whose sync fails (a removal's folder among them: today's
// dropped error, T6) fails the Landing, taken back whole: nothing
// written, never "landed".
func TestGitstoreLandFailsWhereItsBarrierCantSync(t *testing.T) {
	t.Parallel()
	st, _ := gitBarrierStore(t, "sync")
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/a.md", Durable: true}, {Rel: "main/b.md", Text: storagetest.Text("t\n")},
	}})
	if err == nil || errors.Is(err, storage.ErrNotCommitted) || len(d.Written) != 0 || d.Version != "" {
		t.Errorf("%+v, %v; want the sync's error, nothing written", d, err)
	}
	if got := gitBarrierTexts(t, st); got != [2]string{"t\n", "\n"} {
		t.Errorf("left %q", got)
	}
}

// A Landing with a barrier whose take-back fails stops at that put-back:
// the loss not put back, the gain before the barrier stays (the task in
// one file, never in none); without a barrier every put-back runs.
func TestGitstoreLandsTakeBackStopsAtItsFirstFailure(t *testing.T) {
	t.Parallel()
	st, _ := gitBarrierStore(t, "write c.md", "back a.md")
	d, err := st.Land(context.Background(), gitBarrierMove(storage.Write{Rel: "main/c.md", Text: storagetest.Text("c")}))
	if !errors.Is(err, storage.ErrTakeBack) || !slices.Equal(d.Written, []string{"main/b.md", "main/a.md"}) {
		t.Errorf("%+v, %v; want ErrTakeBack, a.md and b.md left", d, err)
	}
	if got := gitBarrierTexts(t, st); got != [2]string{"\n", "t\n"} {
		t.Errorf("left %q; want the task in b.md", got)
	}
	st, _ = gitBarrierStore(t, "write c.md", "back a.md")
	l := gitBarrierMove(storage.Write{Rel: "main/c.md", Text: storagetest.Text("c")})
	l.Writes[0].Durable = false
	d, err = st.Land(context.Background(), l)
	if !errors.Is(err, storage.ErrTakeBack) || !slices.Equal(d.Written, []string{"main/a.md"}) {
		t.Errorf("no barrier: %+v, %v; want ErrTakeBack, a.md left", d, err)
	}
	if got := gitBarrierTexts(t, st); got != [2]string{"\n", "\n"} {
		t.Errorf("no barrier: left %q; want b.md put back", got)
	}
}

// A take-back that crosses a barrier backwards syncs the put-backs first;
// where that fails it stops there: the later segment put back, the
// earlier one as its writes left it. A rel written in both segments
// holds its first write's text then (its second write's put-back), and
// only the full take-back brings back what it held before the Landing.
func TestGitstoreLandsTakeBackSyncsBeforeCrossingABarrier(t *testing.T) {
	t.Parallel()
	swap := func() storage.Landing { // a.md: t → u, b.md: u → t, each file named once per segment
		return storage.Landing{User: "alice", Writes: []storage.Write{
			{Rel: "main/a.md", Text: storagetest.Text("t u\n")}, {Rel: "main/b.md", Text: storagetest.Text("t u\n"), Durable: true},
			{Rel: "main/a.md", Text: storagetest.Text("u\n")}, {Rel: "main/b.md", Text: storagetest.Text("t\n")}, {Rel: "main/c.md", Text: storagetest.Text("c")},
		}}
	}
	st, asked := gitBarrierStore(t, "write c.md", "backsync")
	d, err := st.Land(context.Background(), swap())
	if !errors.Is(err, storage.ErrTakeBack) || !slices.Equal(d.Written, []string{"main/a.md", "main/b.md"}) {
		t.Errorf("%+v, %v; want ErrTakeBack, a.md and b.md left", d, err)
	}
	if got := gitBarrierTexts(t, st); got != [2]string{"t u\n", "t u\n"} {
		t.Errorf("left %q; want each at its first write", got)
	}
	if want := []string{"write a.md", "write b.md", "sync", "write a.md", "write b.md", "write c.md", "back b.md", "back a.md", "backsync"}; !slices.Equal(*asked, want) {
		t.Errorf("asked %q, want %q", *asked, want)
	}
	st, _ = gitBarrierStore(t, "write c.md")
	if d, err := st.Land(context.Background(), swap()); err == nil || errors.Is(err, storage.ErrNotCommitted) || len(d.Written) != 0 {
		t.Errorf("%+v, %v; want the write's own error, nothing left", d, err)
	}
	if got := gitBarrierTexts(t, st); got != [2]string{"t\n", "\n"} {
		t.Errorf("left %q; want both as before", got)
	}
}

// A Landing with a barrier copies a put-back across file systems synced
// though the store doesn't sync (ZONE_SYNC off): the take-back syncs only
// folders before crossing the barrier backwards. Without a barrier it
// syncs as the store does. (A real cross-file-system take-back is
// TestGitstoreLandSetsAsideAcrossFileSystems; an fsync can't be seen.)
func TestGitstoreLandCopiesBackSyncedWithABarrier(t *testing.T) {
	t.Parallel()
	st := gitBarrierOpen(t, "")
	for durable, want := range map[bool]bool{true: true, false: false} {
		l := gitBarrierMove()
		l.Writes[0].Durable = durable
		p, err := st.plan(l)
		if err != nil || p.backSynced() != want {
			t.Errorf("durable %v: copied back synced %v, %v; want %v", durable, p != nil && p.backSynced(), err, want)
		}
	}
}
