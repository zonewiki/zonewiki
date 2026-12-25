package content

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
)

// Of what a landing wrote only what its user sees is named to them: no
// page, upload or task file of another's private space.
func TestOnlyWrittenFilesItsUserSeesAreNamed(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	hers, his := layouttest.Own("alice"), layouttest.Own("bob")
	want := []string{"main/p.md", layouttest.Uploads(hers, "x.bin"), layouttest.Tasks(hers, "tasks.json")}
	d := storage.Landed{Written: append(slices.Clone(want), his+"/p.md", layouttest.Uploads(his, "x.bin"), layouttest.Tasks(his, "tasks.json"))}
	if got := cn.seenWritten(access.AsUser("alice"), d); !slices.Equal(got, want) {
		t.Errorf("alice is told of %q, want %q", got, want)
	}
	if len(d.Written) != 6 {
		t.Errorf("the landing's own list was cut to %q", d.Written)
	}
}

// An undo and a tag's rename hand on none but those: bob's plan of a page
// of his own space, landed as alice's (no door does), names her nothing.
func TestAnUndoAndATagRenameNameNoFileItsUserDoesntSee(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	his := layouttest.Own("bob", "p.md")
	accesstest.Land(t, cn.Access, "bob", "Create", map[string]*string{his: plaintest.TextPtr("# P\n")})
	accesstest.Land(t, cn.Access, "bob", "Update", map[string]*string{his: plaintest.TextPtr("# P\n\n[[tasks: tag=foo]]\n")})
	ph := sharedtest.HoldPages(t, cn)
	for user, want := range map[string][]string{"bob": {his}, "alice": nil} {
		plan, err := cn.CheckTagRename(access.AsUser("bob"), "foo", "foo2", false)
		if err != nil {
			t.Fatal(err)
		}
		done := &tagRename{}
		if err := cn.landTagRename(ph, access.AsUser(user), plan, taskfiles.TaskLanding{}, func([]string) []string { return nil }, "", done); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(done.Written, want) {
			t.Errorf("a tag's rename names %s %q, want %q", user, done.Written, want)
		}
		key, _, _ := cn.HistoryOfRel(his)
		asked, err := cn.UndoAsked(access.AsUser("bob"), []storage.VersionAt{{Store: key, ID: storage.Version(storetest.HeadSHA(t, cn.Store, string(key)))}})
		if err != nil {
			t.Fatal(err)
		}
		undo, err := cn.PlanUndo(asked)
		if err != nil {
			t.Fatal(err)
		}
		undone, err := cn.ApplyUndo(ph, access.AsUser(user), undo, "")
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(undone.Written, want) {
			t.Errorf("an undo names %s %q, want %q", user, undone.Written, want)
		}
	}
}
