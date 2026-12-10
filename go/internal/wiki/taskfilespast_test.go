package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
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

// A git that doesn't answer whole when the main space's folder's past is
// first asked about (here HEAD names no commit for that one call: a time
// limit, a git that isn't there) keeps nothing: that past stays closed to
// everyone, and once git answers the ids are made from the whole history,
// alice's private task's among them.
func TestTheMainFoldersPastStaysClosedUntilGitAnswers(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	branch := gitOut(wk, "symbolic-ref", "HEAD")
	gitOut(wk, "symbolic-ref", "HEAD", "refs/heads/none")
	if _, known := wk.MixedPast(); known {
		t.Error("the ids are known without git's answer")
	}
	gitOut(wk, "symbolic-ref", "HEAD", branch)
	if pagefiles.Exists(wk.StatePath(mixedPastFile)) {
		t.Fatalf("%s is kept without git's answer", mixedPastFile)
	}
	rel := "_tasks/files/t-alice/_assets/scan.png" // alice's private task's file, from before the upgrade
	if wk.CanSeeInHistory(AsUser("bob"), rel) || wk.CanSeeInHistory(AsUser("alice"), rel) {
		t.Errorf("the past of %s is read before git answered", rel)
	}
	wk.MixedTaskPast.TriedAt = time.Now().Add(-mixedPastRetry) // a minute later
	if wk.CanSeeInHistory(AsUser("bob"), rel) {
		t.Errorf("bob reads the past of alice's private task's file %s", rel)
	}
	if raw, _ := os.ReadFile(wk.StatePath(mixedPastFile)); !strings.Contains(string(raw), `"t-alice"`) {
		t.Errorf("the ids kept once git answered: %s", raw)
	}
}

// shaOf: the commit the wiki's history names last for rel ("": the latest
// commit), as git's log gives it.
func shaOf(wk *Wiki, rel string) string {
	if rel == "" {
		return gitOut(wk, "rev-parse", "HEAD")
	}
	return gitOut(wk, "log", "-1", "--format=%H", "--", rel)
}

// listed: the files WikiChanges lists of user's latest changes, by commit.
func listed(wk *Wiki, user string) map[string][]string {
	out := map[string][]string{}
	for _, e := range must(wk.WikiChanges(AsUser(user), ChangesOf{}, 50)) {
		out[e.Sha] = e.Files
	}
	return out
}

// What the main space's folder holds of a main task's files is the main
// space's as committed after the upgrade (a file it gets, a change to it,
// a file of a task that moves in), and no one's as committed before it,
// the main task's own past too; what a commit after it deleted that was
// committed before is no one's either.
func TestMainTaskFilesCommittedAfterTheUpgradeAreTheMainSpaces(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	before := shaOf(wk, "_tasks/files/t-shared/_assets/s.txt")
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if _, known := wk.MixedPast(); !known { // as a start asks it
		t.Fatal("the main folder's past isn't known")
	}
	rel := "_tasks/files/t-shared/_assets/minutes.txt"
	commitFiles(t, wk, "Upload "+rel, map[string]string{rel: "v1"})
	v1 := shaOf(wk, "")
	commitFiles(t, wk, "Upload "+rel, map[string]string{rel: "v2", "_tasks/files/t-shared/_assets/s.txt": "s2"})
	v2 := shaOf(wk, "")
	gone := "_tasks/files/t-gone/_assets/g.txt" // a task deleted for good before the upgrade: no one's
	if err := os.Remove(filepath.Join(wk.Cfg.Data, gone)); err != nil || wk.GitCommit("alice", "Delete "+gone, filepath.Join(wk.Cfg.Data, gone)) != nil {
		t.Fatal("the deletion")
	}
	deleted := shaOf(wk, "")
	for _, u := range []string{"alice", "bob"} {
		for _, at := range []string{v1, v2} {
			if !wk.CanSeeInHistoryAt(AsUser(u), rel, at) {
				t.Errorf("%s, in the main space, doesn't read %s as committed after the upgrade (%s)", u, rel, at[:7])
			}
		}
		if !wk.CanSeeInHistoryAt(AsUser(u), "_tasks/files/t-shared/_assets/s.txt", v2) {
			t.Errorf("%s doesn't read the main task's older file as changed after the upgrade", u)
		}
		if wk.CanSeeInHistoryAt(AsUser(u), "_tasks/files/t-shared/_assets/s.txt", before) {
			t.Errorf("%s reads the main task's file as committed before the upgrade", u)
		}
		if wk.CanSeeInHistoryAt(AsUser(u), gone, deleted) {
			t.Errorf("%s reads what a commit after the upgrade deleted of before it", u)
		}
		if wk.CanSeeInHistory(AsUser(u), rel) {
			t.Errorf("%s reads every version of %s", u, rel)
		}
		got := listed(wk, u)
		if !slices.Contains(got[v1], rel) || !slices.Contains(got[v2], rel) {
			t.Errorf("%s's changes don't list the main task's file: %v", u, got)
		}
		if slices.Contains(got[before], "_tasks/files/t-shared/_assets/s.txt") || len(got[deleted]) > 0 {
			t.Errorf("%s's changes list what was committed before the upgrade: %v", u, got)
		}
	}
	if wk.CanSeeInHistoryAt(AsUser("bob"), "_tasks/files/t-alice/_assets/scan.png", before) {
		t.Error("bob reads alice's private task's file as committed before the upgrade")
	}
}

