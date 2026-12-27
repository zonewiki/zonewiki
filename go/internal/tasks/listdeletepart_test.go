package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// partDelete: taskMoveWiki's wiki with Sow and Weed on the list list, Dig on
// garden's beds, and a closed task on the main space's list later that is
// due to its month's archive, which a write of alice's refiles beside its
// own change; list then deleted, its tasks into to, do called as the part
// writing hit (a rel, or its end) is about to land, its error failing it.
// The delete's answer. before: done to the wiki before the delete.
func partDelete(t *testing.T, list, to, hit string, do func(cn *Tasks) error, before ...func(cn *Tasks)) (cn *Tasks, ids map[string]string, err error) {
	t.Helper()
	return partDeleteOf(t, map[string]string{"Sow": list, "Weed": list, "Dig": "garden/beds", "Old": "later"}, list, to, hit, do, before...)
}

// partDeleteOf: partDelete with the tasks titled on the lists they name, Old
// the closed one due to its archive.
func partDeleteOf(t *testing.T, titled map[string]string, list, to, hit string, do func(cn *Tasks) error, before ...func(cn *Tasks)) (cn *Tasks, ids map[string]string, err error) {
	t.Helper()
	storetest.OnDiskOnly(t, "a change across spaces landed part by part")
	cn, ids = taskMoveWiki(t), map[string]string{}
	storetest.GitOn(t, cn.Store)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		for title, l := range titled {
			ids[title] = newTestTask(t, ph, cn, "alice", title, false, "list", l).ID
		}
	})
	partComplete(t, cn, ids["Old"], true)
	owner, name := taskmodel.SharedOwner(), titled["Old"]
	if in, ok := strings.CutPrefix(name, "garden/"); ok {
		owner, name = taskmodel.SpaceOwner("garden"), in
	}
	closed := cn.TaskFiles.PathIn(owner, name, "closed.json")
	tasks, err := cn.TaskFiles.ReadStrict(closed)
	if err != nil || len(tasks) != 1 {
		t.Fatalf("closed: %v %v", tasks, err)
	}
	tasks[0].ClosedAt = "2020-01-05T10:00:00"
	storeTasksByHand(t, cn, closed, tasks...)
	for _, b := range before {
		b(cn)
	}
	reached := false
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepLand && !reached && strings.HasSuffix(l.Writes[len(l.Writes)-1].Rel, hit) {
			reached = true
			return do(cn)
		}
		return nil
	}
	err = partDeleteAgain(cn, list, to)
	cn.Steps = nil
	if !reached {
		t.Fatalf("no part writes %s", hit)
	}
	return cn, ids, err
}

// partDeleteAgain: list deleted by alice, its tasks into to, asked and said
// yes to.
func partDeleteAgain(cn *Tasks, list, to string) (err error) {
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = cn.DeleteListOp(ph, access.AsUser("alice"), list, to, false, "", "")
		if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
			_, err = cn.DeleteListOp(ph, access.AsUser("alice"), list, to, false, ask.Digest(), "")
		}
	})
	return err
}

// partListed: every open task is on a list its space's registry names, and
// the lists refs are there.
func partListed(t *testing.T, cn *Tasks, when string, refs ...string) {
	t.Helper()
	for _, x := range openByID(cn, "alice") {
		if x.List != "" && cn.TaskFiles.ReadLists(x.Owner).Find(x.List) == nil {
			t.Errorf("%s: %s is on %q, which no registry names", when, x.Title, x.List)
		}
	}
	lists := cn.TaskLists(access.AsUser("alice"))
	for _, ref := range refs {
		if _, ok := lists[ref]; !ok {
			t.Errorf("%s: no list %s", when, ref)
		}
	}
}

var errPartFull = errors.New("no space left on device")

// A delete that makes general for its tasks writes the registry in two
// parts of its change. Its last part failed, a list made before the next
// start stays, with its task: the start doesn't write its registry over it.
func TestAListMadeAfterAFailedDeleteStays(t *testing.T) {
	cn, _, err := partDelete(t, "garden/beds", "", "garden/_tasks/lists.json", func(*Tasks) error { return errPartFull })
	if err == nil {
		t.Error("answered as made")
	}
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		ref, err := cn.CreateListOp(ph, access.AsUser("alice"), "herbs", false, false, "garden", "")
		if err != nil {
			t.Fatal(err)
		}
		newTestTask(t, ph, cn, "alice", "Basil", false, "list", ref)
	})
	if err := cn.FinishSequences(t.Context()); err != nil {
		t.Fatal(err)
	}
	partListed(t, cn, "after the start", "garden/herbs", "garden/beds", "garden/general")
}

