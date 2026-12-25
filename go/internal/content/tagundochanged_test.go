package content

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// tagUndoChangedFiles: the task files' storage, each task file written
// again by another hand (a newline more or less: the same tasks) at an
// open: before it (before) or after it; after open number at alone (0:
// every open). opens counts them. only: that file alone ("": every one).
type tagUndoChangedFiles struct {
	storage.Files
	root   string
	t      *testing.T
	before bool
	at     int32
	opens  *atomic.Int32
	only   string
	cn     *Content
}

func (f tagUndoChangedFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	if !strings.HasSuffix(rel, ".json") || f.only != "" && rel != f.only {
		return f.Files.Open(ctx, rel)
	}
	n := f.opens.Add(1)
	hand := f.at == 0 || n == f.at
	if hand && f.before {
		f.rewrite(rel)
	}
	file, err := f.Files.Open(ctx, rel)
	if hand && !f.before {
		f.rewrite(rel)
	}
	return file, err
}

// rewrite: rel written again, a newline added or taken away, in place by
// a rename (an open file keeps what it read); one not there stays so.
func (f tagUndoChangedFiles) rewrite(rel string) {
	path := filepath.Join(f.root, filepath.FromSlash(rel))
	b, err := os.ReadFile(path)
	if storetest.KeptWhole() {
		b, err = x1ReadAll(f.Files, rel)
	}
	if err != nil { // not there: nothing to edit
		return
	}
	text, ok := strings.CutSuffix(string(b), "\n")
	if !ok {
		text += "\n"
	}
	if storetest.KeptWhole() {
		accesstest.LandByHand(f.t, f.cn.Access, "", "", []storage.Write{{Rel: rel, Text: &text}})
		return
	}
	if err := os.WriteFile(path+".hand", []byte(text), 0o644); err != nil {
		f.t.Error(err)
	} else if err := os.Rename(path+".hand", path); err != nil {
		f.t.Error(err)
	}
}

// tagUndoChangeTaskFiles: from now on, cn's task files written again by
// hand at their opens (tagUndoChangedFiles), of only where it is given;
// the count of the opens.
func tagUndoChangeTaskFiles(t *testing.T, cn *Content, before bool, at int32, only string) *atomic.Int32 {
	files, opens := cn.TaskFiles.Storage, &atomic.Int32{}
	cn.TaskFiles.Storage = func() storage.Files {
		return tagUndoChangedFiles{files(), cn.Cfg.Data, t, before, at, opens, only, cn}
	}
	return opens
}

// tagUndoRefused: err is the refusal of a write whose tasks changed
// meanwhile.
func tagUndoRefused(t *testing.T, err error) {
	t.Helper()
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || err.Error() != errTasksChangedMeanwhile.Error() {
		t.Errorf("not refused as the tasks changed meanwhile: %v", err)
	}
}

// tagUndoRenamed: the tag's rename in tagUndoLandingWiki, by alice, and
// its commit.
func tagUndoRenamed(t *testing.T, ph shared.PagesHeld, cn *Content) string {
	t.Helper()
	if _, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, ""); err != nil {
		t.Fatal(err)
	}
	return accesstest.Head(t, cn.Access)
}

// A tag's rename whose task file changes after its read is refused as
// the tasks changed meanwhile, naming no file, nothing written: at its
// landing (the file edited while the rename commits a page's text not
// yet in git) and while it plans (the file read again at another stamp).
func TestATagRenameOverAChangedTaskFileIsAConflict(t *testing.T) {
	t.Parallel()
	for _, when := range []string{"landing", "planning"} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			cn, a, b := tagUndoLandingWiki(t)
			head := accesstest.Head(t, cn.Access)
			if when == "landing" {
				if !storetest.KeptWhole() {
					accesstest.ByHandAt(t, cn.Access, a, "# A, edited\n\n[[tasks: tag=old]]\n")
				} else { // no hand edit stays out of a version there: bob's draft, committed first
					accesstest.LandDraft(t, cn.Access, accesstest.Rel(cn.Access, a), "bob", "# A, edited\n\n[[tasks: tag=old]]\n")
				}
				tf := tagUndoTaskFile(t, cn)
				accesstest.EditOnNextCommit(t, cn.Access, tf, accesstest.File(t, cn.Access, tf)+"\n")
			} else {
				tagUndoChangeTaskFiles(t, cn, true, 0, "")
			}
			ph := sharedtest.HoldPages(t, cn)
			_, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, "")
			tagUndoRefused(t, err)
			if !strings.Contains(accesstest.File(t, cn.Access, b), "tag=old") {
				t.Error("b renamed, the rename refused")
			}
			if when == "planning" && !x1NothingAfter(t, cn, head) {
				t.Error("committed, the rename refused")
			}
		})
	}
}

// An undo with tasks whose task file changes after its read is refused
// as the tasks changed meanwhile, nothing undone: while it plans (the
// file read again at another stamp) and at its landing (the file edited
// after the plan's last read: the open counted in a twin wiki's undo).
func TestAnUndoOverAChangedTaskFileIsAConflict(t *testing.T) {
	t.Parallel()
	for _, when := range []string{"planning", "landing"} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			var at int32
			if when == "landing" {
				twin, _, _ := tagUndoLandingWiki(t)
				ph := sharedtest.HoldPages(t, twin)
				sha := tagUndoRenamed(t, ph, twin)
				opens := tagUndoChangeTaskFiles(t, twin, false, -1, tagUndoTaskRel)
				twin.Steps = func(step store.Step, l store.Landing) error {
					if at == 0 && len(l.Writes) > 0 {
						at = opens.Load()
					}
					return nil
				}
				if _, err := twin.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, twin, sha), "", nil); err != nil || at == 0 {
					t.Fatalf("the twin's undo: %v, %d opens", err, at)
				}
			}
			cn, a, _ := tagUndoLandingWiki(t)
			ph := sharedtest.HoldPages(t, cn)
			sha := tagUndoRenamed(t, ph, cn)
			tagUndoChangeTaskFiles(t, cn, false, at, tagUndoTaskRel)
			_, err := cn.UndoChangesOp(ph, access.AsUser("alice"), versionAtMain(t, cn, sha), "", nil)
			tagUndoRefused(t, err)
			if !x1NothingAfter(t, cn, sha) || !strings.Contains(accesstest.File(t, cn.Access, a), "tag=new") {
				t.Error("undone, the undo refused")
			}
		})
	}
}

// tagUndoTaskRel: the task file of tagUndoLandingWiki's task.
var tagUndoTaskRel = layouttest.TasksFile(layouttest.Main, "team")

// tagUndoTaskFile: tagUndoTaskRel's path.
func tagUndoTaskFile(t *testing.T, cn *Content) string {
	t.Helper()
	return filepath.Join(cn.Cfg.Data, filepath.FromSlash(tagUndoTaskRel))
}