// alice's private task's file from before the upgrade stays no one's in
// the main space's folder after the task moves into the main space and
// gets new files there: bob, in the main space, reads what came with it
// and after, not its older version, nor can he undo the change from
// before, which would put that version back (a task's file goes back
// only with its task).
func TestAPrivateTasksFileFromBeforeTheUpgradeStaysClosedInTheMainSpace(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	rel := "_tasks/files/t-alice/_assets/scan.png"
	commitFiles(t, wk, "Upload "+rel, map[string]string{rel: "SECRET v2"})
	changed := shaOf(wk, rel)
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if _, known := wk.MixedPast(); !known {
		t.Fatal("the main folder's past isn't known")
	}
	list, err := wk.CreateListOp(AsUser("alice"), "todo", false, false, "", "")
	if err != nil {
		t.Fatal(err)
	}
	move := JSONObj{}
	move.Set("list", list)
	_, asked := wk.UpdateTask(AsUser("alice"), "t-alice", move, "")
	move.Set("confirm", confirmOf(t, asked, list))
	if _, err := wk.UpdateTask(AsUser("alice"), "t-alice", move, ""); err != nil {
		t.Fatal(err)
	}
	if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, rel)) {
		t.Fatalf("%s didn't come with its task", rel)
	}
	carried := shaOf(wk, rel)
	added := "_tasks/files/t-alice/_assets/new.png"
	commitFiles(t, wk, "Upload "+added, map[string]string{added: "NEW"})
	if !wk.CanSeePath(AsUser("bob"), rel) {
		t.Fatal("bob doesn't see the task's file in the main space")
	}
	got := listed(wk, "bob")
	if !slices.Contains(got[carried], rel) || !slices.Contains(got[shaOf(wk, added)], added) {
		t.Errorf("bob's changes don't list what came into the main space and after: %v", got)
	}
	if len(got[changed]) > 0 || wk.CanSeeInHistoryAt(AsUser("bob"), rel, changed) {
		t.Errorf("bob reads alice's file as committed before the upgrade: %v", got[changed])
	}
	if _, err := wk.UndoChangesOp(AsUser("bob"), []string{changed}, "", nil); err == nil {
		t.Errorf("bob undid alice's change from before the upgrade: %s holds %q", rel, fileText(t, filepath.Join(wk.Cfg.Data, rel)))
	}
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

