package content

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// listRenameLandingWiki: alice's main-space list #board, pinned by bob,
// whose rename's landing in the main space answers fail (refused or
// failed before placing, again where tried alone); its other places'
// landings go on.
func listRenameLandingWiki(t *testing.T, fail error) *Content {
	t.Helper()
	cn := importOpContent(t)
	mustList(t, cn, "alice", "board", false)
	if err := cn.PinListOp(access.AsUser("bob"), "board", "1"); err != nil {
		t.Fatal(err)
	}
	land := cn.TaskFiles.Land
	cn.TaskFiles.Land = func(user, message string, tasks []string, l storage.Landing) (storage.Landed, error) {
		if strings.HasPrefix(message, "Rename list #board") && len(l.Writes) > 0 {
			return storage.Landed{}, fail
		}
		return land(user, message, tasks, l)
	}
	return cn
}

// listRenameLandingPinKept: bob's pin still names #board, the list's name
// as it stayed, and no commit re-pointed it.
func listRenameLandingPinKept(t *testing.T, cn *Content) {
	t.Helper()
	if pins := cn.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned; !slices.Contains(pins, "board") {
		t.Errorf("bob's pins %v: re-pointed to a list that isn't there", pins)
	}
	if r := cn.RunGit("log", "--format=%s", "--", "spaces/~/bob/_tasks/lists.json"); strings.Contains(r.Stdout, "Re-point") {
		t.Errorf("bob's registry committed re-pointed:\n%s", r.Stdout)
	}
}

// A rename whose list's registry is refused (a hand edit since) with
// nothing else written is a refusal, its other places' pins not
// re-pointed: they'd name a list that isn't there.
func TestARenameWhoseRegistryIsRefusedLeavesOthersPins(t *testing.T) {
	t.Parallel()
	cn := listRenameLandingWiki(t, storage.ErrChanged)
	_, err := cn.RenameListOp(access.AsUser("alice"), "board", "plank", "")
	if pagefiles.WrittenAnyway(err) || !listsContentRefusedWith(err, refusal.RefusedConflict) {
		t.Errorf("told %v, not the lists' refusal", err)
	}
	listRenameLandingPinKept(t, cn)
}

// A rename refused beside a page of another place it re-pointed is "in
// part": the page, on disk, is committed apart (no other's commit takes
// it in), the pin is not.
func TestARenameRefusedBesideAnotherPlacesPageSaysInPart(t *testing.T) {
	t.Parallel()
	cn := listRenameLandingWiki(t, storage.ErrChanged)
	page := filepath.Join(cn.Cfg.Data, "spaces", "dev", "plans.md")
	if err := os.MkdirAll(filepath.Dir(page), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(page, []byte("# Plans\n\n[[tasks: list=main/board]]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	cn.RunGit("add", "-A")
	cn.RunGit("commit", "-qm", "plans")
	_, err := cn.RenameListOp(access.AsUser("alice"), "board", "plank", "")
	if !pagefiles.WrittenAnyway(err) {
		t.Errorf("told %v, not in part", err)
	}
	if st := cn.RunGit("status", "--porcelain", "-uall").Stdout; st != "" {
		t.Errorf("left uncommitted:\n%s", st)
	}
	if r := cn.RunGit("log", "-1", "--format=%s", "--", "spaces/dev/plans.md"); r.Stdout != "Re-point links and pins to a renamed list\n" {
		t.Errorf("the page's last commit: %q", r.Stdout)
	}
	listRenameLandingPinKept(t, cn)
}

// A rename whose filing fails before placing anything, its task's file
// re-pointed on disk, is "in part"; the pin stays.
func TestARenameWhoseFilingFailsLeavesOthersPins(t *testing.T) {
	t.Parallel()
	cn := listRenameLandingWiki(t, errors.New("no space left on device"))
	if _, err := cn.CreateTask(access.AsUser("alice"), jsonobj.Obj{"title": []byte(`"Beans"`), "list": []byte(`"board"`)}, "Beans"); err != nil {
		t.Fatal(err)
	}
	_, err := cn.RenameListOp(access.AsUser("alice"), "board", "plank", "")
	if !pagefiles.WrittenAnyway(err) {
		t.Errorf("told %v, not in part", err)
	}
	listRenameLandingPinKept(t, cn)
}
