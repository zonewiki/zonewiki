package shared

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// taskSwap4g1Shared: a wiki on two roots, the stores main and dev, each
// its own repository; alice in the group dev; the shared task m1 and
// dev's d1 written, each with an upload in its task's folder, committed.
// Skipped without git, or where the wiki is kept in another store.
func taskSwap4g1Shared(t *testing.T) *Shared {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || storetest.KeptWhole() {
		t.Skip("no git, or the wiki kept in another store")
	}
	sh := spacedCallersShared(t, "main/_tasks/files/m1/_assets/a.png", "dev/_tasks/files/d1/_assets/b.png")
	accesstest.Groups(t, sh.Access, nil, "alice:dev")
	storetest.GitOn(t, sh.Store)
	sh.HistoryKeys()
	sh.TaskFiles.CatchUp = nil // nothing left uncommitted to catch up
	if err := taskSwap4g1Write(sh, taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")); err != nil {
		t.Fatal(err)
	}
	return sh
}

// taskSwap4g1Write: m1 written as m's, d1 as d's, by alice.
func taskSwap4g1Write(sh *Shared, m, d taskmodel.Owner, more ...*access.Task) error {
	lockRead(sh.TaskFiles, "alice")
	defer sh.TaskFiles.Unlock()
	return sh.TaskFiles.WriteOpenLocked(access.AsUser("alice"), append([]*access.Task{{ID: "m1", Title: "M", Owner: m}, {ID: "d1", Title: "D", Owner: d}}, more...), "Move tasks to another space")
}

