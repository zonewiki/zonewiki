package tasks

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// listMoveLandingWiki: alice's main-space list #board with a task,
// pinned and followed by alice, named by a page of dev
// (spaces/dev/plans.md, which goes into her move's landing) and by her
// own page (spaces/~/alice/mine.md, Zonewiki's landing after it), all
// committed.
func listMoveLandingWiki(t *testing.T) *Tasks {
	t.Helper()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		mustList(t, ph, cn, "alice", "board", false)
		newTestTask(t, ph, cn, "alice", "Beans", false, "list", "board")
	})
	if err := cn.PinListOp(alice, "board", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.FollowListOp(alice, "board", true); err != nil {
		t.Fatal(err)
	}
	listsContentWriteWikiFiles(t, cn, "Pages", layouttest.Space("dev", "plans.md"), "# P\n\n[[tasks: list=main/board]]\n",
		layouttest.Own("alice", "mine.md"), "# P\n\n[go](/tasks?list=board)\n")
	return cn
}

// listMoveLandingMove: alice moves #board into dev as SetListPlaceOp
// does, between run once it is planned and its pages read, before
// anything lands (a hand edit there).
func listMoveLandingMove(t *testing.T, ph shared.PagesHeld, cn *Tasks, between func()) error {
	t.Helper()
	alice := access.AsUser("alice")
	_, asked := cn.SetListPlaceOp(ph, alice, "board", "dev", "", "")
	var err error
	_, err = cn.SetListPlaceOp(ph, alice, "board", "dev", sharedtest.AskDigest(t, asked), "", func([]string) error { between(); return nil })
	return err
}

// listMoveLandingPut: a hand edit of the wiki's file rel.
func listMoveLandingPut(t *testing.T, cn *Tasks, rel, text string) {
	t.Helper()
	accesstest.ByHandAt(t, cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), text)
}

// listMoveLandingNothing: the move left nothing anywhere: the list in the
// main space, alice's pin at its address there, her page as it was, no
// commit of the move or of another place's re-pointing.
func listMoveLandingNothing(t *testing.T, cn *Tasks) {
	t.Helper()
	if cn.TaskFiles.ReadLists(taskmodel.SharedOwner()).Find("board") == nil || cn.TaskFiles.ReadLists(taskmodel.SpaceOwner("dev")).Find("board") != nil {
		t.Error("the list moved")
	}
	if pins := cn.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Contains(pins, "board") {
		t.Errorf("alice's pins %v: re-pointed to a list that isn't there", pins)
	}
	if log := x1Subjects(t, cn); strings.Contains(log, "Re-point") || strings.Contains(log, "Move list") {
		t.Errorf("committed:\n%s", log)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Own("alice", "mine.md"))); got != "# P\n\n[go](/tasks?list=board)\n" {
		t.Errorf("alice's page re-pointed: %q", got)
	}
}

// A move whose own landing is refused by a hand edit of a page of the
// place it goes to, after its read, is a conflict and lands nothing
// anywhere: no other place's page or pin names an address no list has.
func TestAMoveRefusedAtItsOwnLandingLandsNoOtherPlace(t *testing.T) {
	t.Parallel()
	cn := listMoveLandingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	err := listMoveLandingMove(t, ph, cn, func() {
		listMoveLandingPut(t, cn, layouttest.Space("dev", "plans.md"), "# P\n\n[[tasks: list=main/board]] by hand\n")
	})
	if pagefiles.WrittenAnyway(err) || !listsContentRefusedWith(err, refusal.RefusedConflict) {
		t.Errorf("told %v, not the lists' refusal", err)
	}
	listMoveLandingNothing(t, cn)
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "plans.md"))); !strings.Contains(got, "by hand") {
		t.Errorf("dev's hand edit overwritten: %q", got)
	}
}

// Another place refused (a hand edit of alice's own page after the read)
// keeps the old address there alone: the move is done, said in part to
// alice, who sees her page; she follows the list where it went.
func TestAMoveWithAnotherPlaceRefusedFollowsTheList(t *testing.T) {
	t.Parallel()
	cn := listMoveLandingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	err := listMoveLandingMove(t, ph, cn, func() {
		listMoveLandingPut(t, cn, layouttest.Own("alice", "mine.md"), "# P\n\n[go](/tasks?list=board) by hand\n")
	})
	if !pagefiles.WrittenAnyway(err) || err == nil || strings.Contains(err.Error(), "not committed") || !strings.Contains(err.Error(), shared.MsgListsMadeInPart.With().String()) {
		t.Errorf("told %v, not in part", err)
	}
	if cn.TaskFiles.ReadLists(taskmodel.SpaceOwner("dev")).Find("board") == nil {
		t.Error("the list not moved")
	}
	if _, ok := cn.WatchesOf("alice").Lists[shared.ListFollowKey(taskmodel.SpaceOwner("dev"), "board")]; !ok {
		t.Errorf("alice follows %v, not the list in dev", cn.WatchesOf("alice").Lists)
	}
	if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Own("alice", "mine.md"))); !strings.Contains(got, "by hand") {
		t.Errorf("alice's hand edit overwritten: %q", got)
	}
}

