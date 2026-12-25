package taskfiles

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// landingOpenFails: the fixture's files, whose Open of rel fails (a disk
// that refuses it) while its Stat goes through.
type landingOpenFails struct {
	storage.Files
	rel string
}

func (l landingOpenFails) Open(ctx context.Context, rel string) (storage.File, error) {
	if rel == l.rel {
		return nil, errors.New("the disk refused " + rel)
	}
	return l.Files.Open(ctx, rel)
}

// landingCaught: the landings of f from here on, as handed to the store.
func landingCaught(f *fixture) *[]storage.Landing {
	var got []storage.Landing
	land := f.Land
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		got = append(got, l)
		return land(user, message, in, tasks, l)
	}
	return &got
}

// A task file a write's plan can't open (other than not there) refuses
// the write, nothing landed: the file the task leaves (removed, as it
// is left with none) and the file it goes to (rewritten) alike, though
// both are kept parsed; never "not there, skip" nor "not there, write".
func TestAPlannedFileThatCantBeOpenedRefusesTheWrite(t *testing.T) {
	for _, rel := range []string{"main/_tasks/closed-2026-03.json", "~/alice/home/_tasks/closed-2026-03.json"} {
		f := newStore(t, "alice")
		f.write(t, "alice", nil, []*Task{task("m1", taskmodel.SharedOwner(), "2026-03-01T10:00:00"), task("a1", taskmodel.UserOwner("alice"), "2026-03-02T10:00:00")}, "Make")
		files := f.Storage()
		f.Storage = func() storage.Files { return landingOpenFails{files, rel} } // kept parsed: the plan's own read opens it
		landings := landingCaught(f)
		before := f.look(t)
		err := durableMovesWrite(f, nil, []*Task{task("m1", taskmodel.UserOwner("alice"), "2026-03-01T10:00:00"), task("a1", taskmodel.UserOwner("alice"), "2026-03-02T10:00:00")})
		if !errors.Is(err, ErrCorrupt) || len(*landings) != 0 {
			t.Errorf("%s unreadable: %v, %d landings", rel, err, len(*landings))
		}
		if changed := changedFiles(partRun{before: before, after: f.look(t)}); len(changed) > 0 {
			t.Errorf("%s unreadable: changed %q", rel, changed)
		}
	}
}

// Each rel a write overwrites or removes is expected at the stamp the
// write read it at, once even where it is named twice (a swap between
// owners); a file made new is expected not to be there (the zero stamp).
func TestATaskLandingExpectsWhatItRead(t *testing.T) {
	f := newStore(t, "alice", "bob")
	if err := durableMovesWrite(f, []*Task{task("s1", taskmodel.SharedOwner(), ""), task("a1", taskmodel.UserOwner("alice"), "")}, nil); err != nil {
		t.Fatal(err)
	}
	shared, err := f.stat(f.root + "/main/_tasks/tasks.json")
	if err != nil {
		t.Fatal(err)
	}
	mine, err := f.stat(f.root + "/~/alice/home/_tasks/tasks.json")
	if err != nil {
		t.Fatal(err)
	}
	landings := landingCaught(f)
	if err := durableMovesWrite(f, []*Task{task("s1", taskmodel.UserOwner("alice"), ""), task("a1", taskmodel.SharedOwner(), ""), in("shop", task("n1", taskmodel.SharedOwner(), ""))}, nil); err != nil {
		t.Fatal(err)
	}
	want := []storage.Expect{{Rel: "main/_tasks/lists/shop/tasks.json"}, {Rel: "main/_tasks/tasks.json", At: shared.At}, {Rel: "~/alice/home/_tasks/tasks.json", At: mine.At}}
	got := slices.SortedFunc(slices.Values((*landings)[0].Expect), func(a, b storage.Expect) int { return cmpRel(a.Rel, b.Rel) })
	if len(*landings) != 1 || !reflect.DeepEqual(got, want) || len((*landings)[0].Writes) != 5 {
		t.Errorf("expected %+v,\nwant %+v; writes %+v", got, want, (*landings)[0].Writes)
	}
}

