// LandFiles with FileWrites.Sequence (placelanding.go) in a wiki of one
// store: the landing as without it, Say never asked, no intent made.

package shared

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// One store (OneStore): LandFiles with a Sequence lands what it lands
// without one, byte for byte: the same files written, commit message
// and tree as a twin's with a nil Sequence; Say is never asked, and no
// .zone/sequences folder is made.
func TestLandFilesWithSequenceOneStoreUnchanged(t *testing.T) {
	seq := &store.Sequence{Kind: store.SequenceMove, Say: func(store.SequencePart) string { t.Error("Say asked for one store"); return "x" }}
	land := func(sh *Shared, seq *store.Sequence) []string {
		var written []string
		var err error
		sh.WithPagesLocked(func(ph PagesHeld) {
			written, _, err = sh.LandFiles(ph, access.Asker{}, []FileLand{
				{Path: filepath.Join(sh.Cfg.Data, "a.md"), Text: storeText("# A\n")},
				{Path: filepath.Join(sh.Cfg.Data, "notes", "b.md"), Text: storeText("# B\n")},
			}, FileWrites{Asked: true, Sequence: seq}, store.Landing{User: "alice", Message: "Add a and b"})
		})
		if err != nil {
			t.Fatal(err)
		}
		for i, p := range written {
			written[i], _ = filepath.Rel(sh.Cfg.Data, p)
		}
		return written
	}
	sh, twin := importOpContent(t), importOpContent(t)
	got, want := land(sh, seq), land(twin, nil)
	if !slices.Equal(got, want) {
		t.Errorf("written %v, twin's %v", got, want)
	}
	for _, args := range [][]string{{"log", "-1", "--format=%B"}, {"rev-parse", "HEAD^{tree}"}} {
		if g, w := sh.RunGit(args...).Stdout, twin.RunGit(args...).Stdout; g != w {
			t.Errorf("git %v: %q, twin's %q", args, g, w)
		}
	}
	if _, err := os.Stat(sh.StatePath("sequences")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf(".zone/sequences: %v, want none", err)
	}
}

// A sequence that names no tasks of its own names the tasks a landing's
// task files change in each part that writes one of those files, none
// in a part that writes none; one that names its own, or a landing
// whose tasks change none, keeps its sequence as it is.
func TestSequenceTasksNamedInThePartWritingThem(t *testing.T) {
	tasks := taskfiles.TaskLanding{Writes: []storage.Write{{Rel: "dev/_tasks/open.md"}}, Touched: []string{"t1", "t2"}}
	if sequenceTasks(nil, tasks) != nil {
		t.Error("no sequence became one")
	}
	own := &store.Sequence{Kind: store.SequenceMove, Tasks: func([]string) []string { return []string{"own"} }}
	if got := sequenceTasks(own, tasks); got != own {
		t.Error("a sequence naming its own tasks was changed")
	}
	bare := &store.Sequence{Kind: store.SequenceMove}
	if got := sequenceTasks(bare, taskfiles.TaskLanding{}); got != bare {
		t.Error("a sequence was changed where no task changes")
	}
	got := sequenceTasks(bare, tasks)
	if bare.Tasks != nil {
		t.Error("the sequence handed in was changed")
	}
	if named := got.Tasks([]string{"dev/a.md", "dev/_tasks/open.md"}); !slices.Equal(named, tasks.Touched) {
		t.Errorf("the part writing the task file names %q, want %q", named, tasks.Touched)
	}
	if named := got.Tasks([]string{"main/a.md"}); named != nil {
		t.Errorf("a part writing no task file names %q", named)
	}
}