// A move whose landing fails in the store (a folder where the list's
// tasks are to be filed in dev) is said in the lists' words, never the
// store's text, which names a path.
func TestAMoveTheStoreFailsSaysNoPath(t *testing.T) {
	t.Parallel()
	aMoveTheStoreFailsSaysNoPath(t)
}

// TestAMoveTheStoreFailsSaysNoPath on SQLite.
func TestOnSQLiteAMoveTheStoreFailsSaysNoPath(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAMoveTheStoreFailsSaysNoPath")
	aMoveTheStoreFailsSaysNoPath(t)
}

// aMoveTheStoreFailsSaysNoPath: TestAMoveTheStoreFailsSaysNoPath, on the store in use.
func aMoveTheStoreFailsSaysNoPath(t *testing.T) {
	cn := listMoveLandingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	err := listMoveLandingMove(t, ph, cn, func() {
		x1InTheWay(t, cn, layouttest.TasksFile(layouttest.Space("dev"), "board"))
	})
	var said *pagefiles.WriteError
	told := fmt.Sprint(err)
	if storetest.KeptWhole() && errors.As(err, &said) {
		told = said.Said() // the commit's failure (x1InTheWay) under what the user is told
	}
	if err == nil || strings.Contains(told, cn.Cfg.Data) || strings.Contains(told, layouttest.Tasks(layouttest.Main)) {
		t.Errorf("told %v", err)
	}
	if _, refused := refusal.RefusalOf(err); !refused && !errors.As(err, &said) {
		t.Errorf("told %v, in no words of the lists'", err)
	}
	listMoveLandingNothing(t, cn)
}

// A delete whose unpin in alice's own registry isn't committed (a commit
// hook fails it) is said to her, who sees her place; nobody follows the
// list gone all the same.
func TestADeleteWithAFailedUnpinLetsGoOfTheList(t *testing.T) {
	t.Parallel()
	aDeleteWithAFailedUnpinLetsGoOfTheList(t)
}

// TestADeleteWithAFailedUnpinLetsGoOfTheList on SQLite.
func TestOnSQLiteADeleteWithAFailedUnpinLetsGoOfTheList(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestADeleteWithAFailedUnpinLetsGoOfTheList")
	aDeleteWithAFailedUnpinLetsGoOfTheList(t)
}

// aDeleteWithAFailedUnpinLetsGoOfTheList: TestADeleteWithAFailedUnpinLetsGoOfTheList, on the store in use.
func aDeleteWithAFailedUnpinLetsGoOfTheList(t *testing.T) {
	cn := listMoveLandingWiki(t)
	accesstest.GitRefuses(t, cn.Access, func(l store.Landing) bool { return strings.HasPrefix(string(l.Message), "Unpin") })
	x1RefuseCommit(cn, "Unpin") // the hook's refusal where git isn't the store: nothing of the unpin placed
	registry := cn.TaskFiles.ListsPath(taskmodel.UserOwner("alice"))
	before := accesstest.File(t, cn.Access, registry)
	ph := sharedtest.HoldPages(t, cn)
	_, err := cn.DeleteListOp(ph, access.AsUser("alice"), "board", "", false, "", "")
	if err == nil || !storetest.KeptWhole() && !pagefiles.WrittenAnyway(err) {
		t.Errorf("alice is told %v", err)
	}
	if storetest.KeptWhole() {
		// Nothing placed: the error is the unpin's refusal, her registry as it was.
		if err == nil || !strings.Contains(err.Error(), "the commit refused") {
			t.Errorf("alice is told %v, not her unpin's refusal", err)
		}
		if accesstest.File(t, cn.Access, registry) != before {
			t.Error("alice's registry changed, though her unpin was refused")
		}
	}
	if cn.TaskFiles.ReadLists(taskmodel.SharedOwner()).Find("board") != nil {
		t.Error("the list not deleted")
	}
	if w := cn.WatchesOf("alice"); len(w.Lists) != 0 {
		t.Errorf("alice follows %v", w.Lists)
	}
}

// A move pends the registry of the place the list goes to before the one
// it leaves: whoever reads both in between finds the list in one at least
// (the names of the spaces' lists: access's spaceListNames).
func TestAMovingListIsInOneRegistryAllAlong(t *testing.T) {
	t.Parallel()
	cn := listMoveLandingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	may, asked, both := cn.TaskFiles.MayWrite, 0, 0
	err := listMoveLandingMove(t, ph, cn, func() {
		cn.TaskFiles.MayWrite = func(user access.Asker, owners ...access.Owner) error { // asked before each registry pends
			asked++
			in := 0
			for _, o := range []access.Owner{taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")} {
				if cn.TaskFiles.ReadLists(o).Find("board") != nil {
					in++
				}
			}
			if in == 0 {
				t.Errorf("asked %d times: the list is in neither registry", asked)
			}
			if in == 2 {
				both++
			}
			return may(user, owners...)
		}
	})
	if err != nil || both == 0 {
		t.Errorf("moved: %v; seen in both registries %d of %d times", err, both, asked)
	}
}
