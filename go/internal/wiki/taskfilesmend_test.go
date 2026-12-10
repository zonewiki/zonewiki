package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// commitFiles writes each file (by its path in the wiki) and commits them
// all, in alice's name.
func commitFiles(t *testing.T, wk *Wiki, msg string, files map[string]string) {
	t.Helper()
	var paths []string
	for rel, text := range files {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if err := wk.GitCommit("alice", msg, paths...); err != nil {
		t.Fatal(err)
	}
}

// taskPastWiki: a wiki with git and users (alice in dev, bob) whose
// history holds every task's files in the main space's folder, as an
// earlier Zonewiki kept them: alice's private task's (t-alice), dev's
// (t-dev), the main task's (t-shared) and those of a task deleted for
// good (t-gone), each task in its owner's tasks file of the earlier
// layout; written by hand, in the format before spaces (1).
// taskPastMove then moves them as Zonewiki 0.8's move did.
func taskPastWiki(t *testing.T) *Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "groups = dev\n")+user("bob", ""))
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	for rel, text := range map[string]string{
		".zone-format":                          "1\n",
		"_tasks/files/t-alice/_assets/scan.png": "PNG",
		"_tasks/files/t-dev/_assets/spec.txt":   "spec",
		"_tasks/files/t-dev/_assets/old.txt":    "old",
		"_tasks/files/t-shared/_assets/s.txt":   "s",
		"_tasks/files/t-gone/_assets/g.txt":     "g",
	} {
		writeRel(t, wk, rel, text)
	}
	taskPastTasks(t, wk, "private/alice/_tasks/tasks.json", "t-alice")
	taskPastTasks(t, wk, "groups/dev/_tasks/tasks.json", "t-dev")
	taskPastTasks(t, wk, "_tasks/tasks.json", "t-shared")
	gitIn(t, wk, "add", "-A")
	gitIn(t, wk, "commit", "-q", "-m", "Tasks and their files in the earlier layout")
	return wk
}

// taskPastTasks writes a tasks file at rel in wk holding the task id.
func taskPastTasks(t *testing.T, wk *Wiki, rel, id string) {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := taskfiles.Write(p, []*access.Task{{ID: id, Title: "Task " + id, CreatedAt: "2026-01-02T10:00:00"}}, false); err != nil {
		t.Fatal(err)
	}
}

// taskPastMove: what Zonewiki 0.8's move into spaces/ did to
// taskPastWiki, in one commit under its words: alice's and dev's tasks,
// with their files, into their spaces' folders (the main task's and those
// of the task deleted for good stay), and format 2; the format then, as
// the move returned it.
func taskPastMove(t *testing.T, wk *Wiki) (int, error) {
	t.Helper()
	for from, to := range map[string]string{
		"private/alice/_tasks/tasks.json": "spaces/~/alice/_tasks/tasks.json",
		"groups/dev/_tasks/tasks.json":    "spaces/dev/_tasks/tasks.json",
		"_tasks/files/t-alice":            "spaces/~/alice/_tasks/files/t-alice",
		"_tasks/files/t-dev":              "spaces/dev/_tasks/files/t-dev",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(to))), 0o777); err != nil {
			t.Fatal(err)
		}
		gitIn(t, wk, "mv", from, to)
	}
	writeRel(t, wk, ".zone-format", "2\n")
	gitIn(t, wk, "add", "-A")
	gitIn(t, wk, "commit", "-q", "-m", commitwords.FoldersMoved.Say())
	return wk.CheckWikiFormat()
}

// A leftover of a carry cut off doesn't replace what the task's space got
// since under the same name (an upload made again there): that stays, and
// the leftover goes beside it under a free name, committed there; one that
// holds the same bytes as the file there just goes.
func TestAMendKeepsTheFileInTheTasksSpace(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	space := "spaces/dev/_tasks/files/t-dev/_assets/"
	if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, space, "spec.txt")) {
		t.Fatal("t-dev's files aren't in dev's folder after the upgrade")
	}
	commitFiles(t, wk, "a carry cut off, then uploaded again", map[string]string{
		"_tasks/files/t-dev/_assets/report.txt": "OLD", space + "report.txt": "NEW",
		"_tasks/files/t-dev/_assets/spec.txt": "spec", // as in dev's folder
	})
	wk.MendTaskFiles()
	for name, want := range map[string]string{"report.txt": "NEW", "report-2.txt": "OLD", "spec.txt": "spec"} {
		if got := fileText(t, filepath.Join(wk.Cfg.Data, space, name)); got != want {
			t.Errorf("%s in the task's space after the mend: %q, want %q", name, got, want)
		}
	}
	if pagefiles.Exists(filepath.Join(wk.Cfg.Data, space, "spec-2.txt")) || pagefiles.Exists(filepath.Join(wk.Cfg.Data, "_tasks/files/t-dev")) {
		t.Error("a file that holds the same bytes went beside, or the leftover is still there")
	}
	if got := gitOut(wk, "show", "HEAD:"+space+"report-2.txt"); got != "OLD" || gitOut(wk, "status", "--porcelain") != "" {
		t.Errorf("the leftover isn't committed beside the task's file: %q", got)
	}
}