// A history the host rewrote after the upgrade (a rebase, a filter: each
// commit made again under a new name, the old ones still kept by git)
// holds the commits from before the upgrade under names that are no
// ancestors of the commit kept, nor descendants: what they committed in
// the main space's folder stays no one's, as it is read now and at the
// next start.
func TestARewrittenHistoryKeepsTheMainFoldersPastClosed(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	rel := "_tasks/files/t-alice/_assets/scan.png" // alice's private task's file, from before the upgrade
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if _, known := wk.MixedPast(); !known {
		t.Fatal("the main folder's past isn't known")
	}
	if r := wk.RunGit("rebase", "-q", "--root", "--exec", `git commit -q --amend --allow-empty -m "$(git log -1 --format=%B) (copied)"`); r.Code != 0 {
		t.Fatalf("the rewrite: %s", r.Stderr)
	}
	added := gitOut(wk, "log", "--diff-filter=A", "--format=%H", "--", rel)
	if added == "" {
		t.Fatal("no commit adds " + rel)
	}
	for _, start := range []string{"now", "at the next start"} {
		if start != "now" {
			wk.MixedTaskPast.Past, wk.MixedTaskPast.Versions = nil, map[string]bool{}
		}
		if wk.CanSeeInHistoryAt(AsUser("bob"), rel, added) {
			t.Errorf("%s bob reads alice's private task's file %s as committed before the upgrade", start, rel)
		}
		for sha, files := range listed(wk, "bob") {
			if slices.Contains(files, rel) {
				t.Errorf("%s bob's changes list %s at %s", start, rel, sha[:7])
			}
		}
	}
}

// A branch that left the history before the upgrade and is merged after
// it brings commits from before into the history: what they committed in
// the main space's folder is no one's, though no commit kept names them.
func TestABranchFromBeforeTheUpgradeMergedAfterStaysClosed(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	before := gitOut(wk, "rev-parse", "HEAD")
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if _, known := wk.MixedPast(); !known {
		t.Fatal("the main folder's past isn't known")
	}
	branch := gitOut(wk, "symbolic-ref", "HEAD")
	rel := "_tasks/files/t-alice/_assets/other.png" // alice's private task's, in the earlier layout
	if r := wk.RunGit("checkout", "-q", "-b", "old", before); r.Code != 0 {
		t.Fatalf("the branch: %s", r.Stderr)
	}
	commitFiles(t, wk, "Upload "+rel, map[string]string{rel: "SECRET"})
	side := gitOut(wk, "rev-parse", "HEAD")
	for _, args := range [][]string{{"checkout", "-q", strings.TrimPrefix(branch, "refs/heads/")}, {"-c", "merge.directoryRenames=false", "merge", "-q", "--no-edit", "old"}} {
		if r := wk.RunGit(args...); r.Code != 0 {
			t.Fatalf("%v: %s%s", args, r.Stdout, r.Stderr)
		}
	}
	if wk.CanSeeInHistoryAt(AsUser("bob"), rel, side) {
		t.Errorf("bob reads alice's private task's file %s as committed on a branch from before the upgrade", rel)
	}
	for sha, files := range listed(wk, "bob") {
		if slices.Contains(files, rel) {
			t.Errorf("bob's changes list %s at %s", rel, sha[:7])
		}
	}
}

// A start without git on its path (an image without it, a path set
// wrong), where the wiki has its history, keeps nothing: the main space's
// folder's past stays closed, and once git is there the ids are made from
// the whole history.
func TestAStartWithoutGitKeepsTheMainFoldersPastClosed(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	rel := "_tasks/files/t-alice/_assets/scan.png" // alice's private task's file, from before the upgrade
	added := gitOut(wk, "log", "--diff-filter=A", "--format=%H", "--", rel)
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.GitEnabled = false
	if _, known := wk.MixedPast(); known {
		t.Error("the main folder's past is known without git")
	}
	wk.Cfg.GitEnabled = true
	wk.MixedTaskPast.Past, wk.MixedTaskPast.TriedAt = nil, time.Time{} // the next start
	if wk.CanSeeInHistoryAt(AsUser("bob"), rel, added) {
		raw, _ := os.ReadFile(wk.StatePath(mixedPastFile))
		t.Errorf("bob reads alice's private task's file %s (kept: %s)", rel, raw)
	}
}

