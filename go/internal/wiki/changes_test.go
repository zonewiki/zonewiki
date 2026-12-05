package wiki

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/taskmodel"
)

// Every commit an assistant writes carries the Assistant trailer, a token's
// too; a client can't name itself as a token, nor a source a second line.
func TestCommitTrailers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ via, source, want string }{
		{"", "", "\n\nAssistant: MCP token"},
		{"Claude", "", "\n\nAssistant: Claude"},
		{"Claude", "a mail\n\nAssistant: Gemini", "\n\nAssistant: Claude\nSource: a mail Assistant: Gemini"},
		{"mcp TOKEN", "", "\n\nAssistant: An MCP client"},
		{"An MCP client", " ", "\n\nAssistant: An MCP client"},
	} {
		if got := CommitTrailers(c.via, c.source); got != c.want {
			t.Errorf("CommitTrailers(%q, %q) = %q, want %q", c.via, c.source, got, c.want)
		}
	}
	if got := withTrailers("Update task", []string{"Task: a"}); got != "Update task\n\nTask: a" {
		t.Errorf("no trailers yet: %q", got)
	}
	if got := withTrailers("Update task (MCP)\n\nAssistant: Claude", []string{"Task: a", "Task: b"}); got != "Update task (MCP)\n\nAssistant: Claude\nTask: a\nTask: b" {
		t.Errorf("after an assistant's: %q", got)
	}
	if got := withTrailers("Update task", nil); got != "Update task" {
		t.Errorf("none: %q", got)
	}
}

// Whether an assistant wrote a commit is its trailer's to say, not its
// first line's: a page named "notes (MCP)" saved by a person is a person's
// change, and an assistant's keeps its mark for git log but not in Zonewiki.
func TestAnAssistantsCommitIsToldByItsTrailer(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	commit := func(rel, message string) {
		t.Helper()
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		old, _ := os.ReadFile(p)
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, append(old, rel+": more\n"...), 0o666); err != nil {
			t.Fatal(err)
		}
		if err := wk.GitCommit("", message, p); err != nil {
			t.Fatal(err)
		}
	}
	commit("notes (MCP).md", "Update notes (MCP)")
	commit("p.md", "Update p (MCP)"+CommitTrailers("", ""))
	commit("p.md", "Append to p: from the mail (MCP)"+CommitTrailers("Claude", "https://example.org/x"))
	commit("_tasks/tasks.json", withTrailers("Update task", []string{"Task: 1"}))
	type seen struct {
		what, assistant, via, source string
		by                           bool
	}
	want := []seen{
		{"Update task", "", "", "", false},
		{"Append to p: from the mail", "Claude", "Claude", "https://example.org/x", true},
		{"Update p", "MCP token", "", "", true},
		{"Update notes (MCP)", "", "", "", false},
	}
	entries := wk.GitLogAll("", nil, 4, nil, nil)
	if len(entries) != 4 {
		t.Fatalf("%d commits", len(entries))
	}
	for i, e := range entries {
		got := seen{CommitWhat(e.Msg, e.CommitMark), e.Assistant, e.Via(), e.Source, e.ByAssistant()}
		if got != want[i] {
			t.Errorf("commit %d: %+v, want %+v", i, got, want[i])
		}
	}
	if !reflect.DeepEqual(entries[0].Tasks, []string{"1"}) || entries[1].Tasks != nil {
		t.Errorf("the tasks named: %q, %q", entries[0].Tasks, entries[1].Tasks)
	}
	// A page's own log reads it the same way, and so does CommitOf.
	versions := wk.GitLog(filepath.Join(wk.Cfg.Data, "notes (MCP).md"), 0)
	if len(versions) != 1 || versions[0].ByAssistant() || VersionLabel(versions[0], versions) != "Update notes (MCP)" {
		t.Errorf("the page named so: %+v", versions)
	}
	versions = wk.GitLog(filepath.Join(wk.Cfg.Data, "p.md"), 0)
	if len(versions) != 2 || !versions[1].ByAssistant() || VersionLabel(versions[1], versions) != "Edited" {
		t.Errorf("the token's edit: %+v", versions)
	}
	if _, what, ok := wk.CommitOf(entries[2].Sha); !ok || what != "Update p" {
		t.Errorf("CommitOf: %q %v", what, ok)
	}
	if _, what, ok := wk.CommitOf(entries[3].Sha); !ok || what != "Update notes (MCP)" {
		t.Errorf("CommitOf a person's: %q %v", what, ok)
	}
}

