package taskfiles

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// madeInPartErr: a landing across stores whose first part landed and
// whose rest answered err (as pagefiles.WrittenAnyway says it: Written).
type madeInPartErr struct{ err error }

func (e madeInPartErr) Error() string { return "made in part: " + e.err.Error() }
func (e madeInPartErr) Unwrap() error { return e.err }
func (e madeInPartErr) Written() bool { return true }

const (
	madeInPartShared = "main/_tasks/tasks.json"
	madeInPartAlice  = "~/alice/home/_tasks/tasks.json"
)

// madeInPartStore: a store whose shared file holds a and x and alice's
// x (x moved from the shared file to alice's, its loss not in place),
// its open moves those *moves says, or *fail.
func madeInPartStore(t *testing.T) (f *fixture, moves *[]OpenMove, fail *error) {
	f = newStore(t, "alice")
	f.put(t, madeInPartShared, `[{"id":"a","title":"A"},{"id":"x","title":"X"}]`)
	f.put(t, madeInPartAlice, `[{"id":"x","title":"X"}]`)
	moves, fail = new([]OpenMove), new(error)
	f.OpenMoves = func() ([]OpenMove, error) { return *moves, *fail }
	return f, moves, fail
}

// madeInPartMove: the open move of x from the shared file to alice's,
// its loss left; moved: the ids its intent names.
func madeInPartMove(moved ...string) []OpenMove {
	return []OpenMove{{ID: "s1", Placed: []string{madeInPartAlice}, Open: []string{madeInPartShared}, Moved: moved}}
}

// A landing across stores made in part is a whole move only where every
// file that gains is in place, still with the tasks it was given (as far
// as it can be read), none of them is written again as a loss,
// and each loss not in place has the tasks the gains hold superseded
// (its intent names them); a move whose open moves can't be told isn't.
func TestMadeInPartMovedWholeOnlyWithEveryGainPlacedAndTheOldCopyHidden(t *testing.T) {
	gainLoss := []storage.Write{{Rel: madeInPartAlice}, {Rel: madeInPartShared}}
	for _, c := range []struct {
		name    string
		writes  []storage.Write
		gains   int
		written []string
		moves   []OpenMove
		fail    error
		want    bool
		back    string // what alice's file holds since; "": as placed
	}{
		{"the loss left, x superseded", gainLoss, 1, []string{madeInPartAlice}, madeInPartMove("x"), nil, true, ""},
		{"the loss in place", gainLoss, 1, []string{madeInPartAlice, madeInPartShared}, nil, nil, true, ""},
		{"the loss not in place, no open move", gainLoss, 1, []string{madeInPartAlice}, nil, nil, false, ""},
		{"gains counted past the writes", gainLoss[:1], 5, []string{madeInPartAlice}, nil, nil, true, ""},
		{"a gain not in place", gainLoss, 1, nil, madeInPartMove("x"), nil, false, ""},
		{"the intent doesn't name x", gainLoss, 1, []string{madeInPartAlice}, madeInPartMove("a"), nil, false, ""},
		{"a file that gains and loses", append(slices.Clone(gainLoss), storage.Write{Rel: madeInPartAlice}), 1, []string{madeInPartAlice}, madeInPartMove("x"), nil, false, ""},
		{"the moves can't be told", gainLoss, 1, []string{madeInPartAlice}, madeInPartMove("x"), errors.New("the sequences can't be listed"), false, ""},
		{"x put back out of the new file", gainLoss, 1, []string{madeInPartAlice}, madeInPartMove("x"), nil, false, `[{"id":"b","title":"B"}]`},
		{"the new file can't be read", gainLoss, 1, []string{madeInPartAlice}, madeInPartMove("x"), nil, true, "[{"},
	} {
		f, moves, fail := madeInPartStore(t)
		*moves, *fail = c.moves, c.fail
		tl := &taskLanding{writes: c.writes, gains: c.gains, last: map[string][]*Task{madeInPartAlice: {{ID: "x"}}}}
		if c.back != "" {
			f.put(t, madeInPartAlice, c.back)
		}
		if got := f.movedWhole(tl, storage.Landed{Written: c.written}, nil); got != c.want {
			t.Errorf("%s: moved whole %v, want %v", c.name, got, c.want)
		}
	}
}

