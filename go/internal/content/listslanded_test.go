package content

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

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
		err = os.MkdirAll(filepath.Dir(cn.TaskFiles.ListsPath(garden)), 0o777)
	}
	if err == nil {
		err = os.WriteFile(cn.TaskFiles.ListsPath(garden), []byte("{\"lists\": [{\"name\": \"byhand\"}]}\n"), 0o644)
	}
	if err == nil {
		err = cn.CommitLists(access.AsUser("alice"), "Create list #probe", paths)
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
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	refuseCommits(t, cn)
	ref, err := cn.CreateListOp(access.AsUser("alice"), "board", false, true, "garden", "")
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
