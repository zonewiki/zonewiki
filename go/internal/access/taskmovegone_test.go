package access

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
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
			writeSpaceFile(t, ac, "dev", "members = @dev:writes\nended = yes\n")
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
// file is rewritten, and one of the new copies lost: bob, who reads neither
// space, reads that task in main again and not the other, which its space
// still has; alice reads the other once, there, also after a write of main.
func TestTaskMoveGoneShowsOnlyWhatIsLost(t *testing.T) {
	for _, lost := range []string{"dev gone", "dev closed", "ops closed"} {
		t.Run(lost, func(t *testing.T) {
			ac := taskMove4g1Access(t)
			withGroups(t, ac, nil, "alice:dev,ops", "bob")
			ac.SplitStores([]storage.StoreKey{"main", "dev", "ops"})
			storetest.GitOn(t, ac.Store)
			shared, dev, ops := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("ops")
			write := func(m1, m2 Owner) error {
				lockRead(ac.TaskFiles, "alice")
				defer ac.TaskFiles.Unlock()
				return ac.TaskFiles.WriteOpenLocked(AsUser("alice"), []*Task{
					{ID: "s1", Title: "Stays", Owner: shared}, {ID: "m1", Title: "One", Owner: m1}, {ID: "m2", Title: "Two", Owner: m2},
				}, "Move tasks")
			}
			mustDo(t, write(shared, shared))
			taskMoveGone(t, ac, 2, func() error { return write(dev, ops) })
			switch lost {
			case "dev gone":
				mustDo(t, os.Remove(filepath.Join(ac.Cfg.Data, "dev", "_tasks", "tasks.json")))
			case "dev closed", "ops closed":
				space := strings.TrimSuffix(lost, " closed")
				writeSpaceFile(t, ac, space, "members = @"+space+":writes\nended = yes\n")
			}
			taskMove4g3Start(t, ac)
			check := func(when, s1 string) {
				t.Helper()
				bob := []string{"m1 " + shared.String() + " One", "s1 " + shared.String() + " " + s1}
				alice := []string{bob[0], "m2 " + ops.String() + " Two", bob[1]}
				if lost == "ops closed" {
					bob[0] = "m2 " + shared.String() + " Two"
					alice = []string{"m1 " + dev.String() + " One", bob[0], bob[1]}
				}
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
		})
	}
}

// taskMoveGoneSub: from in the file path made to, by hand.
func taskMoveGoneSub(t *testing.T, path, from, to string) {
	t.Helper()
	b, err := os.ReadFile(path)
	mustDo(t, err)
	now := strings.Replace(string(b), from, to, 1)
	if now == string(b) {
		t.Fatalf("%q not in %s", from, b)
	}
	mustDo(t, os.WriteFile(path, []byte(now), 0o644))
}

// taskMoveGoneM1: the copies of m1 who reads, as "owner title".
func taskMoveGoneM1(ac *Access, who string) string {
	var out []string
	for _, x := range taskMoveStoppedReads(ac, who) {
		if rest, ok := strings.CutPrefix(x, "m1 "); ok {
			out = append(out, rest)
		}
	}
	return strings.Join(out, ", ")
}

// m1's move to dev stopped after dev's part, and dev's history no longer
// has that part, or its file is gone, while dev still holds m1, in the same
// file, another or a closed one, or may, in one that can't be read: bob, who
// reads main alone, never reads m1, alice at most dev's; the record stays.
func TestTaskMoveGoneHiddenWhereTheNewSpaceHoldsIt(t *testing.T) {
	for name, c := range map[string]struct {
		hand  func(t *testing.T, ac *Access, path string)
		alice string // what of m1 she reads in dev
	}{
		"squashed": {func(t *testing.T, ac *Access, path string) {
			taskMoveGoneSub(t, path, "Moves", "Secret now")
			taskMoveGoneCommit(t, ac, "add", "-A")
			taskMoveGoneCommit(t, ac, "checkout", "-q", "--orphan", "fresh")
		}, "Secret now"},
		"in another file": {func(t *testing.T, _ *Access, path string) {
			list := filepath.Join(filepath.Dir(path), "lists", "plans")
			mustDo(t, os.MkdirAll(list, 0o755))
			mustDo(t, os.Rename(path, filepath.Join(list, "tasks.json")))
		}, "Moves"},
		"closed there": {func(t *testing.T, _ *Access, path string) {
			mustDo(t, os.Remove(path))
			mustDo(t, os.WriteFile(filepath.Join(filepath.Dir(path), "closed.json"), []byte(`[{"id":"m1","title":"Moves","closed_at":"2026-12-20T10:00:00"}]`+"\n"), 0o644))
		}, ""},
		"unreadable": {func(t *testing.T, _ *Access, path string) {
			mustDo(t, os.Remove(path))
			mustDo(t, os.WriteFile(filepath.Join(filepath.Dir(path), "closed.json"), []byte("not a task list"), 0o644))
		}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			ac := taskMove4g1Access(t)
			taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
			c.hand(t, ac, filepath.Join(ac.Cfg.Data, "dev", "_tasks", "tasks.json"))
			want := ""
			if c.alice != "" {
				want = taskmodel.SpaceOwner("dev").String() + " " + c.alice
			}
			taskMove4g3Start(t, ac)
			if bob, alice := taskMoveGoneM1(ac, "bob"), taskMoveGoneM1(ac, "alice"); bob != "" || alice != want {
				t.Errorf("bob reads m1 as %q, alice as %q; want none and %q", bob, alice, want)
			}
			if n := len(taskMove4g1Intents(t, ac)); n != 1 {
				t.Errorf("%d records, want the move's", n)
			}
		})
	}
}

