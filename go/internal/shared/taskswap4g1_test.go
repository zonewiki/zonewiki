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
				sh.TaskFiles.Lock()
				err := sh.FinishSequences(t.Context())
				sh.TaskFiles.Unlock()
				if err != nil {
					t.Fatal(err)
				}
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

// A task that carries an upload moved one way across stores (the shared
// m1 to dev) lands as a sequence: dev's part first, m1 in its file and
// the upload's bytes copied into its new folder, then main's, m1 out of
// its file and the old upload removed. Stopped between the parts (a
// kill), the start finishes it forward: m1 in dev's file alone, the
// upload in dev's folder with its bytes, none left in main, both
// repositories clean, no intent left.
func TestTaskCarryingUploadsMovesAcrossStores(t *testing.T) {
	sh := taskSwap4g1Shared(t)
	taskSwap4g1Killed(t, sh)
	data := sh.Cfg.Data
	moved, old := filepath.Join(data, "dev/_tasks/files/m1/_assets/a.png"), filepath.Join(data, "main/_tasks/files/m1/_assets/a.png")
	if b, err := os.ReadFile(moved); err != nil || string(b) != "bytes" {
		t.Errorf("stopped: the upload in dev %q, %v; want its bytes there, dev's part first", b, err)
	}
	sh.TaskFiles.Lock()
	err := sh.FinishSequences(t.Context())
	sh.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(moved); err != nil || string(b) != "bytes" {
		t.Errorf("after the start: the upload in dev %q, %v", b, err)
	}
	if _, err := os.Stat(old); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("after the start: the old upload in main %v; want it removed", err)
	}
	if got := sh.TaskFiles.Find("m1"); got == nil || got.Owner != taskmodel.SpaceOwner("dev") {
		t.Errorf("after the start: m1 is %+v", got)
	}
	main, _ := os.ReadFile(filepath.Join(data, "main/_tasks/tasks.json"))
	if strings.Contains(string(main), "m1") {
		t.Errorf("after the start main's file holds m1: %s", main)
	}
	for _, key := range []string{"main", "dev"} {
		if st, err := exec.Command("git", "-C", filepath.Join(data, key), "status", "--porcelain").Output(); err != nil || len(st) > 0 {
			t.Errorf("%s not clean: %q, %v", key, st, err)
		}
	}
	if es, err := os.ReadDir(sh.StatePath("sequences")); err == nil && len(es) > 0 {
		t.Errorf("intents left after the start: %v", es)
	}
}

// taskCarry4g3Unwritable: the folder rel of the wiki made unwritable
// until the test ends (or restored by the func returned).
func taskCarry4g3Unwritable(t *testing.T, sh *Shared, rel string) func() {
	t.Helper()
	dir := filepath.Join(sh.Cfg.Data, filepath.FromSlash(rel))
	restore := func() { _ = os.Chmod(dir, 0o755) }
	t.Cleanup(restore)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	return restore
}

// A task carrying an upload moved across stores whose copy into its new
// folder fails (dev's folder of task files unwritable) is refused whole:
// the copy is in the first part with the task's gain and fails it, so
// no task lands without its files; nothing written in either store, no
// intent left, m1 still the shared one.
func TestTaskCarryingUploadsCopyFailsRefused(t *testing.T) {
	sh := taskSwap4g1Shared(t)
	before := taskSwap4g1State(t, sh)
	restore := taskCarry4g3Unwritable(t, sh, "dev/_tasks/files")
	err := taskSwap4g1Write(sh, taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("dev"))
	restore()
	if err == nil {
		t.Error("the move answers saved, want it refused: its upload wasn't copied")
	}
	if now := taskSwap4g1State(t, sh); now != before {
		t.Errorf("written:\n%s\nwas:\n%s", now, before)
	}
	if got := sh.TaskFiles.Find("m1"); got == nil || got.Owner != taskmodel.SharedOwner() {
		t.Errorf("m1 is %+v after the refusal", got)
	}
	if es, err := os.ReadDir(sh.StatePath("sequences")); err == nil && len(es) > 0 {
		t.Errorf("intents left after the refusal: %v", es)
	}
}

