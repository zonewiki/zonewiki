package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// A start's mend that can't read the task files (the main space's board
// unreadable) leaves a task's files where they are, logged (T9): read as
// "no task", its dialog's record that outlived it would send the main
// space's task's files into alice's own space.
func TestAMendThatCantReadTheTasksLeavesTheirFiles(t *testing.T) {
	storeOnDiskOnly(t, "a task file whose mode keeps it unread, which only a disk has")
	cn := taskMoveWiki(t)
	id := "0a1b2c3d-0000-4000-8000-0000000000d1"
	if !cn.ClaimUnsaved(access.AsUser("alice"), id) {
		t.Fatal("alice doesn't claim the id")
	}
	board := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "board", "tasks.json")
	if err := taskfiles.Write(board, []*access.Task{{ID: id, Title: "Sow", List: "board", CreatedAt: "2026-01-02T10:00:00"}}, false); err != nil {
		t.Fatal(err)
	}
	scan := filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.Uploads(layouttest.TaskFiles(layouttest.Main, id), "scan.png")))
	if err := os.MkdirAll(filepath.Dir(scan), 0o755); err != nil || os.WriteFile(scan, []byte("scan"), 0o644) != nil {
		t.Fatal("can't write the task's file")
	}
	modetest.Unreadable(t, board)
	// The log too: across two stores a mend that did plan the move is
	// refused later, the file left where it was all the same.
	if said := stderrOf(t, cn.MendTaskFiles); !strings.Contains(said, "the task files can't be read") || strings.Contains(said, "can't go to") {
		t.Errorf("the mend said %q, want the task files unread and no move tried", said)
	}
	if !pagefiles.Exists(scan) {
		t.Error("the task's file left the main space's folder while its task couldn't be read")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(layouttest.TaskFiles(layouttest.Own("alice"), id)))) {
		t.Error("the main space's task's files went into alice's own space")
	}
}
