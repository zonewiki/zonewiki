package wiki

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// A last commit git can't read the old folders of isn't one that holds
// none of them: whether the move is in it is asked again, not taken as
// done.
func TestHeadIsMovedStopsAtAGitError(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	format := wk.FormatPath()
	if err := os.WriteFile(format, []byte("2\n"), 0o666); err != nil || wk.GitCommit("", "Say format 2", format) != nil {
		t.Fatal("the format's commit")
	}
	m := &spacesMove{Folders: []folderMove{{From: "private/alice", To: "spaces/~/alice"}}}
	if moved, err := wk.headIsMoved(m); err != nil || moved {
		t.Fatalf("with private/alice in the last commit: %v %v", moved, err)
	}
	corruptObject(t, wk, "HEAD:private/alice")
	if moved, err := wk.headIsMoved(m); err == nil || moved {
		t.Errorf("with private/alice unreadable: %v %v", moved, err)
	}
}

// A journal whose move's commit is there isn't dropped as taken back when
// git can't read the last commit's files: the start stops with the error,
// the journal kept.
func TestMoveToSpacesKeepsTheJournalAtAGitError(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	m := beginMove(t, wk)
	for _, step := range wk.spacesSteps(m)[:9] {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	corruptObject(t, wk, "HEAD^{tree}")
	if _, err := wk.dropTakenBack(1); err == nil || !pagefiles.Exists(wk.spacesJournal()) {
		t.Errorf("with the last commit's files unreadable: %v; journal %v", err, pagefiles.Exists(wk.spacesJournal()))
	}
}

// A _tasks/files/ that can't be read (here a file where the folder is) is
// no folder without tasks' files: the plan stops, and nothing moves.
func TestMoveToSpacesStopsWhereTheTasksFilesCantBeRead(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(place.TaskFilesDir))
	if err := os.RemoveAll(dir); err != nil || os.WriteFile(dir, []byte("x"), 0o666) != nil {
		t.Fatal("the file in the folder's place")
	}
	if _, err := wk.planSpacesMove(wk.Settings(), 1); err == nil || !strings.Contains(err.Error(), place.TaskFilesDir) {
		t.Errorf("the plan: %v", err)
	}
}

// A git status that fails says nothing is uncommitted no more than that
// something is: alice's edit isn't left for the move's commit, the start
// stops before anything moves, and the dry run says why.
func TestMoveToSpacesStopsWhereGitStatusFails(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	m, err := wk.planSpacesMove(wk.Settings(), 1)
	if err != nil || m.stopped() != nil {
		t.Fatalf("the plan: %v %v", err, m.stopped())
	}
	corruptObject(t, wk, "HEAD^{tree}")
	if err := wk.saveUncommitted(m); err == nil {
		t.Error("saved what is uncommitted with git status failing")
	}
	if lines, err := wk.SpacesMoveDryRun(); err == nil {
		t.Errorf("the dry run with git status failing: %q", lines)
	}
}

// A start that stops where git can't read the last commit, after the
// move's first commit or its second, goes on once the repository is
// mended, to what a start that never stopped makes; the dry run between
// says why it stops.
func TestMoveToSpacesGoesOnOnceGitIsMended(t *testing.T) {
	t.Parallel()
	whole := oldLayoutWiki(t)
	if _, err := startMove(t, whole); err != nil {
		t.Fatal(err)
	}
	for _, k := range []int{5, 9} { // after the folders' commit, after the links'
		t.Run(strconv.Itoa(k)+" steps", func(t *testing.T) {
			wk := oldLayoutWiki(t)
			m := beginMove(t, wk)
			for _, step := range wk.spacesSteps(m)[:k] {
				if err := step(); err != nil {
					t.Fatal(err)
				}
			}
			sha := gitOut(wk, "rev-parse", "HEAD^{tree}")
			obj := filepath.Join(wk.Cfg.Data, ".git", "objects", sha[:2], sha[2:])
			good, err := os.ReadFile(obj)
			if err != nil {
				t.Fatal(err)
			}
			corruptObject(t, wk, "HEAD^{tree}")
			if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), "git fsck") || !pagefiles.Exists(wk.spacesJournal()) {
				t.Fatalf("the start with the last commit unreadable: %v; journal %v", err, pagefiles.Exists(wk.spacesJournal()))
			}
			if err := os.WriteFile(obj, good, 0o444); err != nil {
				t.Fatal(err)
			}
			if format, err := startMove(t, wk); err != nil || format != store.SpacesFormat {
				t.Fatalf("the start after the mend: %d, %v", format, err)
			}
			sameAsWhole(t, wk, whole)
		})
	}
}

// A repository without a commit yet (made by hand, the wiki's files not
// added) holds no move: that is no error.
func TestHeadIsMovedWithoutACommit(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	if r := wk.RunGit("update-ref", "-d", "HEAD"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	m := &spacesMove{Folders: []folderMove{{From: "private/alice", To: "spaces/~/alice"}}}
	if moved, err := wk.headIsMoved(m); err != nil || moved {
		t.Errorf("with no commit: %v %v", moved, err)
	}
}

// A private/ that can't be read isn't one with no folder to move: the
// plan stops, rather than noting format 2 with the folders left behind.
// Skipped for root, who reads it anyway.
func TestMoveToSpacesStopsWherePrivateCantBeRead(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads a folder without rights")
	}
	wk := oldLayoutWiki(t)
	dir := filepath.Join(wk.Cfg.Data, place.FormerUsersFolder())
	if err := os.Chmod(dir, 0o311); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
	if _, err := wk.planSpacesMove(wk.Settings(), 1); err == nil || !strings.Contains(err.Error(), place.FormerUsersFolder()+"/") {
		t.Errorf("the plan: %v", err)
	}
}

// Users that come while Zonewiki runs, where the plan can't be made (a
// file where _tasks/files/ is), are refused too, the format left at 1: the
// next start stops with what to mend rather than taking format 2 for done,
// and the one after the mend moves the folders.
func TestUsersCameRefusedWhereThePlanFails(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(place.TaskFilesDir))
	if err := os.RemoveAll(dir); err != nil || os.WriteFile(dir, []byte("x"), 0o666) != nil {
		t.Fatal("the file in the folder's place")
	}
	users := wk.Settings().Users
	wk.Settings().Users = nil
	if _, err := wk.usersCame(&Settings{}, &Settings{Users: users}, nil); !errors.Is(err, errUsersAtStart) || !strings.Contains(err.Error(), place.TaskFilesDir) {
		t.Fatalf("the reload: %v", err)
	}
	wk.Settings().Users = users
	if fileText(t, wk.FormatPath()) != "1\n" {
		t.Errorf("the format: %q", fileText(t, wk.FormatPath()))
	}
	if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), place.TaskFilesDir) {
		t.Fatalf("the start with _tasks/files/ unreadable: %v", err)
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil || pagefiles.Exists(filepath.Join(wk.Cfg.Data, "private", "alice")) {
		t.Fatalf("the start after the mend: %v; private/alice there %v", err, pagefiles.Exists(filepath.Join(wk.Cfg.Data, "private", "alice")))
	}
}