// A task carrying an upload moved across stores whose old upload can't
// be removed (main's folder of m1's files unwritable) isn't saved: the task
// and its upload stay in main as in dev, also after a start, and no intent.
func TestTaskCarryingUploadsRemovalFailsKeepsBoth(t *testing.T) {
	sh := taskSwap4g1Shared(t)
	restore := taskCarry4g3Unwritable(t, sh, "main/_tasks/files/m1/_assets")
	err := taskSwap4g1Write(sh, taskmodel.SpaceOwner("dev"), taskmodel.SpaceOwner("dev"))
	restore()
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
		sh.TaskFiles.Lock()
		err := sh.FinishSequences(t.Context())
		sh.TaskFiles.Unlock()
		if err != nil {
			t.Fatal(err)
		}
	}
}

// A task carrying an upload moved back into the space it left while
// that move's removal of the old upload is unfinished: refused with true
// words while the start may still take the old upload away (pending:
// main's task file written since, the old copy dropped from it); once
// that removal is left (the start found the old upload changed), the
// move back is made: the old upload, the same task's, is reused where
// its bytes are the moving one's, else kept beside under a free name
// with the moved one at the name the task links; dev's copy goes, and
// the earlier move's intent is closed.
func TestTaskMoveBack4g3UploadStillThere(t *testing.T) {
	for _, changed := range []bool{false, true} {
		sh := taskSwap4g1Shared(t)
		taskSwap4g1Killed(t, sh)
		lockRead(sh.TaskFiles, "alice")
		err := sh.TaskFiles.WriteOpenLocked(access.AsUser("alice"), []*access.Task{{ID: "s1", Title: "S", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: "M", Owner: taskmodel.SpaceOwner("dev")}, {ID: "d1", Title: "D", Owner: taskmodel.SpaceOwner("dev")}}, "Add a task")
		sh.TaskFiles.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		s1 := &access.Task{ID: "s1", Title: "S", Owner: taskmodel.SharedOwner()}
		err = taskSwap4g1Write(sh, taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), s1)
		if err == nil || !strings.Contains(err.Error(), "isn't finished yet") {
			t.Fatalf("the move back while the removal is pending answers %v, want the unfinished move's words", err)
		}
		data := sh.Cfg.Data
		old, aside, copied := filepath.Join(data, "main/_tasks/files/m1/_assets/a.png"), filepath.Join(data, "main/_tasks/files/m1/_assets/a-2.png"), filepath.Join(data, "dev/_tasks/files/m1/_assets/a.png")
		moving, err := os.ReadFile(copied)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(old, []byte("changed by hand"), 0o644); err != nil {
			t.Fatal(err)
		}
		sh.TaskFiles.Lock()
		err = sh.FinishSequences(t.Context()) // the removal left: the old upload changed
		sh.TaskFiles.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if es, _ := os.ReadDir(sh.StatePath("sequences")); len(es) != 1 {
			t.Fatalf("intents after the start: %v, want the left one", es)
		}
		if !changed { // its bytes back as they were: the same as the moving one's
			if err := os.WriteFile(old, moving, 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := taskSwap4g1Write(sh, taskmodel.SharedOwner(), taskmodel.SpaceOwner("dev"), s1); err != nil {
			t.Fatalf("changed %v: the move back after the removal was left answers %v, want it made", changed, err)
		}
		if b, err := os.ReadFile(old); err != nil || string(b) != string(moving) {
			t.Errorf("changed %v: main's a.png is %q (%v), want the moved upload", changed, b, err)
		}
		if b, err := os.ReadFile(aside); changed != (err == nil) || changed && string(b) != "changed by hand" {
			t.Errorf("changed %v: the old upload beside it is %q (%v)", changed, b, err)
		}
		if _, err := os.Stat(copied); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("changed %v: dev's copy %v, want it gone", changed, err)
		}
		if es, _ := os.ReadDir(sh.StatePath("sequences")); len(es) != 0 {
			t.Errorf("changed %v: intents left after the move back: %v", changed, es)
		}
		n := 0
		for _, tk := range sh.TaskFiles.Every() {
			if tk.ID == "m1" {
				n++
				if tk.Owner != taskmodel.SharedOwner() {
					t.Errorf("changed %v: m1 is %v's", changed, tk.Owner)
				}
			}
		}
		if n != 1 {
			t.Errorf("changed %v: m1 read %d times, want once", changed, n)
		}
	}
}

