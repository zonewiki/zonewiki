package access

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/taskmodel"
)

// taskMoveToldStart: a start, after which bob, who reads main alone, reads m1
// as want.
func taskMoveToldStart(t *testing.T, ac *Access, when, want string) {
	t.Helper()
	taskMove4g3Start(t, ac)
	if got := taskMoveGoneM1(ac, "bob"); got != want {
		t.Errorf("%s: bob reads m1 as %q, want %q", when, got, want)
	}
}

// Dev closed before any start asked of the move: m1, taken out of dev on
// purpose before that, stays hidden in main; gone by hand it is shown, as one
// dev still has is (TestTaskMoveGoneShowsOnlyWhatIsLost). The next start says
// the same.
func TestTaskMoveToldClosedBeforeAnyStart(t *testing.T) {
	for name, want := range map[string]string{"taken out": "", "gone by hand": taskmodel.SharedOwner().String() + " Moves"} {
		t.Run(name, func(t *testing.T) {
			ac := taskMove4g1Access(t)
			taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
			path := taskMoveSettledFile(ac, "dev", "tasks.json")
			if want == "" {
				mustDo(t, os.WriteFile(path, []byte(`[{"id":"d1","title":"Dev's"}]`+"\n"), 0o644))
				taskMoveGoneCommit(t, ac, "add", "-A")
			} else {
				mustDo(t, os.Remove(path))
			}
			writeSpaceFile(t, ac, "dev", "members = @dev:writes\nended = private\n")
			taskMoveToldStart(t, ac, "closed", want)
			taskMoveToldStart(t, ac, "the next start", want)
		})
	}
}

// Main's copy shown as dev is closed, m1 still in it, stays shown once dev's is
// taken out on purpose: it is the only one, and may be edited since.
func TestTaskMoveToldShownStaysShown(t *testing.T) {
	ac := taskMove4g1Access(t)
	taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
	writeSpaceFile(t, ac, "dev", "members = @dev:writes\nended = private\n")
	want := taskmodel.SharedOwner().String() + " Moves"
	taskMoveToldStart(t, ac, "closed", want)
	mustDo(t, os.WriteFile(taskMoveSettledFile(ac, "dev", "tasks.json"), []byte(`[{"id":"d1","title":"Dev's"}]`+"\n"), 0o644))
	taskMoveGoneCommit(t, ac, "add", "-A")
	taskMoveToldStart(t, ac, "taken out", want)
}

// Dev's file is gone and git can't be asked why: main's copy stays hidden, and
// the first start that can ask settles it, hidden where a commit took the file
// away, else shown.
func TestTaskMoveToldOnceGitAnswers(t *testing.T) {
	for name, want := range map[string]string{"by a commit": "", "by hand": taskmodel.SharedOwner().String() + " Moves"} {
		t.Run(name, func(t *testing.T) {
			ac := taskMove4g1Access(t)
			taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
			mustDo(t, os.Remove(taskMoveSettledFile(ac, "dev", "tasks.json")))
			if want == "" {
				taskMoveGoneCommit(t, ac, "add", "-A")
			}
			config := filepath.Join(ac.Cfg.Data, "dev", ".git", "config")
			kept, err := os.ReadFile(config)
			mustDo(t, err)
			mustDo(t, os.WriteFile(config, []byte("[broken\n"), 0o644))
			taskMoveToldStart(t, ac, "git not asked", "")
			mustDo(t, os.WriteFile(config, kept, 0o644))
			taskMoveToldStart(t, ac, "git asked", want)
			taskMoveToldStart(t, ac, "the next start", want)
		})
	}
}

// Dev's whole folder is away, as a disk not mounted: main's copy stays hidden.
func TestTaskMoveToldFolderAway(t *testing.T) {
	ac := taskMove4g1Access(t)
	taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
	dev, away := filepath.Join(ac.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")
	mustDo(t, os.Rename(dev, away))
	taskMoveToldStart(t, ac, "away", "")
	mustDo(t, os.Rename(away, dev))
	taskMoveToldStart(t, ac, "back", "")
}
