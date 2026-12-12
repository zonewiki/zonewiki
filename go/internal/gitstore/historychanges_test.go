package gitstore

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// Where git's cat-file answers other than one line a version (here none),
// Changes is an error, never "none of them known".
func TestGitstoreChangesOfAShortAnswerFail(t *testing.T) {
	_, h, v := historyLinesRepo(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in cat-file) cat >/dev/null; exit 0;; esac; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	seen := 0
	err = h.Changes(t.Context(), []storage.Version{v}, storage.ChangesAsk{}, func(storage.Change) bool { seen++; return true })
	if err == nil {
		t.Errorf("no error (%d versions handed out)", seen)
	}
}

// Where git's log answers for fewer commits than cat-file resolved (it
// drops the first id of its stdin), or for another in its place,
// Changes is an error, never fewer Changes or another's (as
// Change fails on a short answer).
func TestGitstoreChangesWhoseLogSkipsAnIdFail(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	for name, stdin := range map[string]string{"skips one": "sed 1d", "gives another": "{ sed 1d; echo GRANDPARENT; }"} {
		t.Run(name, func(t *testing.T) {
			dir, h, v := historyLinesRepo(t)
			parent := historyGitRun(t, dir, "x", time.Now(), "rev-parse", string(v)+"^")
			stdin := strings.ReplaceAll(stdin, "GRANDPARENT", historyGitRun(t, dir, "x", time.Now(), "rev-parse", string(v)+"~2"))
			bin := t.TempDir()
			script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in --no-walk=unsorted) " + stdin + " | " + real + " \"$@\"; exit $?;; esac; done\nexec " + real + " \"$@\"\n"
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			var seen []storage.Version
			err = h.Changes(t.Context(), []storage.Version{v, storage.Version(parent)}, storage.ChangesAsk{}, func(c storage.Change) bool { seen = append(seen, c.ID); return true })
			if err == nil {
				t.Errorf("no error; handed out %v of 2", seen)
			}
		})
	}
}