func cmpRel(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// A catch-up that can't say whose a leftover is (CatchUp's error)
// refuses the write with that error, nothing landed: the write would
// land the leftover in its own writer's name.
func TestACatchUpsErrorRefusesTheWrite(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	unknown := errors.New("whose the leftover is can't be read")
	f.CatchUp = func([]string) error { return unknown }
	landings := landingCaught(f)
	if err := durableMovesWrite(f, []*Task{{ID: "o1", Title: "Changed", Owner: taskmodel.SharedOwner()}}, nil); !errors.Is(err, unknown) || len(*landings) != 0 {
		t.Errorf("the write: %v, %d landings; want the catch-up's error, none", err, len(*landings))
	}
}

// A task file changed by hand between two reads of one write (here while
// its leftovers are caught up, CatchUp) refuses the write in ErrCorrupt's
// words, nothing landed; one changed after the plan, before the store
// lands it, is refused by its Expect alike.
func TestATaskFileChangedDuringAWriteRefusesIt(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	edit := func() { f.put(t, "main/_tasks/tasks.json", `[{"id": "o1", "title": "by hand"}]`+"\n") }
	f.CatchUp = func([]string) error { edit(); return nil }
	landings := landingCaught(f)
	err := durableMovesWrite(f, []*Task{{ID: "o1", Title: "Changed", Owner: taskmodel.SharedOwner()}}, nil)
	if !errors.Is(err, ErrCorrupt) || !errors.Is(err, storage.ErrChanged) || len(*landings) != 0 {
		t.Errorf("changed between its reads: %v, %d landings", err, len(*landings))
	}
	f.CatchUp = nil
	land := f.Land
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		time.Sleep(10 * time.Millisecond) // a stamp of another tick
		f.put(t, "main/_tasks/tasks.json", `[{"id": "o1", "title": "by hand again"}]`+"\n")
		return land(user, message, in, tasks, l)
	}
	err = durableMovesWrite(f, []*Task{{ID: "o1", Title: "Changed", Owner: taskmodel.SharedOwner()}}, nil)
	if !errors.Is(err, ErrCorrupt) || !errors.Is(err, storage.ErrChanged) {
		t.Errorf("changed before it landed: %v", err)
	}
	if got := f.text(t, "main/_tasks/tasks.json"); got != `[{"id": "o1", "title": "by hand again"}]`+"\n" {
		t.Errorf("the hand edit was overwritten: %q", got)
	}
}

// The gap before the store's lock: a write with a registry written first
// (WriteListsOf, pending since B6.3b3: no view held, the registry landed
// first in the landing) takes the view while the store places its files
// (Placing), and a reader before finds every task of the write once, in
// its old file: never a task between its gain and its loss.
func TestAReaderInTheHeldViewsGapFindsEveryTask(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), ""), task("o2", taskmodel.SharedOwner(), ""), in("shop", task("s1", taskmodel.SharedOwner(), ""))}, nil, "Make")
	land := f.Land
	var gap []string
	var placed bool
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		read := make(chan []string)
		go func() { read <- ids(f.All(asker.User("alice"))) }()
		select {
		case gap = <-read:
		case <-time.After(5 * time.Second):
			t.Error("a reader waited in the gap")
		}
		placing := l.Placing
		l.Placing = func() func() {
			done := placing()
			if f.view.TryRLock() {
				f.view.RUnlock()
				t.Error("the view is free while the files are placed")
			}
			placed = true
			return done
		}
		return land(user, message, in, tasks, l)
	}
	f.Lock()
	active, closed, err := f.ReadForWriteLocked(asker.User("alice"))
	if err == nil {
		var also []string
		also, err = f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "garden"}, {Name: "shop"}}})
		for _, x := range active {
			if x.ID != "s1" {
				x.List = "garden"
			}
		}
		if err == nil {
			err = f.WriteBothLocked(asker.User("alice"), active, closed, "Move", also...)
		}
	}
	f.Unlock()
	if err != nil || !placed {
		t.Fatalf("the write: %v, placed %v", err, placed)
	}
	if got := slices.Sorted(slices.Values(gap)); !reflect.DeepEqual(got, []string{"o1", "o2", "s1"}) {
		t.Errorf("a reader in the gap: %v", got)
	}
	if got := f.ids(t, "main/_tasks/lists/garden/tasks.json"); !reflect.DeepEqual(got, []string{"o1", "o2"}) {
		t.Errorf("garden holds %v", got)
	}
	if c := f.commits[len(f.commits)-1]; c != "alice|Move|main/_tasks/lists.json main/_tasks/lists/garden/tasks.json main/_tasks/tasks.json" {
		t.Errorf("committed %q", c)
	}
}

