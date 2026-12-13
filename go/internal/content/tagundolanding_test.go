package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
)

// tagUndoLandingWiki: gitMoveWiki with the pages a and b of the main
// space and a task of alice's showing the tag #old, all committed;
// returns the pages' files.
func tagUndoLandingWiki(t *testing.T) (*Content, string, string) {
	t.Helper()
	cn, _ := gitMoveWiki(t)
	newTestTask(t, cn, "alice", "Do it #old", false, "tags", "old")
	a, b := filepath.Join(cn.Cfg.Data, "a.md"), filepath.Join(cn.Cfg.Data, "b.md")
	putFile(t, cn, "a.md", []byte("# A\n\n[[tasks: tag=old]]\n"))
	putFile(t, cn, "b.md", []byte("# B\n\n[[tasks: tag=old]]\n"))
	if err := cn.GitCommit("alice", "The pages", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	return cn, a, b
}

// A page edited by hand after a tag's rename read it is not written
// over: its write expects the stamp of that read, so the rename is
// refused as the page changed meanwhile, nothing written; the edit
// stays. (The edit is made when the rename commits a's text not yet in
// git, before it writes.)
func TestAHandEditAfterATagRenamesReadIsKept(t *testing.T) {
	t.Parallel()
	cn, a, b := tagUndoLandingWiki(t)
	if err := os.WriteFile(a, []byte("# A, edited\n\n[[tasks: tag=old]]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const hand = "# B by hand\n\n[[tasks: tag=old]]\n"
	moveLandingEditOnCommit(t, cn, b, hand)
	_, err := cn.RenameTagOp(access.AsUser("alice"), "old", "new", false, "")
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "b") {
		t.Errorf("the rename: %v", err)
	}
	if got := fileText(t, b); got != hand {
		t.Errorf("the rename wrote over the hand edit: %q", got)
	}
	if got := fileText(t, a); !strings.Contains(got, "tag=old") {
		t.Errorf("a was renamed, the rename refused: %q", got)
	}
}

// A tag's rename is one landing: the pages and the task files in one
// commit by the user, naming the task it changed in its trailers.
func TestATagRenameIsOneLandingWithItsTasks(t *testing.T) {
	t.Parallel()
	cn, _, _ := tagUndoLandingWiki(t)
	if _, err := cn.RenameTagOp(access.AsUser("alice"), "old", "new", false, ""); err != nil {
		t.Fatal(err)
	}
	got := gitOf(t, cn, "show", "--format=%an|%B", "--name-only", "HEAD")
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
	cn, _, b := tagUndoLandingWiki(t)
	alice := access.AsUser("alice")
	if _, err := cn.RenameTagOp(alice, "old", "new", false, ""); err != nil {
		t.Fatal(err)
	}
	sha := headSHA(t, cn)
	tasks := gitOf(t, cn, "show", "--format=", "--name-only", "HEAD")
	const hand = "# B by hand\n\n[[tasks: tag=new]]\n"
	_, err := cn.UndoChangesOp(alice, []string{sha}, "", func([]string) error {
		return os.WriteFile(b, []byte(hand), 0o644)
	})
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict {
		t.Errorf("the undo: %v", err)
	}
	if got := fileText(t, b); got != hand {
		t.Errorf("the undo wrote over the hand edit: %q", got)
	}
	for _, rel := range strings.Fields(tasks) {
		if strings.HasSuffix(rel, ".json") && strings.Contains(fileText(t, filepath.Join(cn.Cfg.Data, rel)), "\"old\"") {
			t.Errorf("the tasks were put back, the undo refused: %s", rel)
		}
	}
}
