package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/plaintest"
)

// A user's file of tasks seen that couldn't be read as the wiki's were
// loaded (its folder a file then, or it a link that leads to itself) is
// read again at their next look: not written over while it can't be read,
// and once it can, the looks in it are kept beside the new one.
func TestALookIsNotWrittenOverAFileOfLooksUnread(t *testing.T) {
	for _, what := range []string{"file", "folder"} {
		t.Run(what, func(t *testing.T) {
			tk := testTasks(t, nil)
			reload := func() { tk.seenStore.by = nil } // as at a start
			tk.MarkSeen("alice", &access.Task{ID: "t1"})
			path := tk.SeenPath("alice")
			if what == "folder" {
				path = filepath.Dir(path)
			}
			aside := path + "-aside"
			for _, when := range []string{"broken", "broken again once mended"} { // the same fault, said again
				err := os.Rename(path, aside)
				if what == "folder" {
					err = errors.Join(err, os.WriteFile(path, nil, 0o600))
				} else {
					err = errors.Join(err, os.Symlink(path, path))
				}
				if err != nil {
					t.Fatal(err)
				}
				reload()
				said := plaintest.StderrOf(t, func() {
					for range 3 {
						tk.MarkSeen("alice", &access.Task{ID: "t2"})
					}
				})
				if n := strings.Count(said, "what alice has seen can't be read"); n != 1 {
					t.Errorf("%s: logged %d times, want once:\n%s", when, n, said)
				}
				if _, err := os.ReadFile(tk.SeenPath("alice")); err == nil {
					t.Errorf("%s: written over while it couldn't be read", when)
				}
				if err := errors.Join(os.Remove(path), os.Rename(aside, path)); err != nil {
					t.Fatal(err)
				}
				tk.MarkSeen("alice", &access.Task{ID: "t3"})
			}
			reload()
			for _, id := range []string{"t1", "t3"} {
				if _, ok := tk.seenOf(id)["alice"]; !ok {
					t.Errorf("her look at %s is lost", id)
				}
			}
		})
	}
}
