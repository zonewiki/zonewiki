package content

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// undoUploadsMany: a wiki whose last commit changed UndoBatch+1 pages and
// uploads three files, the undo of it planned; and the uploads' rels.
func undoUploadsMany(t *testing.T) (cn *Content, plan *pages.UndoPlan, uploads []string) {
	t.Helper()
	cn = importOpContent(t)
	first, second := map[string]string{}, map[string]string{}
	for i := range pages.UndoBatch + 1 {
		rel := fmt.Sprintf("main/n%02d.md", i)
		first[rel], second[rel] = "# N\n", "# N\n\nChanged.\n"
	}
	for i := range 3 {
		rel := layouttest.Uploads(layouttest.Main, fmt.Sprintf("f%d.bin", i))
		uploads = append(uploads, rel)
		first[rel], second[rel] = "one", "two"
	}
	undoHistoryCommit(t, cn, "Create many", first)
	sha := undoHistoryCommit(t, cn, "Change many", second)
	asked, err := cn.UndoAsked(access.AsUser("alice"), versionAtMain(t, cn, sha))
	if err != nil {
		t.Fatal(err)
	}
	if plan, err = cn.PlanUndo(asked); err != nil {
		t.Fatal(err)
	}
	return cn, plan, uploads
}

// The second look at the uploads of an undo of many files asks git about
// all of them at once, few uploads among them or not.
func TestUploadsOfALargeUndoAreLookedAtAgainAtOnce(t *testing.T) {
	storeOnDiskOnly(t, "it counts the gits run")
	cn, plan, _ := undoUploadsMany(t)
	runs := undoTextsGit(t, `GIT "$@"`)
	if err := cn.UploadsAsLeft(plan); err != nil {
		t.Fatal(err)
	}
	if ran := runs(); len(ran) != 2 {
		t.Errorf("%d gits, want a status and a log:\n%s", len(ran), strings.Join(ran, "\n"))
	}
}

// An upload of a large undo replaced once the undo was planned, on disk
// or by a commit, or that git can't say of then, refuses the undo:
// nothing is written.
func TestALargeUndoIsRefusedWhereAnUploadChangedOnceItWasPlanned(t *testing.T) {
	storeOnDiskOnly(t, "a file replaced on disk and git's reads failing")
	for name, c := range map[string]struct {
		meanwhile func(t *testing.T, cn *Content, rel string)
		upload    string // what the upload holds then
		changed   bool   // refused as changed since
	}{
		"replaced on disk": {func(t *testing.T, cn *Content, rel string) {
			if err := os.WriteFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), []byte("by hand"), 0o666); err != nil {
				t.Fatal(err)
			}
		}, "by hand", true},
		"replaced by a commit": {func(t *testing.T, cn *Content, rel string) {
			undoHistoryCommit(t, cn, "Upload again", map[string]string{rel: "three"})
		}, "three", true},
		"status fails": {func(t *testing.T, _ *Content, _ string) { plaintest.FailingGit(t, "status") }, "two", false},
		"log fails":    {func(t *testing.T, _ *Content, _ string) { plaintest.FailingGit(t, "log") }, "two", false},
	} {
		t.Run(name, func(t *testing.T) {
			cn, plan, uploads := undoUploadsMany(t)
			ph := sharedtest.HoldPages(t, cn)
			c.meanwhile(t, cn, uploads[1])
			_, err := cn.ApplyUndo(ph, access.AsUser("alice"), plan, "")
			if err == nil {
				t.Error("the undo was done")
			} else if want := pages.MsgUndoChangedSince.With(uploads[1]).String(); c.changed && err.Error() != want {
				t.Errorf("refused with %q, want %q", err, want)
			} else if r, _ := refusal.RefusalOf(err); c.changed && r.Kind != refusal.RefusedConflict {
				t.Errorf("refused as %v", r.Kind)
			}
			undoLandHolds(t, cn, c.upload, uploads[1])
			undoLandHolds(t, cn, "two", uploads[0], uploads[2])
			undoLandHolds(t, cn, "# N\n\nChanged.\n", "main/n00.md")
		})
	}
}
