package tasks

import (
	"errors"
	"fmt"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// What listsLanded says keeps an error's own words where it has them: a
// refusal, a write said already (written or not) and a take-back in part
// are themselves; only a plain failure (a full disk naming a path) becomes
// the not-saved words, not written.
func TestListsLandedKeepsWhatAnErrorSaysOfItself(t *testing.T) {
	refused := refusal.RefuseAs(refusal.RefusedConflict, msgListsChanged)
	made := pagefiles.MadeInPart("made in part", errors.New("x"))
	takeBack := fmt.Errorf("%w: denied", storage.ErrTakeBack)
	for _, err := range []error{refused, made, takeBack} {
		if got := listsLanded(err); got != err {
			t.Errorf("%v became %v", err, got)
		}
	}
	if !pagefiles.WrittenAnyway(listsLanded(made)) {
		t.Error("a write made in part is said as not written")
	}
	plain := listsLanded(errors.New("open /srv/wiki/.tasks.json-1: no space left on device"))
	if pagefiles.WrittenAnyway(plain) || plain.(interface{ Said() string }).Said() != shared.MsgListsNotSaved.With().String() {
		t.Errorf("a full disk: %v", plain)
	}
}

// A list op whose registry's landing is refused before anything is placed
// (a hand edit of lists.json since the write: storage.ErrChanged) is told
// as not saved, a refusal to read again, never "written but not
// committed": the pending registry is dropped at Unlock, the hand edit
// stays, the new list is nowhere.
func TestListsLandedRefusedBeforeWritingSaysNotSaved(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	garden := taskmodel.SpaceOwner("garden")
	cn.TaskFiles.Lock()
	reg := cn.TaskFiles.ReadLists(garden)
	reg.Lists = append(reg.Lists, &taskfiles.List{Name: "probe", Settings: map[string]string{}})
	paths, err := cn.TaskFiles.WriteListsLocked(access.AsUser("alice"), garden, reg)
	if err == nil {
		accesstest.ByHandAt(t, cn.Access, cn.TaskFiles.ListsPath(garden), "{\"lists\": [{\"name\": \"byhand\"}]}\n")
	}
	if err == nil {
		err = cn.commitLists(access.AsUser("alice"), "Create list #probe", paths)
	}
	cn.TaskFiles.Unlock()
	if pagefiles.WrittenAnyway(err) || !listsContentRefusedWith(err, refusal.RefusedConflict) {
		t.Fatalf("told %v (written anyway: %v), not a refusal of a change not saved", err, pagefiles.WrittenAnyway(err))
	}
	if got := cn.TaskFiles.ReadLists(garden); got.Find("probe") != nil || got.Find("byhand") == nil {
		t.Errorf("garden's lists after the refusal: %+v", got.Lists)
	}
}

// A new space list whose landing places it but can't commit it (git
// refuses) keeps its creator's pin, in their own registry, written as the
// list is: the list is made, so is the pin; both said as not committed.
func TestListsLandedNotCommittedKeepsTheCreatorsPin(t *testing.T) {
	t.Parallel()
	cn := listsContentOpsWiki(t)
	storetest.GitOn(t, cn.Store, "garden", "~/alice/home") // each a repository before its commits are refused
	refuseCommits(t, cn)
	ph := sharedtest.HoldPages(t, cn)
	ref, err := cn.CreateListOp(ph, access.AsUser("alice"), "board", false, true, "garden", "", nil)
	if err == nil || !pagefiles.WrittenAnyway(err) {
		t.Fatalf("the write: %v", err)
	}
	if cn.TaskFiles.ReadLists(taskmodel.SpaceOwner("garden")).Find("board") == nil {
		t.Fatal("the list isn't written")
	}
	if pins := cn.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Contains(pins, ref) {
		t.Errorf("alice's pins %v lost %s", pins, ref)
	}
}
