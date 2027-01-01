package tasks

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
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
// only not committed, they go along, but not with a move into another store: it
// stops there. So do bob's pin of a list deleted or
// renamed and another space's embed of one renamed: they keep its name where
// it still stands or that can't be told.
func TestAListChangeTakenBackInPartKeepsItsFollowersWhereItStands(t *testing.T) {
	storetest.OnDiskOnly(t, "a failed write taken back in part")
	alice, shares, dev := access.AsUser("alice"), taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	board := shared.ListFollowKey(shares, "board")
	takeBack := fmt.Errorf("%w: denied", storage.ErrTakeBack)
	errUnsynced := errors.New("the disk refused the sync")
	const there = "as it was"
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
			_, err := cn.MoveListTo(ph, alice, tasksyntax.ListInfo{Name: "board", Owner: shares}, dev, "Move", "", nil, nil)
			return err
		}},
		"delete": {shares, nil, func(ph shared.PagesHeld, cn *Tasks) error {
			_, err := cn.DeleteListOp(ph, alice, "board", "", false, "", "")
			return err
		}},
	} {
		for name, f := range map[string]struct {
			fail   error
			back   string // the registry's text put back, "" none
			follow []string
		}{
			"taken back in part":      {takeBack, there, []string{board}},
			"put back in part":        {fmt.Errorf("%w: %w", takeBack, storage.ErrPutBack), there, []string{board}},
			"the registry unreadable": {takeBack, "{", []string{board}},
			"the registry not taken":  {takeBack, "", c.to},
			"only not committed":      {fmt.Errorf("%w: denied", storage.ErrNotCommitted), "", c.to},
			"not synced":              {errUnsynced, "", c.to},
		} {
			t.Run(op+", "+name, func(t *testing.T) {
				cn := listRenameLandingWiki(t)
				cn.ChangeWatches("alice", func(w *shared.Watched) bool {
					w.Lists = map[string]string{board: "2026-01-01T00:00"}
					return true
				})
				path, follow := cn.TaskFiles.ListsPath(c.hit), f.follow
				if op == "move" { // it stops there, the list at its old place too
					follow = []string{board}
				}
				at := store.StepSync
				if name == "only not committed" {
					at = store.StepCommit
				}
				pins := accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("bob")))
				was, done := accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(shares)), false
				cn.Steps = func(step store.Step, l store.Landing) error {
					if step != at || done || !slices.ContainsFunc(l.Writes, func(w storage.Write) bool { return w.Rel == accesstest.Rel(cn.Access, path) }) {
						return nil
					}
					done = true
					if f.back != "" && c.hit == shares {
						accesstest.ByHandAt(t, cn.Access, path, strings.Replace(f.back, there, was, 1))
					}
					return f.fail
				}
				want := f.fail
				if op == "move" && !errors.Is(want, storage.ErrTakeBack) { // its first part isn't committed: it stops there
					want = ErrListMoveInPart
				}
				if err := c.run(sharedtest.HoldPages(t, cn), cn); !done || !errors.Is(err, want) ||
					want == ErrListMoveInPart && !strings.HasSuffix(err.Error(), "as the new copy couldn't be committed. First commit it (Commit All in Uncommitted Changes) or rename the new list; only then delete the old one, or the text may be lost.") {
					t.Fatalf("answered %v, want %v", err, want)
				}
				if got := slices.Sorted(maps.Keys(cn.WatchesOf("alice").Lists)); !slices.Equal(got, follow) {
					t.Errorf("alice follows %q, want %q", got, follow)
				}
				if op == "move" {
					if got := accesstest.File(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.UserOwner("bob"))); got != pins || !strings.Contains(pins, "board") {
						t.Errorf("bob's pins followed the stopped move: %s, want %s", got, pins)
					}
					return
				}
				reg, err := cn.TaskFiles.ReadListsStrict(taskmodel.UserOwner("bob"))
				if err != nil {
					t.Fatal(err)
				}
				stands := slices.Equal(follow, []string{board})
				if pinned := strings.Contains(reg.Encode(), "board"); pinned != stands {
					t.Errorf("bob's pin there: %t, want %t", pinned, stands)
				}
				page := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "plans.md")))
				if old := strings.Contains(page, "main/board"); old != (stands || op == "delete") {
					t.Errorf("dev's page after the %s, the list standing %t: %q", op, stands, page)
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
				accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.ListsPath(shares), c.text)
			}
			cn.TaskFiles.Lock()
			defer cn.TaskFiles.Unlock()
			if got := cn.listStands(shares, "board", c.err); got != c.want {
				t.Errorf("stands %t, want %t", got, c.want)
			}
		})
	}
}
