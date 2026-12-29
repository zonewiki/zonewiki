package gitstore

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/storage"
)

// A file changed by hand just before git commit reads it: the save is refused,
// its commit stays. A power cut that takes that commit goes back to the one
// it was made on, whichever of the branch's file and log still names it. The
// start then commits what still lies as the save put it, never the file
// the hand changed.
func TestMadeWithoutCommitLostInACut(t *testing.T) {
	t.Parallel()
	text := putBackPartText
	for _, c := range []struct {
		name   string
		keeps  string // what of .git outlives the cut
		writes []storage.Write
		rel    string // the file the hand changes
		by     string // to this; "": taken away
		lie    map[string]bool
	}{
		{"the log names it", "logs/refs/heads", putBackPartTwo()[:1], "main/a.md", "by hand", nil},
		{"the branch's file names it", "refs/heads", putBackPartTwo()[:1], "main/a.md", "by hand", nil},
		{"one of two edited", "logs/refs/heads", putBackPartTwo(), "main/a.md", "by hand", map[string]bool{"main/n.md": false}},
		{"one of two put back", "refs/heads", putBackPartTwo(), "main/a.md", "# Before\n", map[string]bool{"main/n.md": false}},
		{"one of two taken away", "logs/refs/heads", putBackPartTwo(), "main/n.md", "", map[string]bool{"main/a.md": false}},
		{"a removal put back", "refs/heads", []storage.Write{{Rel: "main/a.md"}, {Rel: "main/n.md", Text: &text}}, "main/a.md", "# Before\n", map[string]bool{"main/n.md": false}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			w, due := newLockWaitWiki(t), false
			w.st.opts.Sync, w.st.opts.KeptUnsynced = true, &due
			w.st.opts.SyncWhole = func() error { return nil }
			if _, err := syncNamesLand(w.st, "# Before\n"); err != nil {
				t.Fatal(err)
			}
			git, disk := filepath.Join(w.st.root, ".git"), filepath.Join(t.TempDir(), "disk")
			if err := os.CopyFS(disk, os.DirFS(git)); err != nil {
				t.Fatal(err)
			}
			on := headID(git)
			_, err := putBackPartLand(w, storage.Landing{Writes: c.writes}, func() {
				file := filepath.Join(w.st.root, filepath.FromSlash(c.rel))
				if c.by != "" {
					w.write(file, c.by, 0o644)
				} else if err := os.Remove(file); err != nil {
					t.Error(err)
				}
			})
			if made := headID(git); !errors.Is(err, errMadeWithout) || made == on {
				t.Fatalf("%v, at %s; want a commit made without the text", err, made)
			}
			branch, _ := filepath.Glob(filepath.Join(git, filepath.FromSlash(c.keeps), "*"))
			if len(branch) != 1 {
				t.Fatalf("branches %q", branch)
			}
			kept := savedNoteBytes(t, branch[0])
			openLineCut(t, w.st, disk)
			if err := os.WriteFile(branch[0], []byte(kept), 0o600); err != nil {
				t.Fatal(err)
			}
			openLineBack(t, w.st, on)
			lines := savedNoteLines(t, w.st)
			if err := LookForMade(w.git, lines); err != nil {
				t.Fatal(err)
			}
			if lie, unseen := LieAsSaved(w.st.root, lines); !maps.Equal(lie, c.lie) || len(unseen) > 0 {
				t.Errorf("a start would commit %v (%v) as saved, want %v", lie, unseen, c.lie)
			}
		})
	}
}
