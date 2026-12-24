package access

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// taskMoveGone: tasks written by write (a move) and killed once its first n
// parts are noted landed.
func taskMoveGone(t *testing.T, ac *Access, n int, write func() error) {
	t.Helper()
	ac.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			if n--; n == 0 {
				return errors.New("killed")
			}
		}
		return nil
	}
	if err := write(); err == nil {
		t.Fatal("the stopped move answers no error")
	}
	ac.Steps = nil
}

// m1's move to dev stopped after dev's part, then dev's copy gone in some
// way: before the start m1 is hidden; after it alice and bob read it in
// main, once, and a write of another task there keeps it, as do the starts
// after, with the one record. Taken away in dev by a commit it stays gone.
func TestTaskMoveGoneShowsTheOldCopyAgain(t *testing.T) {
	const devFile = "dev/_tasks/tasks.json"
	for name, c := range map[string]struct {
		hand func(t *testing.T, ac *Access, path string)
		gone bool // on purpose
	}{
		"by hand":     {func(t *testing.T, _ *Access, path string) { mustDo(t, os.Remove(path)) }, false},
		"by a commit": {func(t *testing.T, ac *Access, _ string) { taskMoveGoneCommit(t, ac, "rm", "-q", "_tasks/tasks.json") }, true},
		"history back": {func(t *testing.T, ac *Access, _ string) {
			taskMove4g1Git(t, ac, "dev", "reset", "-q", "--hard", "HEAD~1")
		}, false},
		"history back with others": {func(t *testing.T, ac *Access, path string) {
			taskMove4g1Git(t, ac, "dev", "reset", "-q", "--hard", "HEAD~1")
			mustDo(t, os.MkdirAll(filepath.Dir(path), 0o755))
			mustDo(t, os.WriteFile(path, []byte(`[{"id":"d1","title":"Dev's"}]`+"\n"), 0o644))
			taskMoveGoneCommit(t, ac, "add", "-A")
		}, false},
		"space closed": {func(t *testing.T, ac *Access, _ string) {
			writeSpaceFile(t, ac, "dev", "members = @dev:writes\nended = private\n")
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			ac := taskMove4g1Access(t)
			taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
			c.hand(t, ac, filepath.Join(ac.Cfg.Data, filepath.FromSlash(devFile)))
			main := "m1 " + taskmodel.SharedOwner().String() + " Moves"
			check := func(when string, shown bool) {
				t.Helper()
				for _, who := range []string{"alice", "bob"} {
					got := slices.DeleteFunc(taskMoveStoppedReads(ac, who), func(s string) bool { return !strings.HasPrefix(s, "m1 ") })
					if shown != slices.Equal(got, []string{main}) || !shown && who == "bob" && len(got) > 0 {
						t.Errorf("%s: %s reads %q; want main's m1 %t", when, who, got, shown)
					}
				}
				if n := len(taskMove4g1Intents(t, ac)); n != 1 && shown || n != 0 && c.gone && when != "before the start" {
					t.Errorf("%s: %d records", when, n)
				}
			}
			check("before the start", false)
			taskMove4g3Start(t, ac)
			check("after the start", !c.gone)
			taskMove4g3Edit(t, ac, "Stays, retitled")
			check("after a write of s1", !c.gone)
			taskMove4g3Start(t, ac)
			check("after the next start", !c.gone)
			if got, want := taskMove4g1Ids(t, ac, "main/_tasks/tasks.json"), map[bool]string{true: "s1", false: "s1 m1"}[c.gone]; got != want {
				t.Errorf("main's file holds %q, want %q", got, want)
			}
		})
	}
}

// taskMoveGoneCommit: git's args run in dev, then a commit there.
func taskMoveGoneCommit(t *testing.T, ac *Access, args ...string) {
	t.Helper()
	taskMove4g1Git(t, ac, "dev", args...)
	taskMove4g1Git(t, ac, "dev", "-c", "user.name=alice", "-c", "user.email=alice@zone", "commit", "-q", "-m", "By hand")
}

// Two tasks moved at once, m1 to dev and m2 to ops, stopped before main's
// file is rewritten, and dev's file gone: bob, who reads neither space,
// reads m1 in main again and not m2, which ops still has; alice reads m2
// once, in ops, also after a write of main.
func TestTaskMoveGoneShowsOnlyWhatIsLost(t *testing.T) {
	ac := taskMove4g1Access(t)
	withGroups(t, ac, nil, "alice:dev,ops", "bob")
	ac.SplitStores([]storage.StoreKey{"main", "dev", "ops"})
	mustDo(t, os.MkdirAll(filepath.Join(ac.Cfg.Data, "ops"), 0o755))
	mustDo(t, ac.GitSetup())
	shared, dev, ops := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("ops")
	write := func(m1, m2 Owner) error {
		ac.TaskFiles.Lock()
		defer ac.TaskFiles.Unlock()
		return ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
			{ID: "s1", Title: "Stays", Owner: shared}, {ID: "m1", Title: "One", Owner: m1}, {ID: "m2", Title: "Two", Owner: m2},
		}, "Move tasks")
	}
	mustDo(t, write(shared, shared))
	taskMoveGone(t, ac, 2, func() error { return write(dev, ops) })
	mustDo(t, os.Remove(filepath.Join(ac.Cfg.Data, "dev", "_tasks", "tasks.json")))
	taskMove4g3Start(t, ac)
	check := func(when, s1 string) {
		t.Helper()
		bob := []string{"m1 " + shared.String() + " One", "s1 " + shared.String() + " " + s1}
		alice := []string{bob[0], "m2 " + ops.String() + " Two", bob[1]}
		if got := taskMoveStoppedReads(ac, "bob"); !slices.Equal(got, bob) {
			t.Errorf("%s: bob reads %q, want %q", when, got, bob)
		}
		if got := taskMoveStoppedReads(ac, "alice"); !slices.Equal(got, alice) {
			t.Errorf("%s: alice reads %q, want %q", when, got, alice)
		}
	}
	check("after the start", "Stays")
	taskMove4g3Edit(t, ac, "Stays, retitled")
	check("after a write of s1", "Stays, retitled")
}