// m1 back in dev by hand after a start showed main's again, then moved back
// to main while dev's file can't be written: that move stops, and both copies
// are read by who sees both spaces, main's by bob, which the old move doesn't
// hide, not after the next start either.
func TestTaskMoveGoneMovedBack(t *testing.T) {
	ac := taskMove4g1Access(t)
	taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
	path := filepath.Join(ac.Cfg.Data, "dev", "_tasks", "tasks.json")
	b, err := os.ReadFile(path)
	mustDo(t, err)
	mustDo(t, os.Remove(path))
	taskMove4g3Start(t, ac)
	mustDo(t, os.WriteFile(path, b, 0o644))
	ac.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return os.Chmod(filepath.Dir(path), 0o555)
		}
		return nil
	}
	err = taskMove4g1Write(ac, taskmodel.SharedOwner(), "Back")
	ac.Steps = nil
	mustDo(t, os.Chmod(filepath.Dir(path), 0o755))
	if !errors.Is(err, taskfiles.ErrInBoth) {
		t.Errorf("moved back: %v, want %v", err, taskfiles.ErrInBoth)
	}
	main := taskmodel.SharedOwner().String() + " Back"
	for _, when := range []string{"moved back", "the next start"} {
		for who, want := range map[string]string{"alice": main + ", " + taskmodel.SpaceOwner("dev").String() + " Moves", "bob": main} {
			if got := taskMoveGoneM1(ac, who); got != want {
				t.Errorf("%s: %s reads m1 as %q, want %q", when, who, got, want)
			}
		}
		taskMove4g3Start(t, ac)
	}
}

