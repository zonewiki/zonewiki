package content

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
)

// undoUploadsMany: a wiki whose last commit changed UndoBatch+1 pages and
// uploads three files (two of names git would quote, or take for an option
// or a pattern), the undo of it planned; and the uploads' rels.
func undoUploadsMany(t *testing.T) (cn *Content, plan *pages.UndoPlan, uploads []string) {
	t.Helper()
	cn = importOpContent(t)
	first, second := map[string]string{}, map[string]string{}
	for i := range pages.UndoBatch + 1 {
		rel := fmt.Sprintf("main/n%02d.md", i)
		first[rel], second[rel] = "# N\n", "# N\n\nChanged.\n"
	}
	for _, name := range []string{"-f 0.bin", "f[1] ü.bin", "f2.bin"} {
		rel := layouttest.Uploads(layouttest.Main, name)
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

// An upload of a large undo replaced, taken away or renamed once the undo
// was planned, on disk or by a commit, or that git can't say of then,
// refuses the undo: nothing is written. The second look says so by
// itself, before the landing compares the stamps.
func TestALargeUndoIsRefusedWhereAnUploadChangedOnceItWasPlanned(t *testing.T) {
	storeOnDiskOnly(t, "a file replaced on disk and git's reads failing")
	byHand := func(t *testing.T, cn *Content, rel, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for name, c := range map[string]struct {
		meanwhile func(t *testing.T, cn *Content, rel string)
		upload    string // what the upload holds then
		changed   bool   // refused as changed since
	}{
		"replaced on disk": {func(t *testing.T, cn *Content, rel string) {
			byHand(t, cn, rel, "by hand")
		}, "by hand", true},
		"replaced on disk, ignored by git": {func(t *testing.T, cn *Content, rel string) {
			byHand(t, cn, "main/.gitignore", "*.bin\n")
			byHand(t, cn, rel, "by hand")
		}, "by hand", true},
		"taken away on disk": {func(t *testing.T, cn *Content, rel string) {
			if err := os.Remove(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err != nil {
				t.Fatal(err)
			}
		}, "", true},
		"renamed by a commit": {func(t *testing.T, cn *Content, rel string) {
			text := "two"
			accesstest.Land(t, cn.Access, "alice", "Rename", map[string]*string{rel: nil, layouttest.Uploads(layouttest.Main, "g.bin"): &text})
		}, "", true},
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
			_, applied := cn.ApplyUndo(ph, access.AsUser("alice"), plan, "")
			for what, err := range map[string]error{"the second look": cn.UploadsAsLeft(plan), "the undo": applied} {
				if err == nil {
					t.Errorf("%s refused nothing", what)
				} else if want := pages.MsgUndoChangedSince.With(uploads[1]).String(); c.changed && err.Error() != want {
					t.Errorf("%s refused with %q, want %q", what, err, want)
				} else if r, _ := refusal.RefusalOf(err); c.changed && r.Kind != refusal.RefusedConflict {
					t.Errorf("%s refused as %v", what, r.Kind)
				}
			}
			undoLandHolds(t, cn, c.upload, uploads[1])
			undoLandHolds(t, cn, "two", uploads[0], uploads[2])
			undoLandHolds(t, cn, "# N\n\nChanged.\n", "main/n00.md")
		})
	}
}