// A task restored or imported into the main space under the id of a task
// deleted for good before the upgrade (its files left in the main space's
// folder, no one's: a private task's, a group's) doesn't take those files
// up: they would be served to the main space. The undo of a delete
// (a task Zonewiki had) still brings back a main task whose files were
// there before the upgrade; a main task deleted after it, with no earlier
// past there, comes back as before.
func TestARestoredTaskTakesUpNoFilesFromBeforeTheUpgrade(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if !pagefiles.Exists(filepath.Join(wk.Cfg.Data, "_tasks/files/t-gone/_assets/g.txt")) {
		t.Fatal("the files of the task deleted before the upgrade aren't left in the main space's folder")
	}
	main := taskmodel.SharedOwner
	if wk.TaskFolderElsewhere("t-gone", main, false) == false {
		t.Error("a task restored into the main space under t-gone takes up the files left from before the upgrade")
	}
	if wk.TaskFolderElsewhere("t-shared", main, true) {
		t.Error("the undo of the delete of a main task from before the upgrade can't bring it back")
	}
	commitFiles(t, wk, "Upload", map[string]string{"_tasks/files/t-new/_assets/n.txt": "n"})
	if wk.TaskFolderElsewhere("t-new", main, false) {
		t.Error("a main task deleted after the upgrade can't come back with its files")
	}
}

// A git that fails to say whether a commit after the upgrade still has a
// main task's file (here the one git that asks it) leaves that version
// closed for this ask only: once git answers, the main space reads it
// again, rather than a closed answer kept as sure.
func TestAFailedFileCheckKeepsNoClosedVersion(t *testing.T) {
	wk := taskPastWiki(t)
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if _, known := wk.MixedPast(); !known {
		t.Fatal("the main folder's past isn't known")
	}
	rel := "_tasks/files/t-shared/_assets/minutes.txt" // t-shared has files from before the upgrade
	commitFiles(t, wk, "Upload "+rel, map[string]string{rel: "v1"})
	v1 := shaOf(wk, "")
	path := os.Getenv("PATH")
	failingGit(t, "cat-file")
	failingGit(t, "ls-tree")
	wk.ClosedTaskFilesPast(rel, v1)
	os.Setenv("PATH", path) // git answers again
	if wk.ClosedTaskFilesPast(rel, v1) {
		t.Errorf("%s at %s, committed after the upgrade, stays closed after git failed once", rel, v1[:7])
	}
}

