package tasks

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// Who follows a list stays with it where its rename, move or delete was taken
// back, or put back by a person's git, in part and its place's registry still
// has it (a move's first part is the new place's: the old one always has);
// where the registry was left changed, and where the change is written and
// only not committed, they go along.
func TestAListChangeTakenBackInPartKeepsItsFollowersWhereItStands(t *testing.T) {
	storetest.OnDiskOnly(t, "a failed write taken back in part")
	alice, shares, dev := access.AsUser("alice"), taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	board := shared.ListFollowKey(shares, "board")
	takeBack := fmt.Errorf("%w: denied", storage.ErrTakeBack)
	for op, c := range map[string]struct {
		hit access.Owner // whose registry's landing fails
		to  []string     // what is followed once it is made
		run func(ph shared.PagesHeld, cn *Tasks) error
	}{
		"rename": {shares, []string{shared.ListFollowKey(shares, "plank")}, func(ph shared.PagesHeld, cn *Tasks) error {
			_, err := cn.RenameListOp(ph, alice, "board", "plank", "")
			return err
		}},
		"move": {dev, []string{shared.ListFollowKey(dev, "board")}, func(ph shared.PagesHeld, cn *Tasks) error {
			cn.TaskFiles.Lock()
			defer cn.TaskFiles.Unlock()
			return cn.MoveListTo(ph, alice, tasksyntax.ListInfo{Name: "board", Owner: shares}, dev, "Move", "", nil, nil)
		}},
		"delete": {shares, nil, func(ph shared.PagesHeld, cn *Tasks) error {
			_, err := cn.DeleteListOp(ph, alice, "board", "", false, "", "")
			return err
		}},
	} {
		for name, f := range map[string]struct {
			fail   error
			back   bool // the registry with the list put back
			follow []string
		}{
			"taken back in part":     {takeBack, true, []string{board}},
			"put back in part":       {fmt.Errorf("%w: %w", takeBack, storage.ErrPutBack), true, []string{board}},
			"the registry not taken": {takeBack, false, c.to},
			"only not committed":     {fmt.Errorf("%w: denied", storage.ErrNotCommitted), false, c.to},
		} {
			t.Run(op+", "+name, func(t *testing.T) {
				cn := listRenameLandingWiki(t)
				cn.ChangeWatches("alice", func(w *shared.Watched) bool {
					w.Lists = map[string]string{board: "2026-01-01T00:00"}
					return true
				})
				path, follow := cn.TaskFiles.ListsPath(c.hit), f.follow
				if c.hit != shares && errors.Is(f.fail, storage.ErrTakeBack) {
					follow = []string{board}
				}
				was, done := storeFile(t, cn, cn.TaskFiles.ListsPath(shares)), false
				cn.Steps = func(step store.Step, l store.Landing) error {
					if step != store.StepSync || done || !slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.Rel == storeRel(cn, path) }) {
						return nil
					}
					done = true
					if f.back && c.hit == shares {
						storeByHandAt(t, cn, path, was)
					}
					return f.fail
				}
				if err := c.run(sharedtest.HoldPages(t, cn), cn); !done || !errors.Is(err, f.fail) {
					t.Fatalf("answered %v, want %v", err, f.fail)
				}
				if got := slices.Sorted(maps.Keys(cn.WatchesOf("alice").Lists)); !slices.Equal(got, follow) {
					t.Errorf("alice follows %q, want %q", got, follow)
				}
			})
		}
	}
}

// A list stands after a landing taken back in part where its place's registry
// names it, or can't be read; not where the registry is without it, nor after
// a landing that is written whole.
func TestAListStandsWhereItsRegistryNamesItOrCantBeRead(t *testing.T) {
	storetest.OnDiskOnly(t, "a registry changed by hand")
	shares, takeBack := taskmodel.SharedOwner(), fmt.Errorf("%w: denied", storage.ErrTakeBack)
	for name, c := range map[string]struct {
		text string // the registry's by hand, "" as it was
		err  error
		want bool
	}{
		"there":              {"", takeBack, true},
		"unreadable":         {"{", takeBack, true},
		"without it":         {`{"lists": []}`, takeBack, false},
		"only not committed": {"", storage.ErrNotCommitted, false},
	} {
		t.Run(name, func(t *testing.T) {
			cn := listRenameLandingWiki(t)
			if c.text != "" {
				storeByHandAt(t, cn, cn.TaskFiles.ListsPath(shares), c.text)
			}
			cn.TaskFiles.Lock()
			defer cn.TaskFiles.Unlock()
			if got := cn.listStands(shares, "board", c.err); got != c.want {
				t.Errorf("stands %t, want %t", got, c.want)
			}
		})
	}
}
