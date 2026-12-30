package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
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
	if space, in, ok := strings.Cut(name, "/"); ok {
		owner, name = taskmodel.SpaceOwner(space), in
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

// partStart: what a start does with .zone/sequences, then with the task files
// not committed.
func partStart(t *testing.T, cn *Tasks) {
	t.Helper()
	if err := cn.DropSequences(); err != nil {
		t.Fatal(err)
	}
	cn.CommitLeftTaskFiles()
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
	partStart(t, cn)
	partListed(t, cn, "after the start", "garden/herbs", "garden/beds", "garden/general")
}

// Two tasks that swap spaces in one write: each file is written twice, in
// two parts. Killed before its last, both tasks are in both files, none lost, main's as it was or as changed by hand since; a
// start changes nothing.
func TestASwapKilledBeforeItsLastPartStays(t *testing.T) {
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
			// the part before main's last
			if step == store.StepPart && l.Writes[0].Rel != "main/_tasks/lists/board/tasks.json" {
				failed++
				return errPartFull
			}
			return nil
		}
		err := partSwap(cn, ids["Sow"], ids["Dig"])
		cn.Steps = nil
		if err == nil || failed != 1 {
			t.Fatalf("the swap: %v, killed %d times", err, failed)
		}
		main, garden := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json"), cn.TaskFiles.PathIn(taskmodel.SpaceOwner("garden"), "beds", "tasks.json")
		if edited {
			if err := os.WriteFile(main, []byte(strings.Replace(plaintest.FileText(t, main), `"Reap"`, `"Reap by hand"`, 1)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		was := map[string]string{main: plaintest.FileText(t, main), garden: plaintest.FileText(t, garden)}
		partStart(t, cn)
		for path, titles := range map[string][]string{main: {"Sow", "Reap", "Dig"}, garden: {"Sow", "Dig", "Hoe"}} {
			text := plaintest.FileText(t, path)
			if text != was[path] || edited && path == main && !strings.Contains(text, `"Reap by hand"`) {
				t.Errorf("edited %v: after the start %s holds %s, want %s", edited, path, text, was[path])
			}
			for title, id := range ids {
				if in := strings.Contains(text, id); in != slices.Contains(titles, title) {
					t.Errorf("edited %v: %s in %s: %v", edited, title, path, in)
				}
			}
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

// A list's delete into another space that stops before the list is taken
// away keeps it with its tasks, among the lists and byte for byte, and says so,
// never that it is made or gone; a start changes nothing. Tried again, it goes
// through where no task had been copied yet, else it is refused.
func TestADeleteRefusedPartWayKeepsTheList(t *testing.T) {
	const beds, registry = "garden/_tasks/lists/beds/tasks.json", "main/_tasks/lists/later/closed.json" // the last of the part that takes the list away
	const partly = "The list isn't deleted: "
	touch := func(owner access.Owner, list, file string) func(cn *Tasks) error {
		return func(cn *Tasks) error {
			path := cn.TaskFiles.PathIn(owner, list, file)
			return os.WriteFile(path, []byte(plaintest.FileText(t, path)+"\n"), 0o644)
		}
	}
	full := func(*Tasks) error { return errPartFull }
	for _, c := range []struct {
		name, hit string
		do        func(cn *Tasks) error
		copied    bool
	}{
		{"the file its tasks go to changed", beds, touch(taskmodel.SpaceOwner("garden"), "beds", "tasks.json"), false},
		{"the file its tasks go to failed", beds, full, false},
		{"taking the list away failed", registry, full, true},
		{"the old copy changed", registry, touch(taskmodel.SharedOwner(), "board", "tasks.json"), true},
	} {
		t.Run(c.name, func(t *testing.T) {
			cn, ids, err := partDelete(t, "board", "garden/beds", c.hit, c.do)
			if !errors.Is(err, taskfiles.ErrListPartly) || !strings.HasPrefix(err.Error(), partly) {
				t.Errorf("answered %v, want %q", err, partly)
			}
			old := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json")
			was := plaintest.FileText(t, old)
			if !strings.Contains(was, ids["Sow"]) || !strings.Contains(was, ids["Weed"]) {
				t.Errorf("the old list holds %s", was)
			}
			partListed(t, cn, "answered", "board")
			partStart(t, cn)
			partListed(t, cn, "after the start", "board")
			if got := plaintest.FileText(t, old); got != was {
				t.Errorf("after the start the old list holds %s, want %s", got, was)
			}
			if err := partDeleteAgain(cn, "board", "garden/beds"); (err != nil) != c.copied {
				t.Errorf("deleted again: %v, want refused %v", err, c.copied)
			}
		})
	}
}

// A delete whose list is gone when a later part fails or is refused, as a
// task of a third space is filed with it, or as the part that took it away
// isn't committed: the answer says that the list is gone, that its tasks may
// be in both places, and why. A start changes nothing.
func TestADeleteLeftAfterItsListIsGoneSaysSo(t *testing.T) {
	const old, lead = "main/_tasks/lists/board/tasks.json", "The list is gone, but some of its tasks may be in both their old and their new place, as "
	for _, c := range []struct {
		name, hit string
		do        func(t *testing.T, cn *Tasks) error
		why       string
	}{
		{"failed", old, func(*testing.T, *Tasks) error { return errPartFull }, "a write failed. "},
		{"changed", old, func(t *testing.T, cn *Tasks) error {
			path := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json")
			return os.WriteFile(path, []byte(plaintest.FileText(t, path)+"\n"), 0o644)
		}, "the old copy was changed meanwhile. "},
		{"not committed", "main/_tasks/lists.json", func(t *testing.T, cn *Tasks) error {
			branchlocktest.Lock(t, filepath.Join(cn.Cfg.Data, "main"))
			return nil
		}, "the new copy couldn't be committed. First commit it (Commit All in Uncommitted Changes) or change each task moved once more; "},
	} {
		t.Run(c.name, func(t *testing.T) {
			cn, ids, err := partDeleteGone(t, c.hit, func(cn *Tasks) error { return c.do(t, cn) })
			if !errors.Is(err, taskfiles.ErrListGone) || !strings.HasPrefix(err.Error(), lead+c.why) {
				t.Errorf("answered %v, want %q", err, lead+c.why)
			}
			for _, when := range []string{"answered", "after the start"} {
				if _, ok := cn.TaskLists(access.AsUser("alice"))["board"]; ok {
					t.Errorf("%s: the list is there", when)
				}
				for _, path := range []string{cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json"), cn.TaskFiles.PathIn(taskmodel.SpaceOwner("garden"), "beds", "tasks.json")} {
					if !strings.Contains(plaintest.FileText(t, path), ids["Sow"]) {
						t.Errorf("%s: Sow isn't in %s", when, path)
					}
				}
				partStart(t, cn)
			}
		})
	}
}

// partDeleteGone: partDelete of board into garden's beds, Old on a list of a
// third space: taking away is then a round of two stores, after the one that
// takes the list out of its registry.
func partDeleteGone(t *testing.T, hit string, do func(cn *Tasks) error, before ...func(cn *Tasks)) (cn *Tasks, ids map[string]string, err error) {
	t.Helper()
	return partDeleteOf(t, map[string]string{"Sow": "board", "Weed": "board", "Dig": "garden/beds", "Old": "yard/plots"}, "board", "garden/beds", hit, do, before...)
}

// An empty list whose registry is changed by hand between the parts of its
// delete stays, and the answer says so; tried again, it is deleted.
func TestAnEmptyListsDeleteBesideAChangedRegistryIsTriedAgain(t *testing.T) {
	cn, _, err := partDeleteOf(t, map[string]string{"Dig": "garden/beds", "Old": "garden/beds"}, "board", "garden/beds", "main/_tasks/lists.json", func(cn *Tasks) error {
		path := cn.TaskFiles.ListsPath(taskmodel.SharedOwner())
		return os.WriteFile(path, []byte(plaintest.FileText(t, path)+"\n"), 0o644)
	})
	if !errors.Is(err, taskfiles.ErrListPartly) {
		t.Errorf("answered %v, want %v", err, taskfiles.ErrListPartly)
	}
	partListed(t, cn, "answered", "board")
	if err := partDeleteAgain(cn, "board", "garden/beds"); err != nil {
		t.Errorf("tried again: %v", err)
	}
	if _, ok := cn.TaskLists(access.AsUser("alice"))["board"]; ok {
		t.Error("tried again, the list is there still")
	}
}

// A list's delete whose first part isn't committed isn't answered as made: the
// list stands, and who follows it and the pins of it stay.
func TestADeleteNotCommittedKeepsFollowersAndPins(t *testing.T) {
	const said = "The list isn't deleted: its tasks may be in both lists, as the new copy couldn't be committed. First commit it (Commit All in Uncommitted Changes) or change each task moved once more; only then delete the old one, or the text may be lost."
	cn, alice := listMove4g2Tasks(t), access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	ref, err := cn.CreateListOp(ph, alice, "devplans", false, true, "dev", "", nil)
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
	_, err = cn.DeleteListOp(ph, alice, ref, "board", false, sharedtest.AskDigest(t, asked), "")
	if err == nil || err.Error() != said {
		t.Errorf("answered %v, want %q", err, said)
	}
	if _, ok := cn.TaskLists(alice)[ref]; !ok {
		t.Error("the list is gone")
	}
	if key := shared.ListFollowKey(taskmodel.SpaceOwner("dev"), "devplans"); cn.WatchesOf("alice").Lists[key] == "" {
		t.Errorf("alice follows %v, want %s too", cn.WatchesOf("alice").Lists, key)
	}
	if reg := cn.TaskFiles.ReadLists(taskmodel.UserOwner("alice")); !slices.Contains(reg.Pinned, ref) {
		t.Errorf("alice's pins are %q, want %s among them", reg.Pinned, ref)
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

// A write of tasks across spaces whose first part can't be committed stops
// there, a move into two spaces and a swap: never answered saved, but why it
// stopped and what to do before the old copy goes, each task
// still in its old file, also after the start.
func TestATaskWriteUncommittedAcrossSpacesIsNotSaved(t *testing.T) {
	storetest.OnDiskOnly(t, "a change across spaces landed part by part")
	for name, c := range map[string]struct {
		write func(cn *Tasks, a, b string) error
		dig   string // the list Dig is on before
	}{"three spaces": {partThree, "board"}, "a swap": {partSwap, "garden/beds"}} {
		t.Run(name, func(t *testing.T) {
			cn, ids := taskMoveWiki(t), map[string]string{}
			storetest.GitOn(t, cn.Store)
			cn.WithPagesLocked(func(ph shared.PagesHeld) {
				for title, l := range map[string]string{"Sow": "board", "Dig": c.dig, "Reap": "board"} {
					ids[title] = newTestTask(t, ph, cn, "alice", title, false, "list", l).ID
				}
			})
			stores := []string{"main", "garden", "yard"}
			for _, key := range stores {
				branchlocktest.Lock(t, filepath.Join(cn.Cfg.Data, key))
			}
			if err := c.write(cn, ids["Sow"], ids["Dig"]); !errors.Is(err, taskfiles.ErrInBoth) || errors.Is(err, storage.ErrNotCommitted) || pagefiles.WrittenAnyway(err) ||
				!strings.HasSuffix(err.Error(), "as the new copy couldn't be committed. First commit it (Commit All in Uncommitted Changes) or change each task moved once more; only then delete the old one, or the text may be lost.") {
				t.Errorf("answered %v, want %v, not committed", err, taskfiles.ErrInBoth)
			}
			for _, key := range stores {
				branchlocktest.Unlock(t, filepath.Join(cn.Cfg.Data, key))
			}
			old := map[string]string{"Sow": cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json"), "Dig": cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json")}
			if c.dig != "board" {
				old["Dig"] = cn.TaskFiles.PathIn(taskmodel.SpaceOwner("garden"), "beds", "tasks.json")
			}
			for _, when := range []string{"answered", "after the start"} {
				for title, path := range old {
					if text := plaintest.FileText(t, path); !strings.Contains(text, ids[title]) {
						t.Errorf("%s: %s isn't in its old file: %s", when, title, text)
					}
				}
				partStart(t, cn)
			}
		})
	}
}
