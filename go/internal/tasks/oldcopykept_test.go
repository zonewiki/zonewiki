package tasks

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// oldCopyKept: the shared tasks s1 and m1 in main's file, m1 moved to dev by
// alice, stopped once dev's part is noted landed, then the old copy in main
// edited by hand; path: main's file. Bob reads main alone.
func oldCopyKept(t *testing.T) (tk *Tasks, path string) {
	t.Helper()
	tk = r5MarkSplit(t)
	accesstest.Groups(t, tk.Access, nil, "alice:dev", "bob")
	write := func(m1 access.Owner) error {
		lockRead(tk.TaskFiles, "alice")
		defer tk.TaskFiles.Unlock()
		return tk.TaskFiles.WriteOpenLocked(access.AsUser("alice"), []*access.Task{
			{ID: "s1", Title: "Stays", Owner: taskmodel.SharedOwner()}, {ID: "m1", Title: "Moves", Owner: m1},
		}, "Move task to another space")
	}
	if err := write(taskmodel.SharedOwner()); err != nil {
		t.Fatal(err)
	}
	tk.Steps = func(step store.Step, _ store.Landing) error {
		if step == store.StepPart {
			return errors.New("killed")
		}
		return nil
	}
	if err := write(taskmodel.SpaceOwner("dev")); err == nil {
		t.Fatal("the stopped move answers no error")
	}
	tk.Steps = nil
	path = filepath.Join(tk.Cfg.Data, "main", "_tasks", "tasks.json")
	edited := strings.Replace(oldCopyKeptText(t, path), "Moves", "Edited by hand", 1)
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil || !strings.Contains(edited, "Edited by hand") {
		t.Fatalf("the edit %q: %v", edited, err)
	}
	return tk, path
}

// oldCopyKeptText: the bytes of the file at path.
func oldCopyKeptText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// oldCopyKeptStart: what a start does with the open moves, then with the task
// files not committed.
func oldCopyKeptStart(t *testing.T, tk *Tasks) {
	t.Helper()
	tk.TaskFiles.Lock()
	err := tk.FinishSequences(t.Context())
	tk.TaskFiles.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	tk.CommitLeftTaskFiles()
}

// oldCopyKeptEdit: s1 retitled by bob, under a lock whose view is held
// already where held.
func oldCopyKeptEdit(tk *Tasks, title string, held bool) error {
	bob := access.AsUser("bob")
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTaskForWriteLocked(bob, "s1")
	if err != nil {
		return err
	}
	for _, x := range active {
		if x.ID == "s1" {
			x.Title = title
		}
	}
	if held {
		tk.TaskFiles.Hold()
	}
	return tk.TaskFiles.WriteBothLocked(bob, active, closed, "Edit task")
}

// oldCopyKeptCheck: the hand edit is in a commit of main's, Zonewiki's, whose
// message names neither the title nor the other space; no one reads it.
func oldCopyKeptCheck(t *testing.T, tk *Tasks, when string) {
	t.Helper()
	const edit = "Edited by hand"
	sha := listMove4g2Git(t, tk, "main", "log", "--reverse", "--format=%H", "-S"+edit, "--", "_tasks/tasks.json")
	if sha == "" {
		t.Fatalf("%s: the hand edit is in no commit of main's", when)
	}
	sha, _, _ = strings.Cut(sha, "\n")
	said := listMove4g2Git(t, tk, "main", "log", "-1", "--format=%an%n%B", sha)
	if !strings.HasPrefix(said, "Zonewiki\nSave tasks not committed before") || strings.Contains(said, edit) || strings.Contains(said, "dev") {
		t.Errorf("%s: the edit's commit says %q", when, said)
	}
	for _, who := range []string{"alice", "bob"} {
		for _, x := range tk.TaskFiles.Open(access.AsUser(who)) {
			if x.Title == edit {
				t.Errorf("%s: %s reads the hidden copy", when, who)
			}
		}
	}
}

// A moved task's old copy, hidden, edited by hand: every write that drops it
// from main's file has the edit in main's history first, whatever wrote it, a
// start between or not.
func TestOldCopyKeptEditIsCommittedBeforeItIsDropped(t *testing.T) {
	for name, write := range map[string]func(tk *Tasks) error{
		"after a start": func(tk *Tasks) error { oldCopyKeptStart(t, tk); return oldCopyKeptEdit(tk, "Retitled", false) },
		"no start":      func(tk *Tasks) error { return oldCopyKeptEdit(tk, "Retitled", false) },
		"view held":     func(tk *Tasks) error { return oldCopyKeptEdit(tk, "Retitled", true) },
		"mended": func(tk *Tasks) error {
			tk.TaskFiles.Lock()
			defer tk.TaskFiles.Unlock()
			return tk.TaskFiles.FileMendedLocked(access.Asker{}, "Mend", []access.Owner{taskmodel.SharedOwner()}, nil)
		},
	} {
		t.Run(name, func(t *testing.T) {
			tk, path := oldCopyKept(t)
			if err := write(tk); err != nil {
				t.Fatal(err)
			}
			if now := oldCopyKeptText(t, path); strings.Contains(now, "m1") {
				t.Errorf("main's file still holds m1: %s", now)
			}
			oldCopyKeptCheck(t, tk, name)
		})
	}
}

