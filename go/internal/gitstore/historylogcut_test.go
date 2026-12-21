package gitstore

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// Where git's log dies within the commit the caller stops at (a broken
// tree mid-diff: the commit's head and some of its files printed, then
// exit 128), Log is an error, never that commit with the files git got
// to; a caller who stops before git's end (git killed) has no error.
func TestGitstoreLogCutShortWithinTheLastCommitFails(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	dir, h := historyMovedRepo(t, "alice", "main/old.md")
	historyGitWrite(t, dir, "main/a.md", "# A\n")
	historyGitWrite(t, dir, "main/secret/b.md", "# B\n")
	historyGitRun(t, dir, "alice", time.Now(), "add", "-A")
	historyGitRun(t, dir, "alice", time.Now(), "commit", "-q", "-m", "Update both")
	ask := storage.LogAsk{In: storage.Whole(), Files: true}
	one := ask
	one.Max = 1
	for name, stop := range map[string]struct {
		ask  storage.LogAsk
		more bool
	}{"Max 1": {one, true}, "see stops": {ask, false}} {
		t.Run(name, func(t *testing.T) {
			bin := t.TempDir()
			out := filepath.Join(bin, "out")
			script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = log ] && {\n" + real + " \"$@\" > " + out + "\n" +
				"off=$(grep -abo 'secret/' " + out + " | head -n1 | cut -d: -f1)\nhead -c $((off-2)) " + out +
				"\necho 'fatal: unable to read tree' >&2\nexit 128\n}; done\nexec " + real + " \"$@\"\n"
			if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
			var got []storage.Change
			err := h.Log(t.Context(), stop.ask, func(c storage.Change) bool { got = append(got, c); return stop.more })
			if err == nil {
				t.Errorf("a log git cut short (exit 128) read as whole: %+v", got)
			}
		})
	}
	// Stopped before git's end: git is killed, no failure.
	var got []storage.Change
	if err := h.Log(t.Context(), ask, func(c storage.Change) bool { got = append(got, c); return false }); err != nil || len(got) != 1 || len(got[0].Files) != 2 {
		t.Errorf("stopped at the newest of two: %+v, %v", got, err)
	}
}

// A log of In(folder) hands git the folder's own files alone (a page's
// log walks only its folder's files, not all below it), a folder's name
// as itself; Under a folder whole; Whole() none.
func TestGitstoreLogPathspecsOfAFolderAreItsOwnFiles(t *testing.T) {
	for _, c := range []struct {
		in   storage.Scope
		want []string
	}{
		{storage.In(""), []string{"--", ":(glob)*"}},
		{storage.In("x/n[1]*?\\"), []string{"--", `:(glob)x/n\[1]\*\?\\/*`}},
		{storage.Under("x").And(storage.In("y")), []string{"--", ":(literal)x", ":(glob)y/*"}},
		{storage.In("y").And(storage.Whole()), nil},
		{storage.In("x\xff"), []string{"--", ":(glob)x\xff/*"}},
	} {
		if got := logPathspecs(c.in); !slices.Equal(got, c.want) {
			t.Errorf("logPathspecs(%+v): %q, want %q", c.in, got, c.want)
		}
	}
}
