package tasks

import (
	"errors"
	"os"
	"testing"
	"zonewiki/internal/access"
)

// One user's looks go, on the disk and in memory, a task's history with
// them, and the counts kept by them hold no longer; a link in the file's
// place goes, not what it leads to; none there is fine, and what can't be
// deleted is an error.
func TestDropSeenFileTakesOneUsersAlone(t *testing.T) {
	tk := testTasks(t, nil)
	task := &access.Task{ID: "t1"}
	tk.MarkSeen("alice", task)
	tk.MarkSeen("alicia", task)
	for range 2 {
		was := tk.seenVersion("alice")
		if err := tk.DropSeenFile("alice"); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Lstat(tk.SeenPath("alice")); !os.IsNotExist(err) {
			t.Errorf("her file: %v", err)
		}
		if tk.seenVersion("alice") == was {
			t.Error("counts kept before still hold")
		}
	}
	seen := tk.seenOf("t1")
	if _, there := seen["alicia"]; !there || len(seen) != 1 {
		t.Errorf("who saw the task: %v", seen)
	}
	tk.MarkSeen("alice", task)
	if at := tk.seenOf("t1")["alice"]; at.Before == nil || at.Before.At != "" {
		t.Errorf("the next user of the name had looked before: %+v", at)
	}
	if err := errors.Join(tk.DropSeenFile("alice"), os.Symlink(tk.SeenPath("alicia"), tk.SeenPath("alice")), tk.DropSeenFile("alice")); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(tk.SeenPath("alice")); !os.IsNotExist(err) {
		t.Errorf("a link: %v", err)
	}
	if _, err := os.Stat(tk.SeenPath("alicia")); err != nil {
		t.Errorf("alicia's: %v", err)
	}
	if err := os.MkdirAll(tk.SeenPath("alice")+"/in", 0o700); err != nil {
		t.Fatal(err)
	}
	for _, user := range []string{"alice", "", "../seen/alicia", ".x"} {
		if err := tk.DropSeenFile(user); err == nil {
			t.Errorf("%q: no error", user)
		}
	}
}
