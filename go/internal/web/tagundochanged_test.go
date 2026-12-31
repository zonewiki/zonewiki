package web

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// tagUndoChangedWiki: a wiki with git, users alice and bob, and a task
// of alice's tagged #old.
func tagUndoChangedWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	storetest.GitOn(t, wk.Store)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wikitest.NewTask(ph, t, wk, "alice", "Do it #old", false, "tags", "old")
	})
	return wk
}

// tagUndoChangedFiles: the task files' storage, each task file written
// again by another hand (a newline more or less: the same tasks) right
// after each time it is opened, so every write finds it changed since
// its read.
type tagUndoChangedFiles struct {
	storage.Files
	wk *wiki.Wiki
	t  *testing.T
}

func (f tagUndoChangedFiles) Open(ctx context.Context, rel string) (storage.File, error) {
	file, err := f.Files.Open(ctx, rel)
	if err == nil && strings.HasSuffix(rel, ".json") {
		again, rerr := f.Files.Open(ctx, rel)
		if rerr != nil {
			f.t.Error(rerr)
			return file, err
		}
		b, rerr := io.ReadAll(again)
		again.Close()
		if rerr != nil {
			f.t.Error(rerr)
			return file, err
		}
		text := string(b)
		if s, ok := strings.CutSuffix(text, "\n"); ok {
			text = s
		} else {
			text += "\n"
		}
		wikitest.ByHand(f.t, f.wk, rel, &text)
	}
	return file, err
}

// tagUndoChangeTaskFiles: from now on, wk's task files change after
// each read (tagUndoChangedFiles).
func tagUndoChangeTaskFiles(t *testing.T, wk *wiki.Wiki) {
	files := wk.Access.TaskFiles.Storage
	wikitest.Set(t, &wk.Access.TaskFiles.Storage, func() storage.Files {
		return tagUndoChangedFiles{files(), wk, t}
	})
}

// A browser's tag rename whose task file changes after its read is
// refused as a conflict, back to the dialog with the name typed (before:
// a bare 500, the name lost); nothing is renamed.
func TestATagRenameOverAChangedTaskFileGoesBackToItsDialog(t *testing.T) {
	t.Parallel()
	wk := tagUndoChangedWiki(t)
	tagUndoChangeTaskFiles(t, wk)
	w := postForm(underPagesLock(web(wk), web(wk).renameTagRoute), "alice", "/tasks/rename", "main/p", url.Values{"tag": {"old"}, "new_name": {"new"}})
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/tasks?tag=old&rename_name=new" {
		t.Errorf("the rename: %d %q %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	for _, task := range wikitest.OpenByID(wk, "alice") {
		if task.Title != "Do it #old" {
			t.Errorf("renamed though refused: %q", task.Title)
		}
	}
}

// A browser's undo whose task file changes after its read is refused as
// undo's refusals are (back to Changes, the change named not undone),
// not a bare 500; nothing is undone.
func TestAnUndoOverAChangedTaskFileIsRefused(t *testing.T) {
	t.Parallel()
	wk := tagUndoChangedWiki(t)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Content.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, ""); err != nil {
			t.Fatal(err)
		}
	})
	sha := tagUndoChangedTop(t, wk)
	tagUndoChangeTaskFiles(t, wk)
	w := postForm(underPagesLock(web(wk), web(wk).undoChangesRoute), "alice", "/changes/undo", "main/p", url.Values{"sha": {sha}})
	id, _, _ := strings.Cut(sha, "@")
	if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "undo_refused="+id[:min(12, len(id))]) {
		t.Errorf("the undo: %d %q %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	// Where hand edits are versions of their own (a store other than
	// git's) the last change moved with them: the tasks then say it.
	if got := tagUndoChangedTop(t, wk); got != sha && !suiteOnSQLite {
		t.Errorf("undone though refused: the last change %s", got)
	}
	for _, task := range wikitest.OpenByID(wk, "alice") {
		if !slices.Contains(task.Tags, "new") {
			t.Errorf("undone though refused: %q %v", task.Title, task.Tags)
		}
	}
}

// A browser's undo of a task's change while its lists can't be read answers
// 503, as any write to them does, never that its list is gone nor a bare 500.
// Changes, back from an undo refused before that, says the refusal only its
// landing knew, and without one that nothing was changed, never nothing.
func TestAnUndoWhileTheListsCantBeReadIsUnavailable(t *testing.T) {
	t.Parallel()
	wk := tagUndoChangedWiki(t)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Content.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, ""); err != nil {
			t.Fatal(err)
		}
	})
	sha := tagUndoChangedTop(t, wk)
	suiteByHand(t, wk, wk.Access.TaskFiles.ListsPath(taskmodel.SharedOwner()), "{nonsense")
	w := postForm(underPagesLock(web(wk), web(wk).undoChangesRoute), "alice", "/changes/undo", "main/p", url.Values{"sha": {sha}})
	if w.Code != http.StatusServiceUnavailable || strings.TrimSpace(w.Body.String()) != taskfiles.ErrCorrupt.Error() {
		t.Errorf("the undo: %d %q %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	for code, want := range map[string]string{"changed": landingRefusedSaid("changed"), "": wiki.MsgNothingChanged.With().String()} {
		if got := web(wk).undoRefused(&shared.Req{User: access.AsUser("alice")}, []string{sha}, code); got != "Not undone. "+want {
			t.Errorf("back with %q: %q, want %q", code, got, want)
		}
	}
}

// tagUndoChangedTop: the wiki's last change, as Changes names it (its
// store's key after "@").
func tagUndoChangedTop(t *testing.T, wk *wiki.Wiki) string {
	t.Helper()
	entries, err := wk.Content.WikiChanges(access.AsUser("alice"), wiki.ChangesOf{}, 1)
	if err != nil || len(entries) == 0 {
		t.Fatal(entries, err)
	}
	return entries[0].Sha.String()
}
