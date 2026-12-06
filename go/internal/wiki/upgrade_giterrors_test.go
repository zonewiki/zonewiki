package wiki

import (
	"os"
	"testing"
)

// A last commit git can't read the old folders of isn't one that holds
// none of them: whether the move is in it is asked again, not taken as
// done.
func TestHeadIsMovedStopsAtAGitError(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	format := wk.formatPath()
	if err := os.WriteFile(format, []byte("2\n"), 0o666); err != nil || wk.GitCommit("", "Say format 2", format) != nil {
		t.Fatal("the format's commit")
	}
	m := &spacesMove{Folders: []folderMove{{From: "private/alice", To: "spaces/~/alice"}}}
	if moved, err := wk.headIsMoved(m); err != nil || moved {
		t.Fatalf("with private/alice in the last commit: %v %v", moved, err)
	}
	corruptObject(t, wk, "HEAD:private/alice")
	if moved, err := wk.headIsMoved(m); err == nil || moved {
		t.Errorf("with private/alice unreadable: %v %v", moved, err)
	}
}

// A journal whose move's commit is there isn't dropped as taken back when
// git can't read the last commit's files: the start stops with the error,
// the journal kept.
func TestMoveToSpacesKeepsTheJournalAtAGitError(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	m := beginMove(t, wk)
	for _, step := range wk.spacesSteps(m)[:9] {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	corruptObject(t, wk, "HEAD^{tree}")
	if _, err := wk.dropTakenBack(1); err == nil || !Exists(wk.spacesJournal()) {
		t.Errorf("with the last commit's files unreadable: %v; journal %v", err, Exists(wk.spacesJournal()))
	}
}
