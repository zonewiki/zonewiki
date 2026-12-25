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

// historyLinesRepo: a repository whose a.md is written, then moved to
// b.md with a line more (one commit each), a .gitattributes that says
// "*.md -diff" and a diff program in its config, which a count of the
// files' own text doesn't follow; its folder, History and the move.
func historyLinesRepo(t *testing.T) (string, storage.History, storage.Version) {
	t.Helper()
	text := "# A\nsome text that stays the same\nand more of it\nand more\n"
	dir, h := historyMovedRepo(t, "alice", "main/a.md")
	historyGitRun(t, dir, "x", time.Now(), "config", "diff.external", "echo EXTERNAL")
	historyGitWrite(t, dir, ".gitattributes", "*.md -diff\n")
	historyGitWrite(t, dir, "main/a.md", text)
	historyGitRun(t, dir, "alice", time.Now(), "add", "-A")
	historyGitRun(t, dir, "alice", time.Now(), "commit", "-q", "-m", "Change a")
	historyGitRun(t, dir, "alice", time.Now(), "mv", "main/a.md", "main/b.md")
	historyGitWrite(t, dir, "main/b.md", text+"one line more\n")
	historyGitRun(t, dir, "alice", time.Now(), "commit", "-q", "-am", "Move a")
	v, err := h.Head(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return dir, h, v
}

// Log's Lines count a move to or from the asked file as git counts a
// rename (the lines the move changed, not the whole file added), and the
// files' own text whatever a committed .gitattributes, the config's diff
// program or a text conversion .git/info/attributes names says (a count
// of "-diff" was -1, binary).
func TestGitstoreLogCountsAMoveAsARenameOfItsOwnText(t *testing.T) {
	t.Parallel()
	dir, h, moved := historyLinesRepo(t)
	historyLinesCounted(t, h, moved)
	historyGitRun(t, dir, "x", time.Now(), "config", "diff.shout.textconv", "echo CONVERTED; :")
	historyGitWrite(t, dir, ".git/info/attributes", "*.md diff=shout\n")
	historyLinesCounted(t, h, moved)
}

// historyLinesCounted: the counts Log gives of historyLinesRepo's move
// and of the change before it are those of the files' own text.
func historyLinesCounted(t *testing.T, h storage.History, moved storage.Version) {
	t.Helper()
	var got []storage.FileChange
	err := h.Log(t.Context(), storage.LogAsk{Rel: "main/b.md", Max: 1, Files: true, Moves: true, Lines: true}, func(c storage.Change) bool {
		if c.ID == moved {
			got = c.Files
		}
		return false
	})
	if err != nil || len(got) != 1 || got[0].From != "main/a.md" || got[0].Added != 1 || got[0].Deleted != 0 {
		t.Errorf("b.md's move: %+v %v, want from a.md +1 -0", got, err)
	}
	err = h.Log(t.Context(), storage.LogAsk{Rel: "main/a.md", Before: moved, Max: 1, Files: true, Lines: true}, func(c storage.Change) bool {
		got = slices.DeleteFunc(c.Files, func(f storage.FileChange) bool { return f.Rel != "main/a.md" })
		return false
	})
	if err != nil || len(got) != 1 || got[0].Added != 3 || got[0].Deleted != 1 {
		t.Errorf("a.md's change: %+v %v, want +3 -1", got, err)
	}
}

// Where the count of a move fails (git's diff-tree), Log with Lines is an
// error, never the move counted as nothing.
func TestGitstoreLogWhoseMoveCantBeCountedFails(t *testing.T) {
	_, h, _ := historyLinesRepo(t)
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in diff-tree) echo 'fatal: failing on purpose' >&2; exit 128;; esac; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	seen := 0
	err = h.Log(t.Context(), storage.LogAsk{Rel: "main/b.md", Files: true, Moves: true, Lines: true}, func(storage.Change) bool {
		seen++
		return true
	})
	if err == nil {
		t.Errorf("no error (%d versions handed out)", seen)
	}
}

// Log's Lines count only the versions the log hands out: at most its Max
// (owed point 7, L-1: no count of every version back to the first), and
// those of its Author alone (the ids authorsIDs gave).
func TestGitstoreLogCountsLinesOfTheVersionsItHandsOut(t *testing.T) {
	t.Parallel()
	dir, h, _ := historyLinesRepo(t)
	s := h.(*Store)
	revs := []string{"HEAD"}
	var newest string
	if err := h.Log(t.Context(), storage.LogAsk{Rel: "main/a.md", Max: 1}, func(c storage.Change) bool { newest = string(c.ID); return true }); err != nil || newest == "" {
		t.Fatalf("the newest version: %q, %v", newest, err)
	}
	for _, c := range []struct {
		ask  storage.LogAsk
		ids  map[string]bool
		want int
	}{
		{storage.LogAsk{Rel: "main/a.md"}, nil, 3},
		{storage.LogAsk{Rel: "main/a.md", Max: 1}, nil, 1},
		{storage.LogAsk{Rel: "main/a.md", Author: "nobody"}, map[string]bool{}, 0},
		{storage.LogAsk{Rel: "main/a.md", Author: "somebody", Max: 3}, map[string]bool{newest: true}, 1},
	} {
		got, err := s.lineCounts(t.Context(), nil, revs, c.ask, c.ids)
		if err != nil || len(got.ids) != c.want || len(got.lines) != c.want {
			t.Errorf("lineCounts(%+v) in %s: %d versions %v, want %d", c.ask, dir, len(got.ids), err, c.want)
		}
	}
}
