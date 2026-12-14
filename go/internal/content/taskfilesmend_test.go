package content

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// pastContentCommitFiles writes each file (by its path in the wiki) and commits them
// all, in alice's name.
func pastContentCommitFiles(t *testing.T, cn *Content, msg string, files map[string]string) {
	t.Helper()
	var paths []string
	for rel, text := range files {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if err := cn.GitCommit("alice", msg, paths...); err != nil {
		t.Fatal(err)
	}
}

// pastContentTaskPastWiki: a wiki with git and users (alice in dev, bob) whose
// history holds every task's files in the main space's folder, as an
// earlier Zonewiki kept them: alice's private task's (t-alice), dev's
// (t-dev), the main task's (t-shared) and those of a task deleted for
// good (t-gone), each task in its owner's tasks file of the earlier
// layout; written by hand, in the format before spaces (1).
// pastContentTaskPastMove then moves them as Zonewiki 0.8's move did.
func pastContentTaskPastWiki(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	cn, _ := configContent(t, user("alice", "groups = dev\n")+user("bob", ""))
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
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
		pastContentWriteRel(t, cn, rel, text)
	}
	pastContentTaskPastTasks(t, cn, "private/alice/_tasks/tasks.json", "t-alice")
	pastContentTaskPastTasks(t, cn, "groups/dev/_tasks/tasks.json", "t-dev")
	pastContentTaskPastTasks(t, cn, "_tasks/tasks.json", "t-shared")
	pastContentGitIn(t, cn, "add", "-A")
	pastContentGitIn(t, cn, "commit", "-q", "-m", "Tasks and their files in the earlier layout")
	return cn
}

// pastContentTaskPastTasks writes a tasks file at rel in cn holding the task id.
func pastContentTaskPastTasks(t *testing.T, cn *Content, rel, id string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := taskfiles.Write(p, []*access.Task{{ID: id, Title: "Task " + id, CreatedAt: "2026-01-02T10:00:00"}}, false); err != nil {
		t.Fatal(err)
	}
}

// pastContentTaskPastMove: what Zonewiki 0.8's move into spaces/ did to
// pastContentTaskPastWiki, in one commit under its words: alice's and dev's tasks,
// with their files, into their spaces' folders (the main task's and those
// of the task deleted for good stay), and format 2; the format then, as
// the move returned it.
func pastContentTaskPastMove(t *testing.T, cn *Content) (int, error) {
	t.Helper()
	for from, to := range map[string]string{
		"private/alice/_tasks/tasks.json": "spaces/~/alice/_tasks/tasks.json",
		"groups/dev/_tasks/tasks.json":    "spaces/dev/_tasks/tasks.json",
		"_tasks/files/t-alice":            "spaces/~/alice/_tasks/files/t-alice",
		"_tasks/files/t-dev":              "spaces/dev/_tasks/files/t-dev",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(cn.Cfg.Data, filepath.FromSlash(to))), 0o777); err != nil {
			t.Fatal(err)
		}
		pastContentGitIn(t, cn, "mv", from, to)
	}
	pastContentWriteRel(t, cn, ".zone-format", "2\n")
	pastContentGitIn(t, cn, "add", "-A")
	pastContentGitIn(t, cn, "commit", "-q", "-m", commitwords.FoldersMoved.Say())
	return cn.CheckWikiFormat()
}