// A move whose part in main is left, or would be, as main's file was edited
// by hand, and then dev is closed, or its copy goes. Closed, bob reads m1 in
// main again at the next start, a write there keeps it, and the record stays.
// Gone, a start had found it there, so main's stays hidden, and the write that
// drops it closes the record, before the next start or after.
func TestTaskMoveGoneAfterItsPartWasLeft(t *testing.T) {
	for _, name := range []string{"gone", "closed", "closed and edited at once", "gone, written first"} {
		t.Run(name, func(t *testing.T) {
			ac := taskMove4g1Access(t)
			taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
			taskMoveGoneSub(t, filepath.Join(ac.Cfg.Data, "main", "_tasks", "tasks.json"), "Stays", "Stays by hand")
			if name != "closed and edited at once" {
				taskMove4g3Start(t, ac)
				if got := taskMoveGoneM1(ac, "bob"); got != "" {
					t.Errorf("left, dev's copy there: bob reads m1 as %q", got)
				}
			}
			if strings.HasPrefix(name, "gone") {
				mustDo(t, os.Remove(filepath.Join(ac.Cfg.Data, "dev", "_tasks", "tasks.json")))
			} else {
				writeSpaceFile(t, ac, "dev", "members = @dev:writes\nended = yes\n")
			}
			want, records := taskmodel.SharedOwner().String()+" Moves", 1
			if strings.HasPrefix(name, "gone") {
				want, records = "", 0
			}
			if name != "gone, written first" {
				taskMove4g3Start(t, ac)
			}
			taskMove4g3Edit(t, ac, "Stays, retitled")
			taskMove4g3Start(t, ac)
			if got := taskMoveGoneM1(ac, "bob"); got != want {
				t.Errorf("bob reads m1 as %q, want %q", got, want)
			}
			if n := len(taskMove4g1Intents(t, ac)); n != records {
				t.Errorf("%d records, want %d", n, records)
			}
		})
	}
}

// A task's move whose old file is rewritten already, uncommitted, kept open by
// one start that couldn't ask the old space's history, the new space's history
// then without the move: the next start closes it only where the new file holds
// the task then, whatever the start before found there. Else the record, which
// has the task's text, stays.
func TestTaskMoveGoneInPlaceClosesOnlyWhereTheTaskIs(t *testing.T) {
	for name, c := range map[string]struct {
		text  string // the new file as the second start finds it
		state string // main's part after it; "": the move is closed
	}{
		"there, edited": {`[{"id":"m1","title":"Moves, edited"}]` + "\n", ""},
		"an older copy": {`[{"id":"d1","title":"Dev's"}]` + "\n", "left"},
		"empty":         {"", "pending"},
		"no task list":  {"not a task list", "pending"},
	} {
		t.Run(name, func(t *testing.T) {
			ac := taskMove4g1Access(t)
			taskMoveGone(t, ac, 1, func() error { return taskMove4g1Write(ac, taskmodel.SpaceOwner("dev"), "Moves") })
			record := filepath.Join(ac.StatePath("sequences"), taskMove4g1Intents(t, ac)[0].Name())
			b, err := os.ReadFile(filepath.Join(record, "part-2.json"))
			mustDo(t, err)
			var part struct{ Writes []struct{ Rel, Text string } }
			mustDo(t, json.Unmarshal(b, &part))
			for _, w := range part.Writes {
				mustDo(t, os.WriteFile(filepath.Join(ac.Cfg.Data, filepath.FromSlash(w.Rel)), []byte(w.Text), 0o644))
			}
			branch := filepath.Join(ac.Cfg.Data, "main", ".git", filepath.FromSlash(taskMove4g1Git(t, ac, "main", "symbolic-ref", "HEAD")))
			was, err := os.ReadFile(branch)
			mustDo(t, err)
			mustDo(t, os.WriteFile(branch, []byte(strings.Repeat("ab", 20)+"\n"), 0o644)) // a commit that isn't there
			taskMove4g3Start(t, ac)
			b, err = os.ReadFile(filepath.Join(record, "intent.json"))
			if err != nil || !strings.Contains(string(b), `"copies"`) {
				t.Fatalf("the first start: %v, the record %s; want it open, the new copy noted", err, b)
			}
			mustDo(t, os.WriteFile(branch, was, 0o644))
			taskMove4g1Git(t, ac, "dev", "reset", "-q", "--hard", "HEAD~1")
			path := filepath.Join(ac.Cfg.Data, "dev", "_tasks", "tasks.json")
			mustDo(t, os.MkdirAll(filepath.Dir(path), 0o755))
			mustDo(t, os.WriteFile(path, []byte(c.text), 0o644))
			taskMove4g3Start(t, ac)
			open, err := ac.OpenSequences()
			mustDo(t, err)
			state := ""
			if len(open) > 0 {
				state = open[0].Parts[1].State
			}
			if state != c.state {
				t.Errorf("main's part %q, want %q; open %+v", state, c.state, open)
			}
		})
	}
}