// landingFaultWrite: the write the fault point stops, on the fixture at
// root: o1 from the main space's board to garden's beds, g1 from
// garden's beds to the board (two files that swap tasks between owners:
// each gains before the barrier and loses after it), and a1 out of the
// main space's March archive into garden's (the archive removed).
func landingFaultWrite(t *testing.T, root string) error {
	f := newStoreAt(t, root, "alice")
	f.Groups = func(asker.Asker) []string { return []string{"garden"} }
	f.Lock()
	defer f.Unlock()
	active, closed, err := f.ReadForWriteLocked(asker.User("alice"))
	if err != nil {
		return err
	}
	moveTo(active, closed, "o1", garden, "beds")
	moveTo(active, closed, "g1", taskmodel.SharedOwner(), "board")
	moveTo(active, closed, "a1", garden, "beds")
	return f.WriteBothLocked(asker.User("alice"), active, closed, "Swap")
}

// landingFaultSeed: the fixture landingFaultWrite starts from: the main
// space's board with o1, o2 and a1 (closed in March, in its archive),
// garden's beds with g1 and g2.
func landingFaultSeed(t *testing.T) *fixture {
	f := newStore(t, "alice")
	f.Groups = func(asker.Asker) []string { return []string{"garden"} }
	f.write(t, "alice", []*Task{in("board", task("o1", taskmodel.SharedOwner(), "")), in("board", task("o2", taskmodel.SharedOwner(), "")), in("beds", task("g1", garden, "")), in("beds", task("g2", garden, ""))},
		[]*Task{in("board", task("a1", taskmodel.SharedOwner(), "2026-03-04T09:00:00"))}, "Make")
	return f
}

// FileMendedLocked files a task found in another list's folder where its
// list says, the folder it left removed with its file, as one landing
// with what the caller wrote before (also: a registry): one commit, its
// view given back before the landing and taken again while it places.
func TestFileMendedLockedFilesInOneLanding(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{in("shop", task("s1", taskmodel.SharedOwner(), ""))}, nil, "Make")
	moved := in("garden", task("s1", taskmodel.SharedOwner(), ""))
	text, err := taskmodel.Encode([]*Task{moved})
	if err != nil {
		t.Fatal(err)
	}
	land := f.Land
	var landed [][]string
	var messages []string
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		landed, messages = append(landed, landedRels(l)), append(messages, string(message))
		return land(user, message, in, tasks, l)
	}
	f.Lock()
	f.Hold()
	f.put(t, "main/_tasks/lists/shop/tasks.json", text)
	f.put(t, "main/_tasks/lists.json", "[]\n")
	err = f.FileMendedLocked(asker.User("alice"), "Rename list #shop to #garden", []Owner{taskmodel.SharedOwner()}, nil, filepath.Join(f.root, "main/_tasks", "lists.json"))
	held := f.held
	f.Unlock()
	want := [][]string{{"main/_tasks/lists/garden/tasks.json", "main/_tasks/lists/shop/tasks.json", "main/_tasks/lists.json"}}
	if err != nil || held || !reflect.DeepEqual(landed, want) || !reflect.DeepEqual(messages, []string{"Rename list #shop to #garden"}) {
		t.Errorf("%v (held %v): landed %q %q", err, held, landed, messages)
	}
	if got := f.ids(t, "main/_tasks/lists/garden/tasks.json"); !reflect.DeepEqual(got, []string{"s1"}) || f.text(t, "main/_tasks/lists/shop/tasks.json") != "" {
		t.Errorf("garden holds %v, shop %q", got, f.text(t, "main/_tasks/lists/shop/tasks.json"))
	}
}