// A leftover of a carry cut off doesn't replace what the task's space got
// since under the same name (an upload made again there): that stays, and
// the leftover goes beside it under a free name, committed there; one that
// holds the same bytes as the file there just goes.
func TestAMendKeepsTheFileInTheTasksSpace(t *testing.T) {
	storeOnDiskOnly(t, "task files of the earlier layout moved by an upgrade under git, and a carry cut off on disk")
	t.Parallel()
	cn := pastContentTaskPastWiki(t)
	if _, err := pastContentTaskPastMove(t, cn); err != nil {
		t.Fatal(err)
	}
	space := "spaces/dev/_tasks/files/t-dev/_assets/"
	if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, space, "spec.txt")) {
		t.Fatal("t-dev's files aren't in dev's folder after the upgrade")
	}
	pastContentCommitFiles(t, cn, "a carry cut off, then uploaded again", map[string]string{
		"_tasks/files/t-dev/_assets/report.txt": "OLD", space + "report.txt": "NEW",
		"_tasks/files/t-dev/_assets/spec.txt": "spec", // as in dev's folder
	})
	cn.MendTaskFiles()
	for name, want := range map[string]string{"report.txt": "NEW", "report-2.txt": "OLD", "spec.txt": "spec"} {
		if got := fileText(t, filepath.Join(cn.Cfg.Data, space, name)); got != want {
			t.Errorf("%s in the task's space after the mend: %q, want %q", name, got, want)
		}
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, space, "spec-2.txt")) || pagefiles.Exists(filepath.Join(cn.Cfg.Data, "_tasks/files/t-dev")) {
		t.Error("a file that holds the same bytes went beside, or the leftover is still there")
	}
	if got := pastContentGitOut(cn, "show", "HEAD:"+space+"report-2.txt"); got != "OLD" || pastContentGitOut(cn, "status", "--porcelain") != "" {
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
	var cn *Content
	if store.OpenStore == nil { // git's: the files as the upgrade leaves them
		cn = pastContentTaskPastWiki(t)
		if _, err := pastContentTaskPastMove(t, cn); err != nil {
			t.Fatal(err)
		}
	} else {
		cn = b3cTaskFilesWiki(t)
	}
	main, dev := taskmodel.SharedOwner, taskmodel.SpaceOwner("dev")
	if !cn.TaskFolderElsewhere("t-dev", main) {
		t.Error("a task restored into the main space under t-dev takes up dev's files")
	}
	if !cn.TaskFolderElsewhere("t-shared", dev) {
		t.Error("a task restored into dev under t-shared takes up the main space's files")
	}
	for _, c := range []struct {
		id    string
		owner access.Owner
	}{{"t-dev", dev}, {"t-shared", main}, {"t-gone", main}, {"t-new", main}} {
		if cn.TaskFolderElsewhere(c.id, c.owner) {
			t.Errorf("a task restored into %s under %s can't take up the files in its own space's folder", c.owner, c.id)
		}
	}
}

// Where the spaces' folders can't be listed (the users' folder is no folder
// here, or one the host can't read), whether another space's folder holds
// a task's files can't be told: a task restored into the main space is
// skipped, never handed files it may not take.
func TestARestoredTaskIsSkippedWhileTheSpacesCantBeListed(t *testing.T) {
	storeOnDiskOnly(t, "a folder whose mode keeps it unlisted, and one a file took the place of; SQLite's case: TestOnSQLiteARestoredTaskIsSkippedWhileTheSpacesCantBeListed")
	t.Parallel()
	cn := pastContentTaskPastWiki(t)
	if _, err := pastContentTaskPastMove(t, cn); err != nil {
		t.Fatal(err)
	}
	users := filepath.Join(cn.Cfg.Data, "spaces", "~")
	if modetest.FolderModeHolds(t) {
		if err := os.Chmod(users, 0); err != nil {
			t.Fatal(err)
		}
		if cn.TaskFolderElsewhere("t-alice", taskmodel.SharedOwner) == false {
			t.Error("a task restored into the main space under t-alice takes up alice's files while spaces/~/ can't be listed")
		}
		_ = os.Chmod(users, 0o755)
	}
	if err := os.Rename(users, users+"-away"); err != nil || os.WriteFile(users, nil, 0o644) != nil {
		t.Fatal("spaces/~ as a file")
	}
	if cn.TaskFolderElsewhere("t-alice", taskmodel.SharedOwner) == false {
		t.Error("a task restored into the main space under t-alice is let through while spaces/~ can't be listed")
	}
}