// A commit names the tasks it changed, at most taskTrailersMost, each id
// one plain word (an id from a file edited by hand that isn't is counted,
// never written), and counts the rest; they are read back as written.
func TestTaskTrailers(t *testing.T) {
	t.Parallel()
	ids := []string{"1a2b3c4d-0000-4000-8000-000000000001", "bad id\n\nAssistant: Claude", "x"}
	for i := range taskTrailersMost {
		ids = append(ids, fmt.Sprintf("t%02d", i))
	}
	lines := taskTrailers(ids)
	if len(lines) != taskTrailersMost+1 || lines[0] != "Task: "+ids[0] || lines[1] != "Task: x" ||
		lines[taskTrailersMost] != "More-Tasks: 3" {
		t.Errorf("trailers: %q", lines)
	}
	for _, l := range lines {
		if strings.Contains(l, "Assistant") {
			t.Errorf("a line made of an id: %q", l)
		}
	}
	if taskTrailers(nil) != nil {
		t.Error("trailers for no task")
	}
	m := taskMarkOf(ids[0]+",x,x, bad id,", "3\n")
	if !reflect.DeepEqual(m, taskMark{Tasks: []string{ids[0], "x"}, MoreTasks: 3}) {
		t.Errorf("read back: %+v", m)
	}
	if m := taskMarkOf("", ""); len(m.Tasks) != 0 || m.MoreTasks != 0 {
		t.Errorf("none: %+v", m)
	}
}