// An owner FileMendedLocked can't read refuses its landing; what the
// caller wrote before is committed alone (landOrAlso), never left
// uncommitted while the write says it failed.
func TestFileMendedLockedOfAnUnreadableOwnerRefuses(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{in("shop", task("s1", taskmodel.SharedOwner(), ""))}, nil, "Make")
	f.put(t, "main/_tasks/lists/shop/tasks.json", "not json")
	f.put(t, "main/_tasks/lists.json", "[]\n")
	land := f.Land
	var landed [][]string
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		landed = append(landed, landedRels(l))
		return land(user, message, in, tasks, l)
	}
	f.Lock()
	err := f.FileMendedLocked(asker.User("alice"), "Rename", []Owner{taskmodel.SharedOwner()}, nil, filepath.Join(f.root, "main/_tasks", "lists.json"))
	f.Unlock()
	if !errors.Is(err, ErrCorrupt) || !reflect.DeepEqual(landed, [][]string{{"main/_tasks/lists.json"}}) {
		t.Errorf("%v: landed %q", err, landed)
	}
}

// A hand edit made after a write's read for it (ReadForWriteLocked, and
// ReadTaskForWriteLocked of an open and of a closed task: the open file,
// a closed one it read) and before its write refuses the write in
// ErrCorrupt's words (storage.ErrChanged), the edit kept: the write rests
// on the caller's read, not on the plan's. A closed file it didn't read
// (a write of an open task) it neither writes nor minds.
func TestAHandEditAfterTheReadForAWriteRefusesIt(t *testing.T) {
	reads := map[string]func(f *fixture) ([]*Task, []*Task, error){
		"every task": func(f *fixture) ([]*Task, []*Task, error) { return f.ReadForWriteLocked(asker.User("alice")) },
		"an open one": func(f *fixture) ([]*Task, []*Task, error) {
			return f.ReadTaskForWriteLocked(asker.User("alice"), "s1")
		},
		"a closed one": func(f *fixture) ([]*Task, []*Task, error) {
			return f.ReadTaskForWriteLocked(asker.User("alice"), "c1")
		},
	}
	for name, read := range reads {
		for _, rel := range []string{"main/_tasks/tasks.json", "main/_tasks/closed.json"} {
			f := newStore(t, "alice")
			f.write(t, "alice", []*Task{task("s1", taskmodel.SharedOwner(), ""), task("s2", taskmodel.SharedOwner(), "")}, []*Task{task("c1", taskmodel.SharedOwner(), f.Now().Format("2006-01-02T15:04:05"))}, "Make")
			f.Lock()
			active, closed, err := read(f)
			if err != nil {
				t.Fatal(err)
			}
			byHand := strings.Replace(f.text(t, rel), `"title": "Task `, `"title": "By hand, task `, 1)
			f.put(t, rel, byHand)
			for _, x := range slices.Concat(active, closed) {
				x.Title = "Another"
			}
			err = f.WriteBothLocked(asker.User("alice"), active, closed, "Write")
			f.Unlock()
			refused := errors.Is(err, ErrCorrupt) && errors.Is(err, storage.ErrChanged)
			if unread := name == "an open one" && rel == "main/_tasks/closed.json"; unread {
				refused = err == nil // a file the write neither read nor writes
			}
			if !refused || f.text(t, rel) != byHand {
				t.Errorf("%s, %s edited: %v, the edit kept %v", name, rel, err, f.text(t, rel) == byHand)
			}
		}
	}
}