// A task restored or imported (Undo of a delete, Import tasks) whose id
// has files in another space's folder than the one it goes to is skipped
// (TaskFolderElsewhere): it would take those files up. The files in its
// own space's folder it takes up, the main space's from when every task's
// files lay there too (t-gone's: the main space's now).
func TestARestoredTaskTakesUpNoFilesOfAnotherSpace(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	main, dev := taskmodel.SharedOwner, taskmodel.SpaceOwner("dev")
	if !wk.TaskFolderElsewhere("t-dev", main) {
		t.Error("a task restored into the main space under t-dev takes up dev's files")
	}
	if !wk.TaskFolderElsewhere("t-shared", dev) {
		t.Error("a task restored into dev under t-shared takes up the main space's files")
	}
	for _, c := range []struct {
		id    string
		owner access.Owner
	}{{"t-dev", dev}, {"t-shared", main}, {"t-gone", main}, {"t-new", main}} {
		if wk.TaskFolderElsewhere(c.id, c.owner) {
			t.Errorf("a task restored into %s under %s can't take up the files in its own space's folder", c.owner, c.id)
		}
	}
}

// Every version the main space's _tasks/files/ holds is the main space's,
// those from when every task's files lay there too (t-gone's, a task
// deleted for good then): bob, in the main space, reads it, a visitor
// doesn't, and dev's folder's past stays dev's.
func TestTheMainTaskFoldersWholePastIsTheMainSpaces(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	rel, devRel := "_tasks/files/t-gone/_assets/g.txt", "spaces/dev/_tasks/files/t-dev/_assets/spec.txt"
	added := gitOut(wk, "log", "--diff-filter=A", "--format=%H", "--", rel)
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	moved := gitOut(wk, "rev-parse", "HEAD")
	if added == "" || !wk.CanSeeInHistoryAt(AsUser("bob"), rel, added) || !wk.CanSeeInHistory(AsUser("bob"), rel) {
		t.Errorf("bob doesn't read the main space's task file %s as committed at %.9s", rel, added)
	}
	if wk.CanSeeInHistoryAt(AsUser(store.Visitor), rel, added) {
		t.Error("a visitor reads a task's file in the past")
	}
	if wk.CanSeeInHistoryAt(AsUser("bob"), devRel, moved) || !wk.CanSeeInHistoryAt(AsUser("alice"), devRel, moved) {
		t.Error("dev's folder's past isn't dev's")
	}
	// Made public, a visitor (in the main space as its everyone) neither;
	// nor bob once the main space is alice's alone.
	wk.Cfg.Public = store.PublicView
	for members, who := range map[string]string{"everyone": store.Visitor, "alice": "bob"} {
		writeSpace(t, wk, place.MainSpaceFile, "members = "+members+"\n")
		if !wk.CanSeeInHistoryAt(AsUser("alice"), rel, added) || wk.CanSeeInHistoryAt(AsUser(who), rel, added) || wk.CanSeeInHistory(AsUser(who), rel) {
			t.Errorf("members = %s: alice doesn't read %s, or %s does", members, rel, who)
		}
	}
}

// Where the spaces' folders can't be listed (the users' folder is no folder
// here, or one the host can't read), whether another space's folder holds
// a task's files can't be told: a task restored into the main space is
// skipped, never handed files it may not take.
func TestARestoredTaskIsSkippedWhileTheSpacesCantBeListed(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	users := filepath.Join(wk.Cfg.Data, "spaces", "~")
	if os.Geteuid() != 0 {
		if err := os.Chmod(users, 0); err != nil {
			t.Fatal(err)
		}
		if wk.TaskFolderElsewhere("t-alice", taskmodel.SharedOwner) == false {
			t.Error("a task restored into the main space under t-alice takes up alice's files while spaces/~/ can't be listed")
		}
		_ = os.Chmod(users, 0o755)
	}
	if err := os.Rename(users, users+"-away"); err != nil || os.WriteFile(users, nil, 0o644) != nil {
		t.Fatal("spaces/~ as a file")
	}
	if wk.TaskFolderElsewhere("t-alice", taskmodel.SharedOwner) == false {
		t.Error("a task restored into the main space under t-alice is let through while spaces/~ can't be listed")
	}
}

// Where a space's folder of tasks' files can't be looked into (the main
// space's is a file here, which root can't read through either), whether
// it holds a folder of an id can't be told: a dialog's upload doesn't
// claim the id, nor is a task created under it, as if its files were there.
func TestAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	alice := access.AsUser("alice")
	if !wk.ClaimUnsaved(alice, "0a1b2c3d-0000-4000-8000-00000000aaaa") {
		t.Fatal("alice doesn't claim a new id")
	}
	files := filepath.Join(wk.Cfg.Data, "_tasks", "files")
	if err := os.Rename(files, files+"-away"); err != nil || os.WriteFile(files, nil, 0o644) != nil {
		t.Fatal("_tasks/files as a file")
	}
	if wk.ClaimUnsaved(alice, "0a1b2c3d-0000-4000-8000-00000000bbbb") {
		t.Error("a dialog's upload claims an id while _tasks/files can't be looked into")
	}
	data := jsonobj.Obj{}
	data.Set("title", "Water the plants")
	data.Set("list", ownList(t, wk, "alice"))
	data.Set("id", "0a1b2c3d-0000-4000-8000-00000000cccc")
	if _, err := wk.CreateTask(alice, data, commitwords.TaskCreated.Say()); err == nil {
		t.Error("a task is created under an id while _tasks/files can't be looked into")
	}
}