// taskSwap4g1State: each store's head and status, and every file below
// the wiki's folder but the repositories' own, with its bytes.
func taskSwap4g1State(t *testing.T, sh *Shared) string {
	t.Helper()
	var b strings.Builder
	for _, key := range []string{"main", "dev"} {
		out, err := exec.Command("git", "-C", filepath.Join(sh.Cfg.Data, key), "log", "--format=%H", "-1").Output()
		if err != nil {
			t.Fatal(err)
		}
		st, _ := exec.Command("git", "-C", filepath.Join(sh.Cfg.Data, key), "status", "--porcelain").Output()
		b.WriteString(key + " " + string(out) + string(st))
		err = filepath.WalkDir(filepath.Join(sh.Cfg.Data, key), func(path string, e os.DirEntry, err error) error {
			switch {
			case err != nil:
				return err
			case e.IsDir() && e.Name() == ".git":
				return filepath.SkipDir
			case !e.IsDir():
				text, err := os.ReadFile(path)
				b.WriteString(path + "=" + string(text) + "\n")
				return err
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

// A swap of two tasks across stores, each carrying an upload, is made; and
// wherever it is killed or stops, each task is in one of the two places at
// least, its upload with its bytes beside it, also after two starts.
func TestTaskCarryingUploadsSwap(t *testing.T) {
	shared, dev := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	hit := func(sh *Shared, at store.Step, n int, fail error) *int {
		seen := new(int)
		sh.Steps = func(step store.Step, _ store.Landing) error {
			if step == at {
				if *seen++; *seen == n {
					return fail
				}
			}
			return nil
		}
		return seen
	}
	parts := new(int) // how many a whole swap lands in
	for _, c := range []struct {
		at   store.Step
		fail error
		says error // the answer's; nil: any error
	}{
		{"", nil, nil}, // whole
		{store.StepPart, errors.New("killed"), nil},
		{store.StepLand, errors.New("no space left on device"), taskfiles.ErrInBoth},
		{store.StepCommit, fmt.Errorf("%w: denied", storage.ErrNotCommitted), nil},
	} {
		for n := 1; n <= max(*parts, 1); n++ {
			sh := taskSwap4g1Shared(t)
			seen := new(int)
			if c.at == "" {
				parts = hit(sh, store.StepPart, 0, nil)
			} else {
				seen = hit(sh, c.at, n, c.fail)
			}
			err := taskSwap4g1Write(sh, dev, shared)
			sh.Steps = nil
			if c.at != "" && *seen >= n && (err == nil || c.says != nil && !errors.Is(err, c.says)) || *seen < n && err != nil {
				t.Errorf("%s %d: answered %v", c.at, n, err)
			}
			for _, when := range []string{"answered", "after a start", "after a second start"} {
				taskSwap4g1Kept(t, sh, fmt.Sprintf("%s %d, %s", c.at, n, when), c.at == "")
				taskSwap4g1Start(t, sh)
			}
			if c.at == "" {
				break
			}
		}
	}
	if *parts < 4 {
		t.Errorf("the swap landed in %d parts, want each store to gain and to lose", *parts)
	}
}

// taskSwap4g1Kept: m1 and d1 are each in main's file or dev's with their
// upload beside them there; swapped: in the new place alone.
func taskSwap4g1Kept(t *testing.T, sh *Shared, when string, swapped bool) {
	t.Helper()
	for _, x := range []struct{ id, upload, to string }{{"m1", "a.png", "dev"}, {"d1", "b.png", "main"}} {
		var in []string
		for _, key := range []string{"main", "dev"} {
			tasks, _ := os.ReadFile(filepath.Join(sh.Cfg.Data, key, "_tasks", "tasks.json"))
			b, err := os.ReadFile(filepath.Join(sh.Cfg.Data, key, "_tasks", "files", x.id, "_assets", x.upload))
			has, file := strings.Contains(string(tasks), `"`+x.id+`"`), err == nil && string(b) == "bytes"
			if has && file || swapped && (has || file) {
				in = append(in, key)
			}
		}
		if len(in) == 0 || swapped && !slices.Equal(in, []string{x.to}) {
			t.Errorf("%s: %s with its upload is in %q", when, x.id, in)
		}
	}
}

// taskSwap4g1Killed: m1 moved to dev, killed after dev's part.
func taskSwap4g1Killed(t *testing.T, sh *Shared) {
	t.Helper()
	killed := errors.New("killed")
	sh.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return killed
		}
		return nil
	}
	if err := taskSwap4g1Write(sh, taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("dev")); !errors.Is(err, killed) {
		t.Fatalf("the move answers %v, want it stopped after its first part", err)
	}
	sh.Steps = nil
}

// taskSwap4g1Start: what a start does with .zone/sequences.
func taskSwap4g1Start(t *testing.T, sh *Shared) {
	t.Helper()
	if err := sh.DropSequences(); err != nil {
		t.Fatal(err)
	}
}

// A task that carries an upload, moved from main to dev and killed after dev's
// part, which comes first: m1 and its upload are in both places, and stay in
// main whatever a start finds in dev, also where dev is put back as it was
// before the move (its repository reset, as from a backup).
func TestTaskCarryingUploadsKilledKeepsTheOldCopy(t *testing.T) {
	for _, back := range []bool{false, true} {
		sh := taskSwap4g1Shared(t)
		taskSwap4g1Killed(t, sh)
		if back {
			if out, err := exec.Command("git", "-C", filepath.Join(sh.Cfg.Data, "dev"), "reset", "-q", "--hard", "HEAD~1").CombinedOutput(); err != nil {
				t.Fatalf("git reset: %v %s", err, out)
			}
		}
		for _, when := range []string{"killed", "after the start"} {
			for key, there := range map[string]bool{"main": true, "dev": !back} {
				tasks, _ := os.ReadFile(filepath.Join(sh.Cfg.Data, key, "_tasks/tasks.json"))
				b, err := os.ReadFile(filepath.Join(sh.Cfg.Data, key, "_tasks/files/m1/_assets/a.png"))
				if strings.Contains(string(tasks), `"m1"`) != there || (err == nil && string(b) == "bytes") != there {
					t.Errorf("dev put back %v, %s: %s holds the tasks %s and the upload %q (%v), want m1 and it there: %v", back, when, key, tasks, b, err, there)
				}
				if st, err := exec.Command("git", "-C", filepath.Join(sh.Cfg.Data, key), "status", "--porcelain").Output(); err != nil || len(st) > 0 {
					t.Errorf("dev put back %v, %s: %s not clean: %q, %v", back, when, key, st, err)
				}
			}
			taskSwap4g1Start(t, sh)
		}
	}
}

// taskCarry4g3Unwritable: the folder rel of the wiki made unwritable
// until the test ends.
func taskCarry4g3Unwritable(t *testing.T, sh *Shared, rel string) {
	t.Helper()
	dir := filepath.Join(sh.Cfg.Data, filepath.FromSlash(rel))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
}

// A task carrying an upload moved across stores where a folder can't be
// written in is refused whole, nothing written in either store, no intent
// left, m1 still the shared one: found before anything is written, whether
// the folder is of the space it enters or of the one it leaves, whose
// readers would keep it; or, locked only as the move lands, where the copy
// fails, which is in the first part with the task's gain, so no task lands
// without its files.
func TestTaskCarryingUploadsFolderNotWritableRefused(t *testing.T) {
	for _, c := range []struct {
		folder string
		late   bool // locked once all is checked
	}{{"dev/_tasks/files", false}, {"main/_tasks", false}, {"main/_tasks/files/m1/_assets", false}, {"dev/_tasks/files", true}} {
		sh := taskSwap4g1Shared(t)
		before := taskSwap4g1State(t, sh)
		if c.late {
			sh.Steps = func(step store.Step, _ store.Landing) error {
				if step == store.StepIntent {
					taskCarry4g3Unwritable(t, sh, c.folder)
				}
				return nil
			}
		} else {
			taskCarry4g3Unwritable(t, sh, c.folder)
		}
		err := taskSwap4g1Write(sh, taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("dev"))
		if err == nil || errors.Is(err, store.FolderError{}) == c.late || errors.Is(err, taskfiles.ErrInBoth) {
			t.Errorf("%+v: the move answers %v, want it refused", c, err)
		}
		if now := taskSwap4g1State(t, sh); now != before {
			t.Errorf("%+v: written:\n%s\nwas:\n%s", c, now, before)
		}
		if got := sh.TaskFiles.Find("m1"); got == nil || got.Owner != taskmodel.SharedOwner() {
			t.Errorf("%+v: m1 is %+v after the refusal", c, got)
		}
		if es, err := os.ReadDir(sh.StatePath("sequences")); err == nil && len(es) > 0 {
			t.Errorf("%+v: intents left after the refusal: %v", c, es)
		}
	}
}

// A task carrying an upload moved across stores whose old upload can't
// be removed (main's folder of m1's files unwritable once dev's part
// landed) isn't saved: the task and its upload stay in main as in dev, also
// after a start, and no intent.
func TestTaskCarryingUploadsRemovalFailsKeepsBoth(t *testing.T) {
	sh := taskSwap4g1Shared(t)
	sh.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			taskCarry4g3Unwritable(t, sh, "main/_tasks/files/m1/_assets")
		}
		return nil
	}
	err := taskSwap4g1Write(sh, taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("dev"))
	sh.Steps = nil
	if err := os.Chmod(filepath.Join(sh.Cfg.Data, "main/_tasks/files/m1/_assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(err, taskfiles.ErrInBoth) {
		t.Errorf("the move answers %v, want %v", err, taskfiles.ErrInBoth)
	}
	for _, when := range []string{"answered", "after the start"} {
		for _, key := range []string{"main", "dev"} {
			if _, err := os.Stat(filepath.Join(sh.Cfg.Data, key, "_tasks/files/m1/_assets/a.png")); err != nil {
				t.Errorf("%s: %s's upload %v; want it there", when, key, err)
			}
			if b, _ := os.ReadFile(filepath.Join(sh.Cfg.Data, key, "_tasks/tasks.json")); !strings.Contains(string(b), "m1") {
				t.Errorf("%s: %s's file holds no m1: %s", when, key, b)
			}
		}
		if es, err := os.ReadDir(sh.StatePath("sequences")); err == nil && len(es) > 0 {
			t.Errorf("%s: intents %v", when, es)
		}
		taskSwap4g1Start(t, sh)
	}
}

// A task carrying an upload moved back where another file lies at its
// upload's place (left there by hand): the move back is made, both kept, the moved upload at the
// name the task links and the other beside it under a free name.
func TestTaskMoveBack4b4StrayFileKeptBeside(t *testing.T) {
	sh := taskSwap4g1Shared(t)
	if err := taskSwap4g1Write(sh, taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("dev")); err != nil {
		t.Fatal(err)
	}
	data := sh.Cfg.Data
	at, aside := filepath.Join(data, "main/_tasks/files/m1/_assets/a.png"), filepath.Join(data, "main/_tasks/files/m1/_assets/a-2.png")
	moving, err := os.ReadFile(filepath.Join(data, "dev/_tasks/files/m1/_assets/a.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte("left by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := taskSwap4g1Write(sh, taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")); err != nil {
		t.Fatalf("the move back answers %v, want it made", err)
	}
	if b, err := os.ReadFile(at); err != nil || string(b) != string(moving) {
		t.Errorf("main's a.png is %q (%v), want the moved upload", b, err)
	}
	if b, err := os.ReadFile(aside); err != nil || string(b) != "left by hand" {
		t.Errorf("the file beside it is %q (%v), want the one left by hand", b, err)
	}
	if es, _ := os.ReadDir(sh.StatePath("sequences")); len(es) != 0 {
		t.Errorf("intents left after the move back: %v", es)
	}
}

// A task moved whose copy's commit the new space refused, that copy then
// deleted there, and moved again: its upload, which lies there with the same
// bytes still, is in the new space's last commit before the old one goes. So
// too after a reset there, and where the upload was committed all along.
func TestTaskCarryingUploadsMovedAgainCommitsTheCopyFoundThere(t *testing.T) {
	const upload = "_tasks/files/m1/_assets/a.png"
	shared, dev := taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev")
	git := func(t *testing.T, sh *Shared, key string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", filepath.Join(sh.Cfg.Data, key), "-c", "user.name=T", "-c", "user.email=t@example.com"}, args...)...).CombinedOutput()
		if err != nil {
			t.Errorf("git %v in %s: %v: %s", args, key, err, out)
		}
		return string(out)
	}
	for name, between := range map[string]func(t *testing.T, sh *Shared) error{
		"the copy deleted": func(_ *testing.T, sh *Shared) error { return taskSwap4g1Write(sh, shared, dev) },
		"the new space reset": func(t *testing.T, sh *Shared) error {
			git(t, sh, "dev", "reset", "-q")
			git(t, sh, "dev", "checkout", "-q", "--", ".")
			return nil
		},
		"the upload committed by hand": func(t *testing.T, sh *Shared) error {
			git(t, sh, "dev", "reset", "-q")
			git(t, sh, "dev", "checkout", "-q", "--", ".")
			git(t, sh, "dev", "add", "-f", upload)
			git(t, sh, "dev", "commit", "-q", "-m", "By hand")
			return nil
		},
	} {
		t.Run(name, func(t *testing.T) {
			sh := taskSwap4g1Shared(t)
			dir := filepath.Join(sh.Cfg.Data, "dev")
			branchlocktest.Lock(t, dir)
			err := taskSwap4g1Write(sh, dev, dev)
			branchlocktest.Unlock(t, dir)
			if err == nil {
				t.Error("the move whose copy isn't committed is answered as made")
			}
			if err := between(t, sh); err != nil {
				t.Fatal(err)
			}
			if b, err := os.ReadFile(filepath.Join(dir, upload)); err != nil || string(b) != "bytes" {
				t.Fatalf("dev's upload before the second move: %q, %v", b, err)
			}
			sh.Steps = func(step store.Step, l store.Landing) error {
				if step == store.StepLand && strings.HasPrefix(l.Writes[0].Rel, "main/") { // the old copy's turn
					if got := git(t, sh, "dev", "show", "HEAD:"+upload); got != "bytes" {
						t.Errorf("as the old upload goes, dev's last commit has %q", got)
					}
				}
				return nil
			}
			if err := taskSwap4g1Write(sh, dev, dev); err != nil {
				t.Errorf("moved again: %v", err)
			}
			sh.Steps = nil
			if got := git(t, sh, "dev", "show", "HEAD:"+upload); got != "bytes" {
				t.Errorf("dev's last commit has the upload as %q", got)
			}
			if _, err := os.Stat(filepath.Join(sh.Cfg.Data, "main", upload)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("main's upload: %v, want it moved", err)
			}
			for _, key := range []string{"main", "dev"} {
				if got := git(t, sh, key, "status", "--porcelain", "-uall"); got != "" {
					t.Errorf("%s isn't clean: %s", key, got)
				}
			}
		})
	}
}