// The start commits the edited file of a part it left, though no write comes.
func TestOldCopyKeptEditIsCommittedAtTheStart(t *testing.T) {
	tk, path := oldCopyKept(t)
	oldCopyKeptStart(t, tk)
	if now := oldCopyKeptText(t, path); !strings.Contains(now, "Edited by hand") {
		t.Errorf("main's file lost the edit: %s", now)
	}
	oldCopyKeptCheck(t, tk, "the start")
}

// Files rewritten where they lie (PlanFilesLocked): the plan commits the edit
// of a file it is to rewrite, and none of one it leaves.
func TestOldCopyKeptEditIsCommittedByAPlan(t *testing.T) {
	tk, path := oldCopyKept(t)
	plan := func(change bool) {
		t.Helper()
		tk.TaskFiles.Lock()
		defer tk.TaskFiles.Unlock()
		_, unread, err := tk.TaskFiles.PlanFilesLocked([]taskfiles.File{{Path: path, Owner: taskmodel.SharedOwner()}}, func(_ access.Owner, x *access.Task) bool {
			x.Title += "!"
			return change
		})
		if err != nil || unread != nil {
			t.Fatalf("the plan: %v, %v", err, unread)
		}
	}
	before := listMove4g2Git(t, tk, "main", "rev-parse", "HEAD")
	plan(false)
	if now := listMove4g2Git(t, tk, "main", "rev-parse", "HEAD"); now != before {
		t.Error("a plan that changes nothing made a commit")
	}
	plan(true)
	oldCopyKeptCheck(t, tk, "the plan")
}

// The edit can't be committed, or the history not read: a write of main's file
// is refused, the file as it was; a write of another file is made and leaves
// main's as it lies. Once git answers again the write is made, the edit in the
// history.
func TestOldCopyKeptCommitFailsRefusesTheWrite(t *testing.T) {
	for name, fail := range map[string]func(t *testing.T, main string) (mend func()){
		"no commit": func(t *testing.T, main string) func() {
			branchlocktest.Lock(t, main)
			return func() { branchlocktest.Unlock(t, main) }
		},
		"HEAD unread": func(t *testing.T, main string) func() {
			head := filepath.Join(main, ".git", "HEAD")
			was := oldCopyKeptText(t, head)
			oldCopyKeptPut(t, head, strings.Repeat("1", 40)+"\n")
			return func() { oldCopyKeptPut(t, head, was) }
		},
	} {
		t.Run(name, func(t *testing.T) {
			tk, path := oldCopyKept(t)
			mend := fail(t, filepath.Join(tk.Cfg.Data, "main"))
			was := oldCopyKeptText(t, path)
			if err := oldCopyKeptEdit(tk, "Retitled", false); err == nil {
				t.Error("the write is made though the edit couldn't be committed")
			}
			if now := oldCopyKeptText(t, path); now != was {
				t.Errorf("main's file %s, want it as it was: %s", now, was)
			}
			if err := oldCopyKeptDev(tk); err != nil {
				t.Errorf("a write of dev's file: %v", err)
			}
			if now := oldCopyKeptText(t, path); now != was {
				t.Errorf("after dev's write main's file is %s, want it as it was: %s", now, was)
			}
			mend()
			if err := oldCopyKeptEdit(tk, "Retitled", false); err != nil {
				t.Fatal(err)
			}
			oldCopyKeptCheck(t, tk, "git back")
		})
	}
}

// oldCopyKeptPut: text written at path by hand.
func oldCopyKeptPut(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// oldCopyKeptDev: m1 retitled in dev by alice.
func oldCopyKeptDev(tk *Tasks) error {
	alice := access.AsUser("alice")
	tk.TaskFiles.Lock()
	defer tk.TaskFiles.Unlock()
	active, closed, err := tk.TaskFiles.ReadTaskForWriteLocked(alice, "m1")
	if err != nil {
		return err
	}
	for _, x := range active {
		if x.ID == "m1" {
			x.Title = "Edited in dev"
		}
	}
	return tk.TaskFiles.WriteBothLocked(alice, active, closed, "Edit task")
}

// Whether the history has a hidden copy can't be told, as the file or the open
// moves can't be read: never taken for kept.
func TestOldCopyKeptUntoldIsUnkept(t *testing.T) {
	const rel = "main/_tasks/tasks.json"
	tk, path := oldCopyKept(t)
	oldCopyKeptPut(t, path, "not a task list")
	if !tk.oldCopyUnkept(rel, path) {
		t.Error("the file unreadable: taken for kept")
	}
	oldCopyKeptPut(t, path, `[{"id":"s1","title":"Stays"}]`)
	if tk.oldCopyUnkept(rel, path) {
		t.Error("no hidden copy in the file: taken for unkept")
	}
	tk.TaskFiles.OpenMoves = func() ([]taskfiles.OpenMove, error) { return nil, errors.New("not told") }
	if !tk.oldCopyUnkept(rel, path) {
		t.Error("the open moves untold: taken for kept")
	}
}