// The open losses are the files of the open moves' parts not in place:
// a file one move placed and left open isn't, unless another move left
// it; asked again each time (a write's kept answer forgotten), their
// error answered.
func TestMadeInPartOpenLossesAreTheFilesNotInPlace(t *testing.T) {
	f, moves, fail := madeInPartStore(t)
	*moves = []OpenMove{{ID: "s1", Placed: []string{"A"}, Open: []string{"A", "B"}}}
	f.Lock()
	defer f.Unlock()
	got, err := f.openLosses()
	if err != nil || got["A"] || !got["B"] {
		t.Errorf("one move: %v, %v; want B alone", got, err)
	}
	*moves = append(*moves, OpenMove{ID: "s2", Open: []string{"A"}})
	if got, err = f.openLosses(); err != nil || !got["A"] || !got["B"] {
		t.Errorf("A left by a second move: %v, %v; want A and B", got, err)
	}
	*fail = errors.New("the sequences can't be listed")
	if got, err = f.openLosses(); err == nil || got != nil {
		t.Errorf("not told: %v, %v; want the error", got, err)
	}
}

// A landing not committed has left a sequence's file out of place where the
// open moves now name one of its files as not in place, or can't be told or
// don't, unless every file is in place with its last text, the registries
// too; never where a write couldn't be taken back.
func TestMadeInPartSequenceLeftUnlessAllIsInPlace(t *testing.T) {
	notCommitted, untold := madeInPartErr{storage.ErrNotCommitted}, errors.New("the sequences can't be listed")
	both, both2 := []storage.Write{{Rel: madeInPartAlice}, {Rel: madeInPartShared}}, []string{madeInPartAlice, madeInPartShared}
	now := `[{"id":"x","title":"X"}]` // alice's file, as it lies
	twice := func(last string) []storage.Write {
		return append(slices.Clone(both), storage.Write{Rel: madeInPartAlice, Text: &last})
	}
	for _, c := range []struct {
		name    string
		moves   []OpenMove
		fail    error
		err     error
		writes  []storage.Write
		written []string
		reg     bool // a registry of the write's is still pending
		want    bool
	}{
		{"its loss open", madeInPartMove("x"), nil, notCommitted, both, both2, false, true},
		{"no open move", nil, nil, notCommitted, both, both2, false, false},
		{"no open move, its loss not in place", nil, nil, notCommitted, both, both2[:1], false, true},
		{"no open move, a registry pending", nil, nil, notCommitted, both, both2, true, true},
		{"another file open", []OpenMove{{ID: "s1", Open: []string{"main/_tasks/other.json"}}}, nil, notCommitted, both, both2, false, false},
		{"its registry open", []OpenMove{{ID: "s1", Open: []string{"main/_tasks/lists.json"}}}, nil, notCommitted, both, both2, true, true},
		{"not taken back", madeInPartMove("x"), nil, madeInPartErr{errors.Join(storage.ErrNotCommitted, storage.ErrTakeBack)}, both, both2, false, false},
		{"the moves can't be told", madeInPartMove("x"), untold, notCommitted, both, both2, false, false},
		{"can't be told, its loss not in place", nil, untold, notCommitted, both, both2[:1], false, true},
		{"can't be told, a registry pending", nil, untold, notCommitted, both, both2, true, true},
		{"can't be told, a file's second write in place", nil, untold, notCommitted, twice(now), both2, false, false},
		{"unseen, a file written twice not to be read", nil, nil, madeInPartErr{errors.Join(storage.ErrNotCommitted, storage.ErrUnsure)}, twice(now), both2, false, false},
		{"not committed, a file written twice not to be read", nil, nil, notCommitted, twice(now), both2, false, true},
		{"unseen, a file's second write not in place", nil, nil, madeInPartErr{errors.Join(storage.ErrNotCommitted, storage.ErrUnsure)}, twice("[]"), both2, false, true},
		{"can't be told, a file's second write not", nil, untold, notCommitted, twice("[]"), both2, false, true},
	} {
		f, moves, fail := madeInPartStore(t)
		*moves, *fail = c.moves, c.fail
		if strings.Contains(c.name, "not to be read") {
			path := filepath.Join(f.Root(), filepath.FromSlash(madeInPartAlice))
			if _, err := os.Lstat(path); err != nil { // no file: the wiki kept in SQLite
				continue
			}
			if err := errors.Join(os.Remove(path), os.Symlink(filepath.Base(path), path)); err != nil { // a link to itself
				t.Fatal(err)
			}
		}
		var regs []string
		f.Lock()
		if c.reg {
			paths, err := f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "garden"}}})
			if err != nil {
				t.Fatal(err)
			}
			regs = []string{f.relIn(paths[0])}
		}
		tl := &taskLanding{writes: c.writes, gains: 1}
		if got := f.sequenceLeft(tl, regs, storage.Landed{Written: c.written}, c.err); got != c.want {
			t.Errorf("%s: sequence left %v, want %v", c.name, got, c.want)
		}
		f.Unlock()
	}
}