// A task landing the store refuses before it places anything (here a
// hand edit, its Expect) still commits what went along with it, written
// above the store before (a list's registry, an undo's pages), alone, as
// a refused plan does (landOrAlso): never left on disk uncommitted while
// the write says nothing was saved.
func TestARefusedTaskLandingStillCommitsWhatWentAlong(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
	f.put(t, "main/_tasks/lists.json", "[]\n")
	land := f.Land
	var landed [][]string
	f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
		if len(l.Writes) > 0 {
			time.Sleep(10 * time.Millisecond) // a stamp of another tick
			f.put(t, "main/_tasks/tasks.json", `[{"id": "o1", "title": "by hand"}]`+"\n")
		}
		d, err := land(user, message, in, tasks, l)
		if err == nil {
			landed = append(landed, landedRels(l))
		}
		return d, err
	}
	alice := asker.User("alice")
	f.Lock()
	active, closed, err := f.ReadForWriteLocked(alice)
	if err == nil {
		active[0].Title = "Changed"
		err = f.WriteBothLocked(alice, active, closed, "Delete a list", filepath.Join(f.root, "main/_tasks", "lists.json"))
	}
	f.Unlock()
	if !errors.Is(err, storage.ErrChanged) || !reflect.DeepEqual(landed, [][]string{{"main/_tasks/lists.json"}}) {
		t.Errorf("refused: %v, landed %q", err, landed)
	}
}

// A registry still pending (WriteListsOf), written nowhere yet, isn't
// made by a task write that is refused, by the store at its landing, by
// its carry or by its plan, unlike a file written above the store before:
// nothing of it is there after.
func TestARefusedTaskLandingMakesNoPendingRegistry(t *testing.T) {
	alice, refused := asker.User("alice"), errors.New("refused")
	for _, c := range []struct {
		name   string
		refuse func(t *testing.T, f *fixture) // after the tasks are read for the write
		is     error
	}{
		{"the landing", func(_ *testing.T, f *fixture) {
			land := f.Land
			f.Land = func(user string, message commitwords.Subject, in PartWords, tasks Touches, l storage.Landing) (storage.Landed, error) {
				if slices.Contains(landedRels(l), "main/_tasks/tasks.json") {
					return storage.Landed{}, refused
				}
				return land(user, message, in, tasks, l)
			}
		}, refused},
		{"the carry", func(_ *testing.T, f *fixture) {
			f.Carry = func([]Moved) ([]storage.Write, []storage.Expect, error) { return nil, nil, refused }
		}, refused},
		{"the plan", func(t *testing.T, f *fixture) {
			TasksFilesUnreadable(t, f.lander, f.root, "main/_tasks/tasks.json")
		}, ErrCorrupt},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newStore(t, "alice")
			f.write(t, "alice", []*Task{task("o1", taskmodel.SharedOwner(), "")}, nil, "Make")
			f.Lock()
			active, closed, err := f.ReadForWriteLocked(alice)
			if err != nil || len(active) != 1 {
				t.Fatalf("read %v, %v", active, err)
			}
			active[0].Owner = mine // moved, so that something may go along
			paths, err := f.WriteListsOf(taskmodel.SharedOwner(), &Registry{Lists: []*List{{Name: "general"}}})
			if err == nil {
				c.refuse(t, f)
				err = f.WriteBothLocked(alice, active, closed, "Import a task", paths...)
			}
			f.Unlock()
			if !errors.Is(err, c.is) || len(paths) != 1 {
				t.Fatalf("%v (paths %q), want %v", err, paths, c.is)
			}
			if _, err := f.Storage().Stat(t.Context(), "main/_tasks/lists.json"); !errors.Is(err, storage.ErrNotExist) {
				t.Errorf("the registry: %v, want none made", err)
			}
		})
	}
}

// A file a read for a write can't look at refuses the write's basis there
// (baseOwner), rather than leaving it to a later look that may succeed
// and take its basis after a hand edit.
func TestAFileTheBasisCantLookAtRefusesIt(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("s1", taskmodel.SharedOwner(), "")}, nil, "Make")
	TasksFilesUnreadable(t, f.lander, f.root, "main/_tasks/tasks.json")
	f.Lock()
	var err error
	r := f.newRead(asker.User("alice"), f.Owners(asker.User("alice")))
	for _, o := range r.owners {
		err = cmp.Or(err, f.baseOwner(r, o, false))
	}
	f.Unlock()
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("an unreadable task file gave %v, want ErrCorrupt", err)
	}
}