// Two tasks that swap spaces in one write: each file is written twice, in
// two parts. Where the last part of the first failed, a change by hand of
// that file before the next start stays, no task lost and the record open;
// with none the start ends the swap.
func TestATaskFileChangedAfterAFailedSwapStays(t *testing.T) {
	storetest.OnDiskOnly(t, "a change across spaces landed part by part")
	for _, edited := range []bool{false, true} {
		cn, ids := taskMoveWiki(t), map[string]string{}
		storetest.GitOn(t, cn.Store)
		cn.WithPagesLocked(func(ph shared.PagesHeld) {
			for title, l := range map[string]string{"Sow": "board", "Reap": "board", "Dig": "garden/beds", "Hoe": "garden/beds"} {
				ids[title] = newTestTask(t, ph, cn, "alice", title, false, "list", l).ID
			}
		})
		failed := 0
		cn.Steps = func(step store.Step, l store.Landing) error {
			// main's first part is no StepLand's: this is its last
			if step == store.StepLand && l.Writes[0].Rel == "main/_tasks/lists/board/tasks.json" {
				failed++
				return errPartFull
			}
			return nil
		}
		err := partSwap(cn, ids["Sow"], ids["Dig"])
		cn.Steps = nil
		if err == nil || failed != 1 {
			t.Fatalf("the swap: %v, %d parts of board's failed", err, failed)
		}
		want := "Reap"
		if edited {
			path := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json")
			want = "Reap by hand"
			if err := os.WriteFile(path, []byte(strings.Replace(plaintest.FileText(t, path), `"Reap"`, `"`+want+`"`, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := cn.FinishSequences(t.Context()); err != nil {
			t.Fatal(err)
		}
		open := openByID(cn, "alice")
		if x := open[ids["Reap"]]; x == nil || x.Title != want {
			t.Errorf("edited %v: Reap is %+v, want %q", edited, x, want)
		}
		for title, owner := range map[string]access.Owner{"Sow": taskmodel.SpaceOwner("garden"), "Dig": taskmodel.SharedOwner()} {
			if x := open[ids[title]]; x == nil || !edited && x.Owner != owner {
				t.Errorf("edited %v: %s is %+v, want it in %v", edited, title, x, owner)
			}
		}
		if seqs, err := cn.OpenSequences(); err != nil || (len(seqs) > 0) != edited {
			t.Errorf("edited %v: open %+v %v", edited, seqs, err)
		}
	}
}

// partSwap: the main space's task a into garden's beds and garden's b onto
// board, in one write.
func partSwap(cn *Tasks, a, b string) error {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	alice := access.AsUser("alice")
	active, closed, err := cn.TaskFiles.ReadForWriteLocked(alice)
	if err != nil {
		return err
	}
	for _, x := range active {
		switch x.ID {
		case a:
			x.Owner, x.List = taskmodel.SpaceOwner("garden"), "beds"
		case b:
			x.Owner, x.List = taskmodel.SharedOwner(), "board"
		}
	}
	return cn.TaskFiles.WriteBothLocked(alice, active, closed, "Swap")
}

// A delete refused as the file its tasks go to changed, once another part
// of its change had landed: the list stays among the lists with its tasks,
// also after the next start, and the answer doesn't say to try again, as
// that is refused while the change is open. The registry's part failed
// beside such another part: the tasks are in their new list, and the answer
// says so.
func TestADeleteRefusedPartWayKeepsTheList(t *testing.T) {
	const partly, stays = "The list isn't deleted yet: ", "Its tasks are in the list they go to, "
	target := func(cn *Tasks) error {
		path := cn.TaskFiles.PathIn(taskmodel.SpaceOwner("garden"), "beds", "tasks.json")
		return os.WriteFile(path, []byte(plaintest.FileText(t, path)+"\n"), 0o644)
	}
	full := func(*Tasks) error { return errPartFull }
	for _, c := range []struct {
		name, hit string
		do        func(cn *Tasks) error
		said      string
		finished  bool // by the start
	}{
		{"the file its tasks go to changed", "garden/_tasks/lists/beds/tasks.json", target, partly, false},
		{"the file its tasks go to failed", "garden/_tasks/lists/beds/tasks.json", full, partly, true},
		{"the registry failed", "main/_tasks/lists.json", full, stays, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			cn, ids, err := partDelete(t, "board", "garden/beds", c.hit, c.do)
			if err == nil || !strings.HasPrefix(err.Error(), c.said) || c.said == partly && !strings.Contains(err.Error(), "(or an admin does, where something changed meanwhile)") {
				t.Errorf("answered %v, want %q", err, c.said)
			}
			partListed(t, cn, "answered", "board")
			if err := partDeleteAgain(cn, "board", "garden/beds"); err == nil {
				t.Error("deleted again before the start")
			}
			if err := cn.FinishSequences(t.Context()); err != nil {
				t.Fatal(err)
			}
			if !c.finished {
				partListed(t, cn, "after the start", "board")
				return
			}
			partListed(t, cn, "after the start")
			if x := openByID(cn, "alice")[ids["Sow"]]; x == nil || x.List != "beds" {
				t.Errorf("after the start Sow is %+v, want it on beds", x)
			}
			if _, ok := cn.TaskLists(access.AsUser("alice"))["board"]; ok {
				t.Error("after the start the list is there still")
			}
		})
	}
}

// A delete whose list is gone, its tasks moved, when a later part fails or
// is refused: the answer says that, not to try again, which finds no list.
// The start finishes it, but where a file was changed meanwhile.
func TestADeleteLeftAfterItsListIsGoneSaysSo(t *testing.T) {
	const hit = "main/_tasks/lists/later/closed.json"
	changed := func(cn *Tasks) error {
		path := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "later", "closed.json")
		return os.WriteFile(path, []byte(plaintest.FileText(t, path)+"\n"), 0o644)
	}
	for name, c := range map[string]struct {
		do       func(cn *Tasks) error
		finished bool
	}{"failed": {func(*Tasks) error { return errPartFull }, true}, "changed": {changed, false}} {
		t.Run(name, func(t *testing.T) {
			cn, ids, err := partDelete(t, "board", "garden/beds", hit, c.do)
			if err == nil || !strings.HasPrefix(err.Error(), "The list is gone, but a part of the change isn't made yet: ") {
				t.Errorf("answered %v", err)
			}
			if _, ok := cn.TaskLists(access.AsUser("alice"))["board"]; ok {
				t.Error("the list is there")
			}
			if x := openByID(cn, "alice")[ids["Sow"]]; x == nil || x.List != "beds" {
				t.Errorf("Sow is %+v, want it on beds", x)
			}
			if err := cn.FinishSequences(t.Context()); err != nil {
				t.Fatal(err)
			}
			if seqs, err := cn.OpenSequences(); err != nil || (len(seqs) == 0) != c.finished {
				t.Errorf("after the start open: %+v %v, want finished %v", seqs, err, c.finished)
			}
		})
	}
}

// An empty list whose registry is changed by hand between the parts of its
// delete: nothing of it is left to the start, so the answer is to try again,
// and that deletes it.
func TestAnEmptyListsDeleteBesideAChangedRegistryIsTriedAgain(t *testing.T) {
	cn, _, err := partDeleteOf(t, map[string]string{"Dig": "garden/beds", "Old": "garden/beds"}, "board", "garden/beds", "main/_tasks/lists.json", func(cn *Tasks) error {
		path := cn.TaskFiles.ListsPath(taskmodel.SharedOwner())
		return os.WriteFile(path, []byte(plaintest.FileText(t, path)+"\n"), 0o644)
	})
	if !errors.Is(err, ErrListsChanged) {
		t.Errorf("answered %v, want %v", err, ErrListsChanged)
	}
	partListed(t, cn, "answered", "board")
	if seqs, err := cn.OpenSequences(); err != nil || len(seqs) != 0 {
		t.Errorf("open: %+v %v", seqs, err)
	}
	if err := partDeleteAgain(cn, "board", "garden/beds"); err != nil {
		t.Errorf("tried again: %v", err)
	}
	if _, ok := cn.TaskLists(access.AsUser("alice"))["board"]; ok {
		t.Error("tried again, the list is there still")
	}
}

// A list's delete whose first part isn't committed and whose record is lost
// (gone, or not to be read), so that the start won't finish it, isn't answered as made: the list stands,
// and who follows it and the pins of it stay.
func TestADeleteWhoseRecordIsLostKeepsFollowersAndPins(t *testing.T) {
	for gone, said := range map[bool]string{false: "The list isn't deleted yet: ", true: "The lists have changed since. "} {
		cn, alice := listMove4g2Tasks(t), access.AsUser("alice")
		ph := sharedtest.HoldPages(t, cn)
		ref, err := cn.CreateListOp(ph, alice, "devplans", false, true, "dev", "")
		if err != nil {
			t.Fatal(err)
		}
		mustList(t, ph, cn, "alice", "board", false)
		newTestTask(t, ph, cn, "alice", "Plan the year", false, "list", ref)
		if _, err := cn.FollowListOp(alice, ref, true); err != nil {
			t.Fatal(err)
		}
		_, asked := cn.DeleteListOp(ph, alice, ref, "board", false, "", "")
		branchlocktest.Lock(t, filepath.Join(cn.Cfg.Data, "main"))
		accesstest.SequenceNoteLost(t, cn.Access, "main/_tasks/lists/board/tasks.json", gone)
		_, err = cn.DeleteListOp(ph, alice, ref, "board", false, sharedtest.AskDigest(t, asked), "")
		if err == nil || !strings.HasPrefix(err.Error(), said) {
			t.Errorf("record gone %v: answered %v, want %q", gone, err, said)
		}
		if _, ok := cn.TaskLists(alice)[ref]; !ok {
			t.Errorf("record gone %v: the list is gone", gone)
		}
		if key := shared.ListFollowKey(taskmodel.SpaceOwner("dev"), "devplans"); cn.WatchesOf("alice").Lists[key] == "" {
			t.Errorf("record gone %v: alice follows %v, want %s too", gone, cn.WatchesOf("alice").Lists, key)
		}
		if reg := cn.TaskFiles.ReadLists(taskmodel.UserOwner("alice")); !slices.Contains(reg.Pinned, ref) {
			t.Errorf("record gone %v: alice's pins are %q, want %s among them", gone, reg.Pinned, ref)
		}
	}
}

// partThree: the main space's task a into garden's beds and b into yard's
// plots, in one write: three stores, one that loses after two that gain.
func partThree(cn *Tasks, a, b string) error {
	cn.TaskFiles.Lock()
	defer cn.TaskFiles.Unlock()
	alice := access.AsUser("alice")
	active, closed, err := cn.TaskFiles.ReadForWriteLocked(alice)
	if err != nil {
		return err
	}
	for _, x := range active {
		switch x.ID {
		case a:
			x.Owner, x.List = taskmodel.SpaceOwner("garden"), "beds"
		case b:
			x.Owner, x.List = taskmodel.SpaceOwner("yard"), "plots"
		}
	}
	return cn.TaskFiles.WriteBothLocked(alice, active, closed, "Move")
}

// A write of tasks across spaces that can't be committed: over three of them,
// its last part failed, both tasks in their new files, it is saved and not
// committed, each task read once, and the start takes the old copies away.
// Its record lost before every file has its last text (a third space without
// its task yet, a swap with both tasks in two files), it isn't saved.
func TestATaskWriteUncommittedAcrossSpacesIsSavedOnlyWhole(t *testing.T) {
	storetest.OnDiskOnly(t, "a change across spaces landed part by part")
	const beds = "garden/_tasks/lists/beds/tasks.json"
	for name, c := range map[string]struct {
		write func(cn *Tasks, a, b string) error
		lost  string // the part after which its record is lost; "": the loss fails
	}{
		"three spaces, the loss failed": {partThree, ""},
		"three spaces, the record lost": {partThree, beds},
		"a swap, the record lost":       {partSwap, beds},
	} {
		t.Run(name, func(t *testing.T) {
			cn, ids := taskMoveWiki(t), map[string]string{}
			storetest.GitOn(t, cn.Store)
			cn.WithPagesLocked(func(ph shared.PagesHeld) {
				for title, l := range map[string]string{"Sow": "board", "Dig": map[bool]string{true: "garden/beds", false: "board"}[name[0] == 'a'], "Reap": "board"} {
					ids[title] = newTestTask(t, ph, cn, "alice", title, false, "list", l).ID
				}
			})
			stores := []string{"main", "garden", "yard"}
			for _, key := range stores {
				branchlocktest.Lock(t, filepath.Join(cn.Cfg.Data, key))
			}
			if c.lost != "" {
				accesstest.SequenceNoteLost(t, cn.Access, c.lost, false)
				if err := c.write(cn, ids["Sow"], ids["Dig"]); !errors.Is(err, taskfiles.ErrChanged) || pagefiles.WrittenAnyway(err) {
					t.Errorf("answered %v, want not saved", err)
				}
				return
			}
			cn.Steps = func(step store.Step, l store.Landing) error {
				if step == store.StepLand && strings.HasPrefix(l.Writes[0].Rel, "main/") {
					return errPartFull
				}
				return nil
			}
			if err := c.write(cn, ids["Sow"], ids["Dig"]); !errors.Is(err, storage.ErrNotCommitted) || !pagefiles.WrittenAnyway(err) {
				t.Errorf("answered %v, want saved, not committed", err)
			}
			cn.Steps = nil
			for _, key := range stores {
				branchlocktest.Unlock(t, filepath.Join(cn.Cfg.Data, key))
			}
			for _, when := range []string{"answered", "after the start"} {
				open := openByID(cn, "alice")
				if sow, dig := open[ids["Sow"]], open[ids["Dig"]]; sow == nil || sow.List != "beds" || dig == nil || dig.List != "plots" {
					t.Errorf("%s: Sow %+v, Dig %+v, want them on beds and plots", when, sow, dig)
				}
				if err := cn.FinishSequences(t.Context()); err != nil {
					t.Fatal(err)
				}
			}
			if left := plaintest.FileText(t, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json")); strings.Contains(left, "Sow") || strings.Contains(left, "Dig") || !strings.Contains(left, "Reap") {
				t.Errorf("after the start board holds %s, want Reap alone", left)
			}
		})
	}
}