// A landing made in part answers saved (its version) where the move is
// whole, with ErrNotCommitted where that is what its rest said, and
// ErrChanged, no version, where it isn't. A registry the write wrote,
// still pending, lands alone where the rest was refused as changed (it
// never lands again) and stays pending where the rest is the start's: the
// lists aren't as they were to be, so that isn't said to be saved.
func TestMadeInPartAnswerSavedOnlyForAWholeMove(t *testing.T) {
	for _, c := range []struct {
		name      string
		moved     string
		err       error
		want      string
		wantErr   error
		landsRegs bool
	}{
		{"whole, the rest changed", "x", storage.ErrChanged, "v1", nil, true},
		{"whole, no registry, the rest not committed", "x", storage.ErrNotCommitted, "v1", storage.ErrNotCommitted, false},
		{"whole, the rest the start's", "x", errors.New("no space left on device"), "", ErrListStays, false},
		{"not whole", "a", storage.ErrChanged, "", ErrChanged, true},
	} {
		f, moves, _ := madeInPartStore(t)
		*moves = madeInPartMove(c.moved)
		f.Lock()
		paths, err := f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "garden"}}})
		if err != nil {
			t.Fatal(err)
		}
		commits := len(f.commits)
		tl := &taskLanding{writes: []storage.Write{{Rel: madeInPartAlice}, {Rel: madeInPartShared}}, gains: 1}
		d := storage.Landed{Written: []string{madeInPartAlice}, Version: "v1"}
		regs := []string{f.relIn(paths[0])}
		if strings.Contains(c.name, "no registry") {
			regs = nil
		}
		got, err := f.madeInPartAnswer(asker.User("alice"), "Move x", tl, regs, d, madeInPartErr{c.err})
		if got != c.want || !errors.Is(err, c.wantErr) || (c.wantErr == nil) != (err == nil) {
			t.Errorf("%s: answered %q, %v; want %q, %v", c.name, got, err, c.want, c.wantErr)
		}
		landed := len(f.commits) > commits && strings.HasSuffix(f.commits[len(f.commits)-1], "|main/_tasks/lists.json")
		if landed != c.landsRegs || f.Pending(paths...) == c.landsRegs {
			t.Errorf("%s: the registry landed alone %v (pending %v), want landed %v", c.name, landed, f.Pending(paths...), c.landsRegs)
		}
		f.Unlock()
	}
}

// A later part that couldn't be looked at before its commit is never answered as
// plainly saved: where it gains a task the change isn't saved, though its
// files are named as written; where it only drops what the parts before gained, the
// change is saved, not committed.
func TestMadeInPartAnswerOfAPartUnseen(t *testing.T) {
	both := []string{madeInPartAlice, madeInPartShared}
	for name, c := range map[string]struct {
		open OpenMove
		want error
	}{
		"a gain": {OpenMove{ID: "s1", Placed: []string{madeInPartShared}, Open: []string{madeInPartAlice}, Moved: []string{"x"}}, ErrChanged},
		"a loss": {madeInPartMove("x")[0], storage.ErrNotCommitted},
	} {
		f, moves, _ := madeInPartStore(t)
		*moves = []OpenMove{c.open}
		f.Lock()
		tl := &taskLanding{writes: []storage.Write{{Rel: madeInPartAlice}, {Rel: madeInPartShared}}, gains: 1}
		_, err := f.madeInPartAnswer(asker.User("alice"), "Move x", tl, nil, storage.Landed{Written: both, Version: "v1"},
			madeInPartErr{errors.Join(storage.ErrChanged, storage.ErrUnsure)})
		f.Unlock()
		if !errors.Is(err, c.want) || errors.Is(err, storage.ErrNotCommitted) != (c.want == storage.ErrNotCommitted) || errors.Is(err, storage.ErrChanged) != (c.want == ErrChanged) {
			t.Errorf("%s: answered %v, want %v", name, err, c.want)
		}
	}
}