// Where a space's folder of tasks' files can't be looked into (the main
// space's, its mode taken away), whether it holds a folder of an id can't
// be told: a dialog's upload doesn't claim the id, nor is a task created
// under it, as if its files were there. (A file in its place holds no
// folder: the store says nothing is there.)
func TestAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto(t *testing.T) {
	storeOnDiskOnly(t, "a folder whose mode keeps it from being looked into; SQLite's case: TestOnSQLiteAnIdIsTakenWhileATaskFilesFolderCantBeLookedInto")
	t.Parallel()
	cn := pastContentTaskPastWiki(t)
	alice := access.AsUser("alice")
	if !cn.ClaimUnsaved(alice, "0a1b2c3d-0000-4000-8000-00000000aaaa") {
		t.Fatal("alice doesn't claim a new id")
	}
	modetest.Unreadable(t, filepath.Join(cn.Cfg.Data, "_tasks", "files"))
	if cn.ClaimUnsaved(alice, "0a1b2c3d-0000-4000-8000-00000000bbbb") {
		t.Error("a dialog's upload claims an id while _tasks/files can't be looked into")
	}
	data := jsonobj.Obj{}
	data.Set("title", "Water the plants")
	data.Set("list", ownList(t, cn, "alice"))
	data.Set("id", "0a1b2c3d-0000-4000-8000-00000000cccc")
	if _, err := cn.CreateTask(alice, data, commitwords.TaskCreated.Say()); err == nil {
		t.Error("a task is created under an id while _tasks/files can't be looked into")
	}
}

// b3cTaskFilesWiki: pastContentTaskPastWiki's task files as its upgrade
// leaves them (pastContentTaskPastMove), landed through the wiki's store:
// t-alice's in alice's folder, t-dev's in dev's, t-shared's and t-gone's
// in the main space's.
func b3cTaskFilesWiki(t *testing.T) *Content {
	t.Helper()
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	storeLand(t, cn, "alice", "Tasks and their files", map[string]*string{
		"spaces/~/alice/_tasks/files/t-alice/_assets/scan.png": storeText("PNG"),
		"spaces/dev/_tasks/files/t-dev/_assets/spec.txt":       storeText("spec"),
		"_tasks/files/t-shared/_assets/s.txt":                  storeText("s"),
		"_tasks/files/t-gone/_assets/g.txt":                    storeText("g"),
	})
	return cn
}

func pastContentGitIn(t *testing.T, cn *Content, args ...string) string {
	t.Helper()
	r := cn.RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

func pastContentWriteRel(t *testing.T, cn *Content, rel, text string) {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
		t.Fatal("can't write", rel)
	}
}

// pastContentGitOut: what git says to args in the wiki, trimmed; nothing where it fails.
func pastContentGitOut(cn *Content, args ...string) string {
	return strings.TrimSpace(cn.RunGit(args...).Stdout)
}

// A private space's task's files left in the main space's folder go to
// its folder in its user's (spaces/~/alice/journal/_tasks/files/): an
// upload there is one the file rule names, as any space's task's.
func TestAMendTakesAPrivateSpacesTaskFilesToIt(t *testing.T) {
	storeOnDiskOnly(t, "a carry of task files cut off on disk, and git's HEAD of the mend")
	t.Parallel()
	cn := spacesWiki(t)
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	writeSpace(t, cn, "~alice/journal", "title = Journal\n")
	listsContentJournalList(t, cn, "todo")
	pastContentCommitFiles(t, cn, "a carry cut off", map[string]string{"_tasks/files/j-todo/_assets/a.txt": "day"})
	cn.MendTaskFiles()
	own := "spaces/~/alice/journal/_tasks/files/j-todo/_assets/a.txt"
	if got := fileText(t, filepath.Join(cn.Cfg.Data, filepath.FromSlash(own))); got != "day" || pagefiles.Exists(filepath.Join(cn.Cfg.Data, "_tasks/files/j-todo")) {
		t.Errorf("the task's file in its private space: %q, or still in the main space's folder", got)
	}
	if got := pastContentGitOut(cn, "show", "HEAD:"+own); got != "day" {
		t.Errorf("the moved file isn't committed: %q", got)
	}
}
