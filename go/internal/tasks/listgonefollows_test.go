package tasks

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// Who followed a list lets go of it where its delete leaves only a part
// after the list undone. Where the delete stopped before that they follow it
// still, and once it is taken away by hand a new list
// of that name is followed by nobody yet, nor one renamed to it.
func TestANewListHasNoFollowersOfTheOneBefore(t *testing.T) {
	const later, lists = "main/_tasks/lists/board/tasks.json", "main/_tasks/lists.json"
	bob := access.AsUser("bob")
	for name, c := range map[string]struct {
		hit    string
		rename bool
		after  bool // still followed after the delete
	}{"gone": {later, false, false}, "taken by hand": {lists, false, true}, "renamed to it": {lists, true, true}} {
		t.Run(name, func(t *testing.T) {
			key := shared.ListFollowKey(taskmodel.SharedOwner(), "board")
			cn, _, err := partDeleteGone(t, c.hit, func(cn *Tasks) error {
				cn.ChangeWatches("bob", func(w *shared.Watched) bool {
					w.Lists = map[string]string{key: "2026-01-01T00:00"}
					return true
				})
				return errPartFull
			})
			if err == nil {
				t.Fatal("answered as made")
			}
			if has := cn.WatchesOf("bob").Lists[key] != ""; has != c.after {
				t.Errorf("after the delete bob follows it: %v, want %v (%v)", has, c.after, err)
			}
			if c.after {
				reg, err := cn.TaskFiles.ReadListsStrict(taskmodel.SharedOwner())
				if err != nil {
					t.Fatal(err)
				}
				reg.Lists = slices.DeleteFunc(reg.Lists, func(l *taskfiles.List) bool { return l.Name == "board" })
				accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.ListsPath(taskmodel.SharedOwner()), reg.Encode())
			}
			cn.WithPagesLocked(func(ph shared.PagesHeld) {
				made := "board"
				if c.rename {
					made = "shelf"
				}
				ref, err := cn.CreateListOp(ph, access.AsUser("alice"), made, false, false, "", "")
				if err == nil && c.rename {
					_, err = cn.RenameListOp(ph, access.AsUser("alice"), ref, "board", "")
				}
				if err != nil {
					t.Fatal(err)
				}
			})
			if got := cn.FollowsList(bob, cn.TaskLists(bob)); len(got) != 0 {
				t.Errorf("bob follows %v", got)
			}
		})
	}
}

// A pin of a list goes with it also where a part after the list isn't made.
func TestAPinOfAListGoneInPartGoes(t *testing.T) {
	pins := func(cn *Tasks) string {
		reg, err := cn.TaskFiles.ReadListsStrict(taskmodel.UserOwner("bob"))
		if err != nil {
			t.Fatal(err)
		}
		return reg.Encode()
	}
	cn, _, err := partDeleteGone(t, "main/_tasks/lists/board/tasks.json", func(*Tasks) error { return errPartFull }, func(cn *Tasks) {
		if err := cn.PinListOp(access.AsUser("bob"), "board", "1"); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(pins(cn), "board") {
			t.Fatal("not pinned")
		}
	})
	if !errors.Is(err, taskfiles.ErrListGone) {
		t.Errorf("answered %v", err)
	}
	if got := pins(cn); strings.Contains(got, "board") {
		t.Errorf("bob's registry: %s", got)
	}
}