// A list's delete whose list is gone says that a start finishes the rest;
// one no open move names (its record is gone), its list still there, doesn't, but
// to try again; and a move whose open moves can't be told isn't said to have
// closed itself.
func TestMadeInPartAnswerWhereNoStartFinishesIt(t *testing.T) {
	for name, c := range map[string]struct{ err, want, not error }{
		"the start's":        {storage.ErrChanged, ErrListGone, ErrChanged},
		"moves told no more": {errors.New("no space left on device"), ErrListStays, ErrChanged},
		"no move open":       {errors.New("no space left on device"), ErrChanged, ErrListPartly},
	} {
		f, moves, _ := madeInPartStore(t)
		f.put(t, "main/_tasks/lists.json", `{"lists":[{"name":"garden"},{"name":"x"}]}`)
		*moves = madeInPartMove("a")
		d := storage.Landed{Written: []string{madeInPartAlice}, Version: "v1"}
		tl := &taskLanding{writes: []storage.Write{{Rel: madeInPartAlice}, {Rel: madeInPartShared}}, gains: 1, takes: []string{"main/_tasks/lists.json"}}
		var regs []string
		f.Lock()
		if c.want != ErrListGone { // the list is there still
			paths, err := f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "garden"}}})
			if err != nil {
				t.Fatal(err)
			}
			regs = []string{f.relIn(paths[0])}
		}
		switch c.want {
		case ErrChanged:
			*moves, d.Written = nil, nil
		case ErrListStays:
			*moves = madeInPartMove("x")
			// Told while the move is looked at, not after.
			told, asked := f.OpenMoves, 0
			f.OpenMoves = func() ([]OpenMove, error) {
				if asked++; asked > 1 {
					return nil, errors.New("unreadable")
				}
				return told()
			}
		}
		_, err := f.madeInPartAnswer(asker.User("alice"), "Delete list #x", tl, regs, d, madeInPartErr{c.err})
		f.Unlock()
		if !errors.Is(err, c.want) || errors.Is(err, c.not) {
			t.Errorf("%s: answered %v, want %v", name, err, c.want)
		}
	}
}

// A write that moves x from the shared file to alice's, landed across
// stores in part (alice's file placed, the shared file's part left), is
// saved where the sequence's intent hides x's old copy: every reader
// reads x once, alice's, though the shared file still holds it; where
// the intent doesn't name x, the write answers ErrChanged.
func TestMadeInPartWriteAcrossStoresSavedWhereTheOldCopyIsHidden(t *testing.T) {
	for _, moved := range []string{"x", "a"} {
		f := newStore(t, "alice")
		f.write(t, "alice", []*Task{task("x", taskmodel.SharedOwner(), "")}, nil, "Make")
		var moves []OpenMove
		f.OpenMoves = func() ([]OpenMove, error) { return moves, nil }
		land := f.Land
		f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
			gains := slices.DeleteFunc(slices.Clone(l.Writes), func(w storage.Write) bool { return !strings.HasPrefix(w.Rel, "~/alice/home/") })
			left := slices.DeleteFunc(landedRels(l), func(rel string) bool { return strings.HasPrefix(rel, "~/alice/home/") })
			l.Writes = gains
			d, err := land(user, message, in, tasks, l)
			if err != nil {
				return d, err
			}
			moves = []OpenMove{{ID: "s1", Placed: d.Written, Open: left, Moved: []string{moved}}}
			return storage.Landed{Written: d.Written, Version: "v1"}, madeInPartErr{storage.ErrChanged}
		}
		err := durableMovesWrite(f, []*Task{task("x", taskmodel.UserOwner("alice"), "")}, nil)
		if moved == "a" {
			if !errors.Is(err, ErrChanged) {
				t.Errorf("x's old copy not hidden: %v, want ErrChanged", err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("x's old copy hidden: %v", err)
		}
		if got := f.ids(t, madeInPartShared); !slices.Equal(got, []string{"x"}) {
			t.Errorf("the shared file holds %v, want x's old copy left", got)
		}
		var owners []string
		for _, tk := range f.Every() {
			if tk.ID == "x" {
				owners = append(owners, tk.Owner.String())
			}
		}
		if want := taskmodel.UserOwner("alice").String(); !slices.Equal(owners, []string{want}) {
			t.Errorf("x read as %v, want once, %s's", owners, want)
		}
	}
}

// A write whose task files are all in place, a part of them not committed,
// and whose page beside them was left as changed, is saved and not
// committed, never refused as changed.
func TestMadeInPartWriteUncommittedBesideAPageLeftIsSaved(t *testing.T) {
	f := newStore(t, "alice")
	land := f.Land
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		d, err := land(user, message, in, tasks, l)
		return storage.Landed{Written: d.Written}, errors.Join(err, madeInPartErr{storage.ErrChanged}, madeInPartErr{storage.ErrNotCommitted})
	}
	err := durableMovesWrite(f, []*Task{task("x", taskmodel.UserOwner("alice"), "")}, nil)
	if !errors.Is(err, storage.ErrNotCommitted) || errors.Is(err, ErrChanged) || errors.As(err, new(madeInPartErr)) {
		t.Errorf("answered %v, want not committed, nor made in part", err)
	}
}