// commitsNoHistoryAsked: MixedPast asked anew of wk, as at a first start.
func commitsNoHistoryAsked(t *testing.T, wk *Wiki) bool {
	t.Helper()
	wk.MixedTaskPast.Past, wk.MixedTaskPast.TriedAt = nil, time.Time{}
	if err := os.Remove(wk.StatePath(mixedPastFile)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	_, known := wk.MixedPast()
	if pagefiles.Exists(wk.StatePath(mixedPastFile)) != known {
		t.Errorf("kept %v, known %v", !known, known)
	}
	return known
}

// A HEAD detached at a commit git can't find, with no branch at all, is no
// history without a commit: git fails to read it, so the main space's
// folder's past isn't kept as empty (it would open the files of private
// and group tasks committed there before the upgrade, for good).
func TestADetachedHeadGitCantReadIsNoEmptyPast(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	for _, ref := range strings.Fields(gitOut(wk, "for-each-ref", "--format=%(refname)")) {
		if r := wk.RunGit("update-ref", "-d", ref); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	head := filepath.Join(wk.Cfg.Data, ".git", "HEAD")
	if err := os.WriteFile(head, []byte(strings.Repeat("0123456789", 4)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if commitsNoHistoryAsked(t, wk) {
		t.Error("a HEAD git can't read is read as a history without a commit")
	}
}

// A .git that can't be looked at (here a link to itself; a folder without
// the right to enter it alike) is no wiki without a repository: the main
// space's folder's past isn't kept as empty.
func TestAGitFolderThatCantBeReadIsNoEmptyPast(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	dotGit := filepath.Join(wk.Cfg.Data, ".git")
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil || os.Symlink(".git", dotGit) != nil {
		t.Fatal("the link")
	}
	if commitsNoHistoryAsked(t, wk) {
		t.Error("a .git that can't be read is read as no repository")
	}
}

// A kept past that names no commit, while the history has one (kept so
// by an older Zonewiki where git didn't answer whole), isn't trusted: the
// past is made again from the history, and alice's private task's file
// from before the upgrade stays closed to bob.
func TestAKeptPastWithoutACommitInAHistoryWithOneIsMadeAgain(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	rel := "_tasks/files/t-alice/_assets/scan.png" // alice's private task's file, from before the upgrade
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	added := gitOut(wk, "log", "--diff-filter=A", "--format=%H", "--", rel)
	if added == "" {
		t.Fatal("no commit adds " + rel)
	}
	if err := os.WriteFile(wk.StatePath(mixedPastFile), []byte(`{"upto":"","ids":[],"commits":[]}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.MixedTaskPast.Past, wk.MixedTaskPast.TriedAt = nil, time.Time{} // the next start
	if wk.CanSeeInHistoryAt(AsUser("bob"), rel, added) {
		t.Errorf("bob reads alice's private task's file %s as committed before the upgrade", rel)
	}
	if raw, _ := os.ReadFile(wk.StatePath(mixedPastFile)); !strings.Contains(string(raw), `"t-alice"`) {
		t.Errorf("the past isn't made again: %s", raw)
	}
}

// A .git that is a link to nothing is no wiki without a repository: the
// main space's folder's past isn't kept as empty.
func TestAGitFolderLinkingToNothingIsNoEmptyPast(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	dotGit := filepath.Join(wk.Cfg.Data, ".git")
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil || os.Symlink("gone", dotGit) != nil {
		t.Fatal("the link")
	}
	if commitsNoHistoryAsked(t, wk) {
		t.Error("a .git linking to nothing is read as no repository")
	}
	// Nor is a kept past that names no commit trusted there: whether the
	// history has one can't be told.
	if err := os.WriteFile(wk.StatePath(mixedPastFile), []byte(`{"upto":"","ids":[],"commits":[]}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.MixedTaskPast.Past, wk.MixedTaskPast.TriedAt = nil, time.Time{} // the next start
	if _, known := wk.MixedPast(); known {
		t.Error("a kept past naming no commit is trusted where .git links to nothing")
	}
}

// A kept past that names no commit isn't trusted where git can't say
// whether the history has one (here HEAD names a branch not made while
// other branches are there): that past stays closed, nothing is kept
// over the file, and git is asked again later.
func TestAKeptPastWithoutACommitStaysClosedWhileHeadCantSay(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	rel := "_tasks/files/t-alice/_assets/scan.png" // alice's private task's file, from before the upgrade
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	added := gitOut(wk, "log", "--diff-filter=A", "--format=%H", "--", rel)
	stale := `{"upto":"","ids":[],"commits":[]}` + "\n"
	if err := os.WriteFile(wk.StatePath(mixedPastFile), []byte(stale), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.MixedTaskPast.Past, wk.MixedTaskPast.TriedAt = nil, time.Time{} // the next start
	branch := gitOut(wk, "symbolic-ref", "HEAD")
	gitOut(wk, "symbolic-ref", "HEAD", "refs/heads/none")
	if _, known := wk.MixedPast(); known {
		t.Error("the kept past is read while git can't say whether the history has a commit")
	}
	gitOut(wk, "symbolic-ref", "HEAD", branch)
	if wk.CanSeeInHistoryAt(AsUser("bob"), rel, added) {
		t.Errorf("bob reads alice's private task's file %s as committed before the upgrade", rel)
	}
	if raw, _ := os.ReadFile(wk.StatePath(mixedPastFile)); string(raw) != stale {
		t.Errorf("the file was written over while git couldn't say: %s", raw)
	}
}

// A wiki kept without a repository (no .git at all, git off) has no
// history to hold anything from before the upgrade: a kept past that names
// no commit is read as it is, and a task restored or imported into the
// main space takes up the files lying in its folder, as before.
func TestAKeptPastWithoutACommitHoldsWithoutARepository(t *testing.T) {
	t.Parallel()
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	wk.Cfg.GitEnabled = false
	if err := os.RemoveAll(filepath.Join(wk.Cfg.Data, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wk.StatePath(mixedPastFile), []byte(`{"upto":"","ids":[],"commits":[]}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(wk.Cfg.Data, "_tasks", "files", "t-new", "_assets", "n.txt")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte("n"), 0o666) != nil {
		t.Fatal("the file")
	}
	wk.MixedTaskPast.Past, wk.MixedTaskPast.TriedAt = nil, time.Time{} // the next start
	if _, known := wk.MixedPast(); !known {
		t.Error("the kept past isn't read in a wiki without a repository")
	}
	if wk.TaskFolderElsewhere("t-new", taskmodel.SharedOwner, false) {
		t.Error("a task restored into the main space can't take up its files in a wiki without a repository")
	}
}