// A task carrying an upload moved back where a file no open move names
// lies at its upload's place (left there by hand, or an intent removed
// by hand): the move back is made, both kept, the moved upload at the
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

// A removal of the old upload left pending, then dev put back as it was
// before the move (its repository reset, as from a backup): m1 and its
// upload are gone from dev, as after a deletion, but main's old copy is
// now the only one. The start keeps it and the intent, for an admin:
// "deleted on purpose" can't be told from the files as they are.
func TestTaskCarrying5RestoredNewStoreKeepsTheOldCopy(t *testing.T) {
	sh := taskSwap4g1Shared(t)
	taskSwap4g1Killed(t, sh)
	data := sh.Cfg.Data
	if out, err := exec.Command("git", "-C", filepath.Join(data, "dev"), "reset", "-q", "--hard", "HEAD~1").CombinedOutput(); err != nil {
		t.Fatalf("git reset: %v %s", err, out)
	}
	old, copied := filepath.Join(data, "main/_tasks/files/m1/_assets/a.png"), filepath.Join(data, "dev/_tasks/files/m1/_assets/a.png")
	if _, err := os.Stat(copied); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dev's copy after the reset: %v, want it gone", err)
	}
	sh.TaskFiles.Lock()
	err := sh.FinishSequences(t.Context())
	sh.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("the old upload after the start: %v, want it kept (the only copy)", err)
	}
	if es, _ := os.ReadDir(sh.StatePath("sequences")); len(es) != 1 {
		t.Errorf("intents after the start: %v, want the move's kept", es)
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

// A task moved back onto its old copy, whose text is in no version (its
// commit was refused), after a start left the first move's removal: the old
// copy is in main's last commit before dev's goes.
func TestTaskMoveBackCommitsTheOldCopyFoundThere(t *testing.T) {
	sh := taskSwap4g1Shared(t)
	main, d := filepath.Join(sh.Cfg.Data, "main"), taskmodel.SpaceOwner("dev")
	write := func(o taskmodel.Owner) error {
		lockRead(sh.TaskFiles, "alice")
		defer sh.TaskFiles.Unlock()
		return sh.TaskFiles.WriteOpenLocked(access.AsUser("alice"), []*access.Task{{ID: "m1", Title: "Edited", Owner: o}, {ID: "d1", Title: "D", Owner: d}}, "Move a task")
	}
	branchlocktest.Lock(t, main)
	err := write(taskmodel.SharedOwner())
	branchlocktest.Unlock(t, main)
	if !errors.Is(err, storage.ErrNotCommitted) {
		t.Fatalf("the edit answers %v, want it not committed", err)
	}
	killed := errors.New("killed")
	sh.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return killed
		}
		return nil
	}
	if err := write(d); !errors.Is(err, killed) {
		t.Fatalf("the move answers %v, want it killed after dev's part", err)
	}
	sh.Steps = nil
	if err := os.WriteFile(filepath.Join(main, "_tasks/files/m1/_assets/a.png"), []byte("by hand"), 0o644); err != nil {
		t.Fatal(err)
	}
	sh.TaskFiles.Lock()
	err = sh.FinishSequences(t.Context()) // the removal left: the old upload changed
	sh.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err := write(taskmodel.SharedOwner()); err != nil {
		t.Fatalf("the move back: %v", err)
	}
	for key, want := range map[string]bool{"main": true, "dev": false} {
		out, err := exec.Command("git", "-C", filepath.Join(sh.Cfg.Data, key), "show", "HEAD:_tasks/tasks.json").Output()
		if err != nil || strings.Contains(string(out), "Edited") != want {
			t.Errorf("%s's last commit has the task %t, want %t (%v)", key, !want, want, err)
		}
	}
}
