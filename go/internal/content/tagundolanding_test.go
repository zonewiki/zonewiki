package content

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// tagUndoLandingWiki: gitMoveWiki with the pages a and b of the main
// space and a task of alice's showing the tag #old, all committed;
// returns the pages' files.
func tagUndoLandingWiki(t *testing.T) (*Content, string, string) {
	t.Helper()
	cn := importOpContent(t)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		newTestTask(t, ph, cn, "alice", "Do it #old", false, "tags", "old")
	})
	accesstest.Land(t, cn.Access, "alice", "The pages", map[string]*string{
		"main/a.md": plaintest.TextPtr("# A\n\n[[tasks: tag=old]]\n"),
		"main/b.md": plaintest.TextPtr("# B\n\n[[tasks: tag=old]]\n"),
	})
	return cn, filepath.Join(cn.Cfg.Data, "main", "a.md"), filepath.Join(cn.Cfg.Data, "main", "b.md")
}

// A page edited by hand after a tag's rename read it is not written
// over: its write expects the stamp of that read, so the rename is
// refused as the page changed meanwhile, nothing written; the edit
// stays. (The edit is made when the rename commits a's text not yet in
// git, before it writes.)
func TestAHandEditAfterATagRenamesReadIsKept(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a's text on disk not yet in git, and a hand edit on disk while git commits it")
	cn, a, b := tagUndoLandingWiki(t)
	if err := os.WriteFile(a, []byte("# A, edited\n\n[[tasks: tag=old]]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const hand = "# B by hand\n\n[[tasks: tag=old]]\n"
	accesstest.EditOnNextCommit(t, cn.Access, b, hand)
	ph := sharedtest.HoldPages(t, cn)
	_, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, "")
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "b") {
		t.Errorf("the rename: %v", err)
	}
	if got := plaintest.FileText(t, b); got != hand {
		t.Errorf("the rename wrote over the hand edit: %q", got)
	}
	if got := plaintest.FileText(t, a); !strings.Contains(got, "tag=old") {
		t.Errorf("a was renamed, the rename refused: %q", got)
	}
}

// A tag's rename is one landing: the pages and the task files in one
// commit by the user, naming the task it changed in its trailers.
func TestATagRenameIsOneLandingWithItsTasks(t *testing.T) {
	t.Parallel()
	cn, _, _ := tagUndoLandingWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.RenameTagOp(ph, access.AsUser("alice"), "old", "new", false, ""); err != nil {
		t.Fatal(err)
	}
	c, err := cn.r5History().Change(context.Background(), storage.Version(accesstest.Head(t, cn.Access)))
	if err != nil {
		t.Fatal(err)
	}
	got := c.Author + "|" + c.Message
	for _, f := range c.Files {
		got += "\n" + f.Rel
	}
	for _, want := range []string{"alice|", "a.md", "b.md", "tasks.json", "Task: "} {
		if !strings.Contains(got, want) {
			t.Errorf("the commit lacks %q:\n%s", want, got)
		}
	}
}

// An undo with tasks writes nothing outside its landing: a page edited
// by hand after the undo read it is not written over (refused as
// changed since, the tasks not put back either).
func TestAnUndoWithTasksKeepsAHandEditAfterItsRead(t *testing.T) {
	t.Parallel()
	cn, _, _ := tagUndoLandingWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	if _, err := cn.RenameTagOp(ph, alice, "old", "new", false, ""); err != nil {
		t.Fatal(err)
	}
	sha := accesstest.Head(t, cn.Access)
	c, err := cn.r5History().Change(context.Background(), storage.Version(sha))
	if err != nil {
		t.Fatal(err)
	}
	const hand = "# B by hand\n\n[[tasks: tag=new]]\n"
	_, err = cn.UndoChangesOp(ph, alice, versionAtMain(t, cn, sha), "", func([]string) error {
		accesstest.ByHand(t, cn.Access, "main/b.md", plaintest.TextPtr(hand))
		return nil
	})
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict {
		t.Errorf("the undo: %v", err)
	}
	if got, _ := accesstest.Read(cn.Access, "main/b.md"); got != hand {
		t.Errorf("the undo wrote over the hand edit: %q", got)
	}
	for _, f := range c.Files {
		if text, _ := accesstest.Read(cn.Access, f.Rel); strings.HasSuffix(f.Rel, ".json") && strings.Contains(text, "\"old\"") {
			t.Errorf("the tasks were put back, the undo refused: %s", f.Rel)
		}
	}
}