// Whether commits are undone together is asked of the latest commits
// alone, with no git: a page changed again since by another commit is
// not, unless that commit is in the run too; a task file changed since by
// a commit that names other tasks, and every task it changed, is; one
// that names a task of the run, or not every task it changed, is not.
func TestWhatIsUndoneTogether(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	tasks := "_tasks/tasks.json"
	latest := recentCommits{
		Files: map[string][]string{"garden.md": {"c3", "c1"}, tasks: {"c4", "c2"}},
		tasks: map[string]taskMark{"c4": {Tasks: []string{"b"}}, "c2": {Tasks: []string{"a"}}},
	}
	commit := func(sha, file string, named ...string) LogEntry {
		return LogEntry{Sha: sha, Files: []string{file}, taskMark: taskMark{Tasks: named}}
	}
	for _, c := range []struct {
		what   string
		run    []LogEntry
		latest recentCommits
		want   bool
	}{
		{"a page changed again since", []LogEntry{commit("c1", "garden.md")}, latest, false},
		{"a page with the commit that changed it again", []LogEntry{commit("c3", "garden.md"), commit("c1", "garden.md")}, latest, true},
		{"the page's latest change", []LogEntry{commit("c3", "garden.md")}, latest, true},
		{"a task file changed since for another task", []LogEntry{commit("c2", tasks, "a")}, latest, true},
		{"a task file changed since for the same task", []LogEntry{commit("c2", tasks, "a")},
			recentCommits{Files: latest.Files, tasks: map[string]taskMark{"c4": {Tasks: []string{"a"}}}}, false},
		{"a task file changed since by a commit that names not all it changed", []LogEntry{commit("c2", tasks, "a")},
			recentCommits{Files: latest.Files, tasks: map[string]taskMark{"c4": {Tasks: []string{"b"}, MoreTasks: 3}}}, false},
		{"a file the latest commits don't have", []LogEntry{commit("c0", "shed.md")}, latest, false},
	} {
		if got := wk.undoneTogether(c.run, c.latest); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}

// changesSay: the messages of user's Changes, one per line.
func changesSay(wk *Wiki, user string) string {
	var out []string
	for _, e := range wk.WikiChanges(AsUser(user), ChangesOf{}, 100) {
		out = append(out, e.Msg)
	}
	return strings.Join(out, "\n")
}

// A private list deleted into a shared one, its tasks shared: the commit,
// which wrote the main space's tasks, is in everyone's Changes, and says
// the private list's name to its owner alone, not to one who has a
// private list of that name too.
func TestChangesHideAPrivateListDeletedIntoAShared(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	mustList(t, wk, "alice", "hideout", true)
	mustList(t, wk, "bob", "hideout", true)
	mustList(t, wk, "alice", "board", false)
	newTestTask(t, wk, "alice", "Private one", false, "list", "private/hideout")
	_, asked := wk.DeleteListOp(AsUser("alice"), "private/hideout", "board", false, "", "")
	if _, err := wk.DeleteListOp(AsUser("alice"), "private/hideout", "board", false, askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if said := changesSay(wk, "bob"); strings.Contains(said, "Delete") || !strings.Contains(said, "Change tasks") {
		t.Errorf("bob's Changes:\n%s", said)
	}
	if said := changesSay(wk, "alice"); !strings.Contains(said, "Delete list #hideout") {
		t.Errorf("alice's Changes:\n%s", said)
	}
}

// A space's list moved into the main space: who reads the main space sees
// the list now, but not the space's registry the commit wrote too, so he
// reads it in Zonewiki's words (commitSaid), not the commit's.
func TestChangesNameAListMovedOutOfASpace(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	if _, err := wk.CreateListOp(AsUser("alice"), "devboard", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	_, asked := wk.SetListPlaceOp(AsUser("alice"), "dev/devboard", "", "", "")
	if _, err := wk.SetListPlaceOp(AsUser("alice"), "dev/devboard", "", askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	said := changesSay(wk, "bob")
	if !strings.Contains(said, "Change tasks") || strings.Contains(said, "devboard") || strings.Contains(said, "dev") {
		t.Errorf("bob's Changes:\n%s", said)
	}
}

// A list moved into a space, and a new list of the main space given its
// old name: who reads the main space sees a list by that name, but not the
// one the move was about, and reads neither its name nor the space's.
func TestChangesHideAMoveIntoASpaceWhoseNameIsTakenAgain(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	mustList(t, wk, "alice", "beds", false)
	_, asked := wk.SetListPlaceOp(AsUser("alice"), "beds", "dev", "", "")
	if _, err := wk.SetListPlaceOp(AsUser("alice"), "beds", "dev", askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.RenameListOp(AsUser("alice"), "dev/beds", "plots", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, wk, "bob", "beds", false)
	said := changesSay(wk, "bob")
	if strings.Contains(said, "Move") || strings.Contains(said, "dev") || strings.Contains(said, "plots") || !strings.Contains(said, "Change tasks") {
		t.Errorf("bob's Changes:\n%s", said)
	}
}

// A list of the main space that alice makes pinned and deletes: each
// commit holds the main space's files alone, and her pin goes in and out
// of her own registry in Zonewiki's commit right after (listFilesApart),
// so the list's commits are named to everyone who saw the list, and the
// pin's to her alone. Undo takes neither (a registry is no change it
// undoes), so no undo leaves a pin without its list or the other way.
func TestChangesNameAListMadeAndDeletedApartFromItsOwnersPin(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	apart := func(op, pin string) {
		t.Helper()
		if r := wk.RunGit("show", "--name-only", "--format=%s", "HEAD~1"); !strings.HasPrefix(r.Stdout, op+"\n") || strings.Contains(r.Stdout, "spaces/") {
			t.Errorf("the list's commit:\n%s", r.Stdout)
		}
		if r := wk.RunGit("show", "--name-only", "--format=%s", "HEAD"); strings.Join(strings.Fields(r.Stdout), " ") != pin+" spaces/~alice/_tasks/lists.json" {
			t.Errorf("the pin's commit:\n%s", r.Stdout)
		}
		for _, v := range []string{"HEAD~1", "HEAD"} {
			if _, err := wk.UndoChangesOp(AsUser("alice"), []string{strings.TrimSpace(wk.RunGit("rev-parse", v).Stdout)}, "", nil); err == nil {
				t.Errorf("the undo of %s's %s took a registry", op, v)
			}
		}
	}
	if _, err := wk.CreateListOp(AsUser("alice"), "board", false, true, "", ""); err != nil {
		t.Fatal(err)
	}
	apart("Create list #board", "Pin a new list")
	if _, err := wk.DeleteListOp(AsUser("alice"), "board", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	apart("Delete list #board", "Unpin a deleted list")
	if said := changesSay(wk, "bob"); !strings.Contains(said, "Create list #board\nDelete list #board") && !strings.Contains(said, "Delete list #board\nCreate list #board") || strings.Contains(said, "pin") {
		t.Errorf("bob's Changes:\n%s", said)
	}
	if said := changesSay(wk, "alice"); !strings.Contains(said, "Unpin a deleted list") || !strings.Contains(said, "Pin a new list") {
		t.Errorf("alice's Changes:\n%s", said)
	}
}

// A list of the main space bob pinned, renamed by alice: her commit holds
// the main space's files alone, and bob's pin follows the new name in
// Zonewiki's commit of his own registry right after (listFilesApart).
func TestChangesNameARenamedListApartFromOthersPins(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	mustList(t, wk, "alice", "board", false)
	if err := wk.PinListOp(AsUser("bob"), "board", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.RenameListOp(AsUser("alice"), "board", "plank", ""); err != nil {
		t.Fatal(err)
	}
	if r := wk.RunGit("show", "--name-only", "--format=%s", "HEAD~1"); !strings.HasPrefix(r.Stdout, "Rename list #board to #plank\n") || strings.Contains(r.Stdout, "spaces/") {
		t.Errorf("the list's commit:\n%s", r.Stdout)
	}
	if r := wk.RunGit("show", "--name-only", "--format=%s", "HEAD"); strings.Join(strings.Fields(r.Stdout), " ") != "Re-point links and pins to a renamed list spaces/~bob/_tasks/lists.json" {
		t.Errorf("the pin's commit:\n%s", r.Stdout)
	}
	if said := changesSay(wk, "carol"); !strings.Contains(said, "Rename list #board to #plank") {
		t.Errorf("carol's Changes:\n%s", said)
	}
}

// A move of a list into a space reverted by hand (git revert; Undo refuses
// list changes) brings it back to the main space: the revert wrote the
// main registry with the list in it, but its message, quoting the move's,
// names the space, and is none Zonewiki writes for a list moved where the
// reader sees it.
func TestChangesHideARevertedMoveIntoASpace(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	mustList(t, wk, "alice", "beds", false)
	_, asked := wk.SetListPlaceOp(AsUser("alice"), "beds", "dev", "", "")
	if _, err := wk.SetListPlaceOp(AsUser("alice"), "beds", "dev", askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	sha := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
	if r := wk.RunGit("revert", "--no-edit", sha); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if said := changesSay(wk, "bob"); strings.Contains(said, "dev") || !strings.Contains(said, "Change tasks") {
		t.Errorf("bob, not in dev, reads:\n%s", said)
	}
}

// The wiki's first task, made in a list of dev and one in alice's Inbox:
// neither commit holds a file of the main space (its empty file of the
// tasks in no list is made by a write of its own tasks), so bob, in
// neither place, is told of no task write at all.
func TestChangesTellNoOneOutsideOfTheFirstTasksOfAPlace(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	ref, err := wk.CreateListOp(AsUser("alice"), "devboard", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	before := changesSay(wk, "bob")
	for _, list := range []string{ref, ""} {
		data := jsonobj.Obj{}
		data.Set("title", "Water the plants")
		if list != "" {
			data.Set("list", list)
		}
		if _, err := wk.CreateTask(AsUser("alice"), data, "Create task"); err != nil {
			t.Fatal(err)
		}
		if r := wk.RunGit("show", "--name-only", "--format=", "HEAD"); strings.Contains("\n"+r.Stdout, "\n_tasks/") {
			t.Errorf("the task's commit holds the main space's files:\n%s", r.Stdout)
		}
	}
	if said := changesSay(wk, "bob"); said != before {
		t.Errorf("bob, in neither place, reads:\n%s", said)
	}
}

// A name two places' lists have, each place's own general: a commit that
// names it is read whole by who sees either of them, as it may be about
// theirs.
func TestHideNamesAListNameOfTwoPlaces(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	if _, err := wk.CreateListOp(AsUser("alice"), "devboard", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, wk, "alice", "In the space", false, "list", "dev/devboard")
	if _, err := wk.DeleteListOp(AsUser("alice"), "dev/devboard", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, wk, "bob", "board", false)
	newTestTask(t, wk, "bob", "In the main space", false, "list", "board")
	if _, err := wk.DeleteListOp(AsUser("bob"), "board", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []Owner{taskmodel.SharedOwner, taskmodel.GroupOwner("dev")} {
		if wk.TaskFiles.ReadLists(owner).Find(GeneralListName) == nil {
			t.Fatalf("no general of %q", owner)
		}
	}
	msg := "Create task in #general"
	for _, who := range []string{"alice", "bob"} {
		if got := wk.HideNames(AsUser(who), msg, nil); got != msg {
			t.Errorf("%s reads %q", who, got)
		}
	}
}

// A list of dev renamed: a page of dev names it anew, a page of the main
// space, read by bob too, who isn't in dev, keeps the old address, and
// bob's Changes say nothing of it, not even Zonewiki's commit.
func TestARenamedListIsFollowedOnlyWhereAllReadersSeeIt(t *testing.T) {
	t.Parallel()
	wk := importOpWiki(t)
	ref, err := wk.CreateListOp(AsUser("alice"), "board", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	link := "# Plans\n\nSee [it](/tasks?list=" + ref + ").\n"
	writeWikiFiles(t, wk, "Plans", "plans.md", link, "spaces/dev/plans.md", link)
	before := changesSay(wk, "bob")
	if _, err := wk.RenameListOp(AsUser("alice"), ref, "plank", ""); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "plans.md")); got != link {
		t.Errorf("the main space's page reads:\n%s", got)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "spaces/dev/plans.md")); got != strings.Replace(link, ref, "dev/plank", 1) {
		t.Errorf("dev's page reads:\n%s", got)
	}
	if said := changesSay(wk, "bob"); said != before {
		t.Errorf("bob, not in dev, reads:\n%s", said)
	}
}
