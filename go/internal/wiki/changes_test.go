package wiki

import (
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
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
		if got := history.CommitTrailers(c.via, c.source); got != c.want {
			t.Errorf("CommitTrailers(%q, %q) = %q, want %q", c.via, c.source, got, c.want)
		}
	}
	if got := history.WithTrailers("Update task", []string{"Task: a"}); got != "Update task\n\nTask: a" {
		t.Errorf("no trailers yet: %q", got)
	}
	if got := history.WithTrailers("Update task (MCP)\n\nAssistant: Claude", []string{"Task: a", "Task: b"}); got != "Update task (MCP)\n\nAssistant: Claude\nTask: a\nTask: b" {
		t.Errorf("after an assistant's: %q", got)
	}
	if got := history.WithTrailers("Update task", nil); got != "Update task" {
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
	commit("p.md", "Update p (MCP)"+history.CommitTrailers("", ""))
	commit("p.md", "Append to p: from the mail (MCP)"+history.CommitTrailers("Claude", "https://example.org/x"))
	commit("_tasks/tasks.json", history.WithTrailers("Update task", []string{"Task: 1"}))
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
	entries := must(wk.GitLogAll("", nil, 4, nil, nil))
	if len(entries) != 4 {
		t.Fatalf("%d commits", len(entries))
	}
	for i, e := range entries {
		got := seen{history.CommitWhat(e.Msg, e.CommitMark), e.Assistant, e.Via(), e.Source, e.ByAssistant()}
		if got != want[i] {
			t.Errorf("commit %d: %+v, want %+v", i, got, want[i])
		}
	}
	if !reflect.DeepEqual(entries[0].Tasks, []string{"1"}) || entries[1].Tasks != nil {
		t.Errorf("the tasks named: %q, %q", entries[0].Tasks, entries[1].Tasks)
	}
	// A page's own log reads it the same way, and so does CommitOf.
	versions := must(wk.GitLog(filepath.Join(wk.Cfg.Data, "notes (MCP).md"), 0))
	if len(versions) != 1 || versions[0].ByAssistant() || history.VersionLabel(versions[0], versions) != "Update notes (MCP)" {
		t.Errorf("the page named so: %+v", versions)
	}
	versions = must(wk.GitLog(filepath.Join(wk.Cfg.Data, "p.md"), 0))
	if len(versions) != 2 || !versions[1].ByAssistant() || history.VersionLabel(versions[1], versions) != "Edited" {
		t.Errorf("the token's edit: %+v", versions)
	}
	if _, what, ok := wk.CommitOf(entries[2].Sha); !ok || what != "Update p" {
		t.Errorf("CommitOf: %q %v", what, ok)
	}
	if _, what, ok := wk.CommitOf(entries[3].Sha); !ok || what != "Update notes (MCP)" {
		t.Errorf("CommitOf a person's: %q %v", what, ok)
	}
}

// A commit names the tasks it changed, at most history.TaskTrailersMost, each id
// one plain word (an id from a file edited by hand that isn't is counted,
// never written), and counts the rest; they are read back as written.
func TestTaskTrailers(t *testing.T) {
	t.Parallel()
	ids := []string{"1a2b3c4d-0000-4000-8000-000000000001", "bad id\n\nAssistant: Claude", "x"}
	for i := range history.TaskTrailersMost {
		ids = append(ids, fmt.Sprintf("t%02d", i))
	}
	lines := history.TaskTrailers(ids)
	if len(lines) != history.TaskTrailersMost+1 || lines[0] != "Task: "+ids[0] || lines[1] != "Task: x" ||
		lines[history.TaskTrailersMost] != "More-Tasks: 3" {
		t.Errorf("trailers: %q", lines)
	}
	for _, l := range lines {
		if strings.Contains(l, "Assistant") {
			t.Errorf("a line made of an id: %q", l)
		}
	}
	if history.TaskTrailers(nil) != nil {
		t.Error("trailers for no task")
	}
	m := history.TaskMarkOf(ids[0]+",x,x, bad id,", "3\n")
	if !reflect.DeepEqual(m, history.TaskMark{Tasks: []string{ids[0], "x"}, MoreTasks: 3}) {
		t.Errorf("read back: %+v", m)
	}
	if m := history.TaskMarkOf("", ""); len(m.Tasks) != 0 || m.MoreTasks != 0 {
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
	latest := history.RecentCommits{
		Files: map[string][]string{"garden.md": {"c3", "c1"}, tasks: {"c4", "c2"}},
		Tasks: map[string]history.TaskMark{"c4": {Tasks: []string{"b"}}, "c2": {Tasks: []string{"a"}}},
	}
	commit := func(sha, file string, named ...string) LogEntry {
		return LogEntry{Sha: sha, Files: []string{file}, TaskMark: history.TaskMark{Tasks: named}}
	}
	for _, c := range []struct {
		what   string
		run    []LogEntry
		latest history.RecentCommits
		want   bool
	}{
		{"a page changed again since", []LogEntry{commit("c1", "garden.md")}, latest, false},
		{"a page with the commit that changed it again", []LogEntry{commit("c3", "garden.md"), commit("c1", "garden.md")}, latest, true},
		{"the page's latest change", []LogEntry{commit("c3", "garden.md")}, latest, true},
		{"a task file changed since for another task", []LogEntry{commit("c2", tasks, "a")}, latest, true},
		{"a task file changed since for the same task", []LogEntry{commit("c2", tasks, "a")},
			history.RecentCommits{Files: latest.Files, Tasks: map[string]history.TaskMark{"c4": {Tasks: []string{"a"}}}}, false},
		{"a task file changed since by a commit that names not all it changed", []LogEntry{commit("c2", tasks, "a")},
			history.RecentCommits{Files: latest.Files, Tasks: map[string]history.TaskMark{"c4": {Tasks: []string{"b"}, MoreTasks: 3}}}, false},
		{"a file the latest commits don't have", []LogEntry{commit("c0", "shed.md")}, latest, false},
	} {
		if got := wk.UndoneTogether(c.run, c.latest); got != c.want {
			t.Errorf("%s: %v, want %v", c.what, got, c.want)
		}
	}
}

// changesSay: the messages of user's Changes, one per line.
func changesSay(wk *Wiki, user string) string {
	var out []string
	for _, e := range must(wk.WikiChanges(access.AsUser(user), ChangesOf{}, 100)) {
		out = append(out, e.Msg)
	}
	return strings.Join(out, "\n")
}

// One commit moving pages in two personal spaces, alice's two and a file
// and bob's three: each reads how many of their own moved, pages and
// files apart, never the other's (What a commit says to whom in
// docs/spec/rendering.md).
func TestMovedPagesAreCountedWhereTheReaderSees(t *testing.T) {
	t.Parallel()
	user := func(name string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n"
	}
	wk, _ := configWiki(t, user("alice")+user("bob"))
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Skip("no git")
	}
	at := func(rel string) string { return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)) }
	pages := []string{"spaces/~/alice/a.md", "spaces/~/alice/b.md", "spaces/~/alice/_assets/f.png", "spaces/~/bob/c.md", "spaces/~/bob/d.md", "spaces/~/bob/e.md"}
	var made, moved []string
	for _, rel := range pages {
		_ = os.MkdirAll(filepath.Dir(at(rel)), 0o777)
		if err := os.WriteFile(at(rel), []byte("# "+rel+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		made = append(made, at(rel))
	}
	if err := wk.GitCommit("alice", "Create pages", made...); err != nil {
		t.Fatal(err)
	}
	for _, rel := range pages {
		to := filepath.Join(filepath.Dir(at(rel)), "moved", filepath.Base(rel))
		_ = os.MkdirAll(filepath.Dir(to), 0o777)
		if err := os.Rename(at(rel), to); err != nil {
			t.Fatal(err)
		}
		moved = append(moved, at(rel), to)
	}
	if err := wk.GitCommit("alice", "Move pages", moved...); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"alice": "Move 2 pages and 1 file", "bob": "Move 3 pages"} {
		if said := strings.Split(changesSay(wk, name), "\n")[0]; said != want {
			t.Errorf("%s reads %q, want %q", name, said, want)
		}
	}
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
	_, asked := wk.DeleteListOp(access.AsUser("alice"), "private/hideout", "board", false, "", "")
	if _, err := wk.DeleteListOp(access.AsUser("alice"), "private/hideout", "board", false, askDigest(t, asked), ""); err != nil {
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
	if _, err := wk.CreateListOp(access.AsUser("alice"), "devboard", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	_, asked := wk.SetListPlaceOp(access.AsUser("alice"), "dev/devboard", "", "", "")
	if _, err := wk.SetListPlaceOp(access.AsUser("alice"), "dev/devboard", "", askDigest(t, asked), ""); err != nil {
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
	_, asked := wk.SetListPlaceOp(access.AsUser("alice"), "beds", "dev", "", "")
	if _, err := wk.SetListPlaceOp(access.AsUser("alice"), "beds", "dev", askDigest(t, asked), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.RenameListOp(access.AsUser("alice"), "dev/beds", "plots", ""); err != nil {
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
		if r := wk.RunGit("show", "--name-only", "--format=%s", "HEAD"); strings.Join(strings.Fields(r.Stdout), " ") != pin+" spaces/~/alice/_tasks/lists.json" {
			t.Errorf("the pin's commit:\n%s", r.Stdout)
		}
		for _, v := range []string{"HEAD~1", "HEAD"} {
			if _, err := wk.UndoChangesOp(access.AsUser("alice"), []string{strings.TrimSpace(wk.RunGit("rev-parse", v).Stdout)}, "", nil); err == nil {
				t.Errorf("the undo of %s's %s took a registry", op, v)
			}
		}
	}
	if _, err := wk.CreateListOp(access.AsUser("alice"), "board", false, true, "", ""); err != nil {
		t.Fatal(err)
	}
	apart("Create list #board", "Pin a new list")
	if _, err := wk.DeleteListOp(access.AsUser("alice"), "board", "", false, "", ""); err != nil {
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
	if err := wk.PinListOp(access.AsUser("bob"), "board", "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.RenameListOp(access.AsUser("alice"), "board", "plank", ""); err != nil {
		t.Fatal(err)
	}
	if r := wk.RunGit("show", "--name-only", "--format=%s", "HEAD~1"); !strings.HasPrefix(r.Stdout, "Rename list #board to #plank\n") || strings.Contains(r.Stdout, "spaces/") {
		t.Errorf("the list's commit:\n%s", r.Stdout)
	}
	if r := wk.RunGit("show", "--name-only", "--format=%s", "HEAD"); strings.Join(strings.Fields(r.Stdout), " ") != "Re-point links and pins to a renamed list spaces/~/bob/_tasks/lists.json" {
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
	_, asked := wk.SetListPlaceOp(access.AsUser("alice"), "beds", "dev", "", "")
	if _, err := wk.SetListPlaceOp(access.AsUser("alice"), "beds", "dev", askDigest(t, asked), ""); err != nil {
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
	ref, err := wk.CreateListOp(access.AsUser("alice"), "devboard", false, false, "dev", "")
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
		if _, err := wk.CreateTask(access.AsUser("alice"), data, "Create task"); err != nil {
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
	if _, err := wk.CreateListOp(access.AsUser("alice"), "devboard", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, wk, "alice", "In the space", false, "list", "dev/devboard")
	if _, err := wk.DeleteListOp(access.AsUser("alice"), "dev/devboard", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	mustList(t, wk, "bob", "board", false)
	newTestTask(t, wk, "bob", "In the main space", false, "list", "board")
	if _, err := wk.DeleteListOp(access.AsUser("bob"), "board", "", false, "", ""); err != nil {
		t.Fatal(err)
	}
	for _, owner := range []access.Owner{taskmodel.SharedOwner, taskmodel.SpaceOwner("dev")} {
		if wk.TaskFiles.ReadLists(owner).Find(tasksyntax.GeneralListName) == nil {
			t.Fatalf("no general of %q", owner)
		}
	}
	msg := "Create task in #general"
	for _, who := range []string{"alice", "bob"} {
		if got := wk.HideNames(access.AsUser(who), msg, nil); got != msg {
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
	ref, err := wk.CreateListOp(access.AsUser("alice"), "board", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	link := "# Plans\n\nSee [it](/tasks?list=" + ref + ").\n"
	writeWikiFiles(t, wk, "Plans", "plans.md", link, "spaces/dev/plans.md", link)
	before := changesSay(wk, "bob")
	if _, err := wk.RenameListOp(access.AsUser("alice"), ref, "plank", ""); err != nil {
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

// commitsChangesOneByOne: what CommitsChanges answered before it kept a
// set per commit, for TestThePastIsToldAlikeAskedOncePerPlace: each file
// looked for among those listed already.
func commitsChangesOneByOne(wk *Wiki, shas []string) map[string][]FileChange {
	out := map[string][]FileChange{}
	r := wk.RunGitIn(history.GitTimeout, strings.Join(shas, "\n")+"\n", "diff-tree", "--stdin", "--root", "-m", "-r", "--name-status", "--no-renames", "-z")
	parts := strings.Split(r.Stdout, "\x00")
	sha := ""
	for i := 0; i < len(parts); i++ {
		switch p := strings.TrimSpace(parts[i]); {
		case p == "":
		case history.ShaRE.MatchString(p) && len(p) >= 40:
			sha = p
		case i+1 < len(parts) && sha != "":
			if path := parts[i+1]; !slices.ContainsFunc(out[sha], func(c FileChange) bool { return c.Path == path }) {
				out[sha] = append(out[sha], FileChange{Path: path, Kind: p[0]})
			}
			i++
		}
	}
	return out
}

// pastWiki: a history of several spaces, as TestThePastIsToldAlikeAskedOncePerPlace
// reads it: alice in dev and ops, bob in ops, carol an admin in neither,
// vera a viewer in dev, dan in none; commits in the main space, each
// space and private places, one in all of them at once, a guide, an upload,
// tasks and a task's files, pages moved between places, a merge, the old
// layout's folders, files at places that are few people's or no one's
// (an ended space, one that can't be read, folders in another case,
// another's personal space), and one commit of 1,200 files across them all.
func pastWiki(t *testing.T) *Wiki {
	t.Helper()
	user := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := configWiki(t, user("alice", "groups = dev, ops\n")+user("bob", "groups = ops\n")+user("carol", "role = admin\n")+
		user("vera", "role = viewer\ngroups = dev\n")+user("dan", ""))
	wk.Cfg.Public = store.PublicView
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Skip("no git")
	}
	at := func(rel string) string { return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)) }
	write := func(msg string, rels ...string) {
		t.Helper()
		var paths []string
		for _, rel := range rels {
			if err := os.MkdirAll(filepath.Dir(at(rel)), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(at(rel), []byte("# "+rel+"\n\n"+msg+"\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			paths = append(paths, at(rel))
		}
		if err := wk.GitCommit("alice", msg, paths...); err != nil {
			t.Fatal(err)
		}
	}
	move := func(from, to string) {
		t.Helper()
		_ = os.MkdirAll(filepath.Dir(at(to)), 0o777)
		if err := os.Rename(at(from), at(to)); err != nil {
			t.Fatal(err)
		}
		if err := wk.GitCommit("alice", "Rename "+strings.TrimSuffix(from, ".md")+" to "+strings.TrimSuffix(to, ".md"), at(from), at(to)); err != nil {
			t.Fatal(err)
		}
	}
	write("Create private/alice/old", "private/alice/old.md")
	write("Create groups/dev/old", "groups/dev/old.md")
	write("Create plan", "plan.md")
	write("Create spaces/dev/plan", "spaces/dev/plan.md")
	write("Create spaces/ops/run", "spaces/ops/run.md")
	write("Create spaces/~/alice/diary", "spaces/~/alice/diary.md")
	write("Create spaces/~/bob/b", "spaces/~/bob/b.md")
	write("Update the guides", "AGENTS.md", "spaces/dev/AGENTS.md")
	write("Upload spaces/dev/_assets/chart.png", "spaces/dev/_assets/chart.png")
	write("Update task", "spaces/dev/_tasks/tasks.json", "spaces/dev/_tasks/files/t-dev/_assets/a.txt", "_tasks/files/t-main/_assets/b.txt")
	write("Update spaces/dev/plan, spaces/ops/run, spaces/~/alice/diary and plan",
		"spaces/dev/plan.md", "spaces/ops/run.md", "spaces/~/alice/diary.md", "plan.md")
	move("spaces/dev/plan.md", "spaces/ops/plan.md")
	move("spaces/~/alice/diary.md", "diary.md")
	move("spaces/ops/plan.md", "spaces/ops/plans/plan.md")
	// Files whose place shares a key with another's or is no one's: an
	// ended space, one whose file can't be read, one without a file, a
	// user there is none of, folders in another case, the old layout's
	// folder of a space there is, another's personal space with an
	// upload, a guide and a task's files in it.
	writeSpace(t, wk, "gone", "members = alice:owns\nended = yes\n")
	writeSpace(t, wk, "broken", "members = alice:owns\nbogus = 1\n")
	write("Create pages at places that are few people's", "spaces/gone/x.md", "spaces/broken/x.md", "spaces/nosuch/x.md",
		"spaces/~/ghost/x.md", "Spaces/Dev/x.md", "spaces/DEV/y.md", "private/Alice/x.md", "spaces/~/Bob/x.md", "groups/ops/x.md",
		"spaces/~/bob/_assets/up.png", "spaces/~/bob/AGENTS.md", "spaces/~/bob/_tasks/files/t-b/_assets/c.txt", "spaces/~/bob/_tasks/tasks.json")
	var many []string
	for i := range 1200 {
		many = append(many, []string{"import", "spaces/dev/import", "spaces/ops/import", "spaces/~/alice/import", "spaces/~/bob/import",
			"spaces/~/carol/import"}[i%6]+fmt.Sprintf("/p%04d.md", i))
	}
	write("Import 1,200 pages", append(many, "plan.md", "spaces/ops/run.md")...)
	// A merge: a commit on a side branch, one on main, then both joined.
	head := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
	write("Update spaces/ops/run", "spaces/ops/run.md")
	side := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
	wk.RunGit("reset", "-q", "--hard", head)
	write("Update spaces/dev/import/p0001", "spaces/dev/import/p0001.md")
	if r := wk.RunGit("merge", "-q", "--no-ff", "-m", "Merge", side); r.Code != 0 {
		t.Fatalf("the merge: %s", r.Stderr)
	}
	return wk
}

// noRel: entries without their "… ago", which says when it was asked: two
// askings a second apart must still compare as alike.
func noRel[T any](entries []T) []T {
	for i := range entries {
		v := reflect.ValueOf(&entries[i]).Elem()
		for v.Kind() == reflect.Pointer {
			v = v.Elem()
		}
		if f := v.FieldByName("Rel"); f.IsValid() && f.CanSet() {
			f.SetString("")
		}
	}
	return entries
}

// Who sees a file of the history is asked once per place for one request
// (PastSeer), which the files of a commit kept at one place share: every
// reader (in one space, in two, in none, a viewer, an admin, a visitor, a
// connection given two spaces) reads every commit's files, Changes (all,
// a space's, sharing) and every page's History exactly as when each file
// was asked on its own; and a commit's files are listed as before.
func TestThePastIsToldAlikeAskedOncePerPlace(t *testing.T) {
	t.Parallel()
	wk := pastWiki(t)
	shas := strings.Fields(wk.RunGit("rev-list", "--all").Stdout)
	changes := wk.CommitsChanges(shas)
	if want := commitsChangesOneByOne(wk, shas); !reflect.DeepEqual(changes, want) {
		t.Errorf("the commits' files: %v, want %v", changes, want)
	}
	pages := strings.Fields(wk.RunGit("log", "--format=", "--name-only", "--all", "--", "*.md").Stdout)
	slices.Sort(pages)
	pages = slices.Compact(pages)
	for name, a := range map[string]access.Asker{"alice": access.AsUser("alice"), "bob": access.AsUser("bob"), "carol": access.AsUser("carol"), "vera": access.AsUser("vera"),
		"dan": access.AsUser("dan"), "a visitor": access.AsUser(store.Visitor), "alice's connection": {Name: "alice", OnlySpaces: true, Spaces: []string{"dev", "ops"}}} {
		past, each := wk.PastSeer(a), &access.PastSeer{Ac: wk.Access, Seer: a}
		seen := 0
		for _, sha := range shas {
			for _, c := range changes[sha] {
				if got, want := past.At(c.Path, sha), wk.CanSeeInHistoryAt(a, c.Path, sha); got != want {
					t.Errorf("%s, %s at %.7s: %v, alone %v", name, c.Path, sha, got, want)
				} else if got {
					seen++
				}
			}
		}
		for _, of := range []ChangesOf{{}, {Under: "spaces/dev"}, {Under: "spaces/ops"}, {Sharing: true}} {
			if got, want := noRel(must(wk.WikiChanges(a, of, 100))), noRel(must(wk.ChangesSeen(each, of, 100))); !reflect.DeepEqual(got, want) {
				t.Errorf("%s, Changes of %+v:\n%+v\nwant\n%+v", name, of, got, want)
			}
		}
		for _, page := range pages {
			if got, want := noRel(must(wk.PageLog(a, filepath.Join(wk.Cfg.Data, page)))), noRel(must(wk.PageLogSeen(each, filepath.Join(wk.Cfg.Data, page)))); !reflect.DeepEqual(got, want) {
				t.Errorf("%s, History of %s:\n%+v\nwant\n%+v", name, page, got, want)
			}
		}
		if listed := len(must(wk.WikiChanges(a, ChangesOf{}, 100))); seen == 0 || listed == 0 {
			t.Errorf("%s sees %d files, %d commits listed", name, seen, listed)
		}
	}
}

// What a PastSeer asked once is asked anew once other settings are in
// effect: a request held up past DrainWait sees a change come in, and
// a reader taken out of a space mustn't go on being told its files from
// what was asked of the settings before, any more than when each file is
// asked alone.
func TestAPastSeerAsksAnewOnceTheSettingsChange(t *testing.T) {
	t.Parallel()
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("a")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("b")+"\n")
	past := wk.PastSeer(access.AsUser("alice"))
	if !past.At("spaces/dev/plan.md", "") {
		t.Fatal("alice, in dev, doesn't see spaces/dev/plan.md")
	}
	if err := wk.SetSpaceMembers("", "dev", []SpaceEntry{{Who: "bob", Role: people.SpaceOwns}}); err != nil {
		t.Fatal(err)
	}
	if wk.CanSeeInHistoryAt(access.AsUser("alice"), "spaces/dev/plan.md", "") {
		t.Fatal("alice still in dev once its list names bob alone")
	}
	if past.At("spaces/dev/plan.md", "") {
		t.Error("the PastSeer still tells alice spaces/dev/plan.md, from the settings before")
	}
}

// A list's name stays hidden when git can't show the registries it would
// be read from: a failing git is never read as "no lists there". Not
// parallel: failingGit changes PATH.
func TestAListNameStaysHiddenWhenGitCantShowItsRegistry(t *testing.T) {
	wk, sha, files, msg := registryFailopenWiki(t)
	hidden := access.MsgListChangedHidden.With().String()
	if got := wk.HideCommitNames(access.AsUser("bob"), sha, msg, files); got != hidden {
		t.Errorf("bob, git working: %q, want %q", got, hidden)
	}
	if got := wk.HideCommitNames(access.AsUser("alice"), sha, msg, files); got != msg {
		t.Errorf("alice (in dev), git working: %q, want %q", got, msg)
	}
	failingGit(t, "show")
	if got := wk.HideCommitNames(access.AsUser("bob"), sha, msg, files); got != hidden {
		t.Errorf("bob, git show failing: %q, want %q", got, hidden)
	}
	if got := wk.HideCommitNames(access.AsUser("alice"), sha, msg, files); got != msg {
		t.Errorf("alice, git show failing: %q, want %q (she sees dev)", got, msg)
	}
	failingGit(t, "")
	if got := wk.HideCommitNames(access.AsUser("bob"), sha, msg, files); got != hidden {
		t.Errorf("bob, every git failing: %q, want %q", got, hidden)
	}
}

// A registry whose object is gone from the repository (its blob, the tree
// of its folder, or the commit before) hides the list's name too: git
// answers each differently, none as "the commit has no registry".
func TestAListNameStaysHiddenWhenItsRegistryIsDamaged(t *testing.T) {
	for name, object := range map[string]func(sha, rel string) string{
		"blob":   func(sha, rel string) string { return sha + "^:" + rel },
		"tree":   func(sha, rel string) string { return sha + "^:" + path.Dir(rel) },
		"commit": func(sha, rel string) string { return sha + "^" },
	} {
		t.Run(name, func(t *testing.T) {
			wk, sha, files, msg := registryFailopenWiki(t)
			rel, _ := wk.WikiRel(wk.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev")))
			id := strings.TrimSpace(wk.RunGit("rev-parse", object(sha, rel)).Stdout)
			obj := filepath.Join(wk.Cfg.Data, ".git", "objects", id[:2], id[2:])
			if err := os.Remove(obj); err != nil {
				t.Fatalf("the registry's %s isn't a loose object: %v", name, err)
			}
			if got, hidden := wk.HideCommitNames(access.AsUser("bob"), sha, msg, files), access.MsgListChangedHidden.With().String(); got != hidden {
				t.Errorf("bob, registry before damaged: %q, want %q", got, hidden)
			}
			if got := wk.HideCommitNames(access.AsUser("alice"), sha, msg, files); got != msg {
				t.Errorf("alice (in dev): %q, want %q", got, msg)
			}
		})
	}
}

// A registry committed that doesn't parse hides a list's name from who
// doesn't see its space.
func TestAListNameStaysHiddenWhenItsRegistryDoesntParse(t *testing.T) {
	wk := importOpWiki(t)
	path := wk.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not json"), 0o666); err != nil {
		t.Fatal(err)
	}
	rel, _ := wk.WikiRel(path)
	msg := "Change list #secretboard"
	if r := wk.RunGit("add", "--", rel); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	if r := wk.RunGit("commit", "-qm", msg); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	sha := headSHA(t, wk)
	if got, hidden := wk.HideCommitNames(access.AsUser("bob"), sha, msg, []string{rel}), access.MsgListChangedHidden.With().String(); got != hidden {
		t.Errorf("bob, registry not JSON: %q, want %q", got, hidden)
	}
}

// A first commit has no before to read: a registry it holds still tells
// which lists it names, and a list not in it isn't hidden.
func TestAFirstCommitsRegistryIsReadWithoutABefore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	path := wk.TaskFiles.ListsPath(taskmodel.SpaceOwner("dev"))
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"lists":[{"name":"secretboard"}]}`), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	sha := headSHA(t, wk)
	if p := strings.TrimSpace(wk.RunGit("log", "-1", "--format=%P", sha).Stdout); p != "" {
		t.Fatalf("HEAD has parents %q, want a first commit", p)
	}
	rel, _ := wk.WikiRel(path)
	for _, c := range []struct{ msg, want string }{
		{"Add list #board", "Add list #board"},
		{"Add list #secretboard", access.MsgListChangedHidden.With().String()},
	} {
		for _, user := range []string{"alice", "bob"} {
			want := c.want
			if user == "alice" {
				want = c.msg
			}
			if got := wk.HideCommitNames(access.AsUser(user), sha, c.msg, []string{rel}); got != want {
				t.Errorf("%s, %q: %q, want %q", user, c.msg, got, want)
			}
		}
	}
}

// registryFailopenWiki: alice's list secretboard, made in dev with a task,
// deleted into main's board; the delete's commit, its files and message.
func registryFailopenWiki(t *testing.T) (*Wiki, string, []string, string) {
	t.Helper()
	wk := importOpWiki(t)
	ref, err := wk.CreateListOp(access.AsUser("alice"), "secretboard", false, false, "dev", "")
	if err != nil {
		t.Fatal(err)
	}
	mustList(t, wk, "alice", "board", false)
	newTestTask(t, wk, "alice", "Secret one", false, "list", ref)
	if _, asked := wk.DeleteListOp(access.AsUser("alice"), ref, "board", false, "", ""); asked != nil {
		if _, err := wk.DeleteListOp(access.AsUser("alice"), ref, "board", false, askDigest(t, asked), ""); err != nil {
			t.Fatal(err)
		}
	}
	sha := strings.TrimSpace(wk.RunGit("log", "-1", "--format=%H").Stdout)
	files := strings.Fields(wk.RunGit("diff-tree", "--no-commit-id", "--name-only", "-r", sha).Stdout)
	msg := "Delete list #secretboard"
	if got := strings.TrimSpace(wk.RunGit("log", "-1", "--format=%s").Stdout); got != msg {
		t.Fatalf("the last commit says %q, want %q", got, msg)
	}
	return wk, sha, files, msg
}

// Once every user is gone from the settings, the history still tells a
// commit's words only to who sees all its files: a reader who sees one page
// of a commit that also wrote alice's own folder reads it without them,
// as with users; Changes the same. And the search index's split follows
// the settings then too (placesKey never "").
func TestTheHistoryHidesWordsOnceTheUsersAreGone(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice")
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Skip("no git")
	}
	var paths []string
	for _, rel := range []string{"p.md", "spaces/~/alice/x.md"} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(p), 0o777)
		if err := os.WriteFile(p, []byte("# "+rel+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if err := wk.GitCommit("alice", "Write the quokkasecret plan", paths...); err != nil {
		t.Fatal(err)
	}
	wk.Settings().Users = nil
	if wk.placesKey() == "" {
		t.Error("placesKey without users: \"\", so a change of the settings splits nothing again")
	}
	for _, a := range []access.Asker{{}, access.AsUser("bob")} {
		log := must(wk.PageLog(a, filepath.Join(wk.Cfg.Data, "p.md")))
		if len(log) == 0 {
			t.Errorf("%q is told no history of p: the test asks nothing", a.Name)
		}
		for _, e := range log {
			if strings.Contains(e.Msg, "quokkasecret") {
				t.Errorf("%q reads p's history: %q", a.Name, e.Msg)
			}
		}
		for _, e := range must(wk.WikiChanges(a, ChangesOf{}, 10)) {
			if strings.Contains(e.Msg, "quokkasecret") {
				t.Errorf("%q reads Changes: %q", a.Name, e.Msg)
			}
		}
	}
	// Zonewiki itself, which may see all, still reads the words: the test asks something.
	if log := must(wk.GitLogAll("", nil, 4, nil, nil)); len(log) == 0 || !strings.Contains(log[0].Msg, "quokkasecret") {
		t.Fatalf("the commit: %+v", log)
	}
}

// Once every user is gone, sharing mode still names no task of a commit
// that is in no list (as with users a user's Inbox), nor one hidden.
func TestSharingNamesNoListlessTaskOnceTheUsersAreGone(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	withUsers(t, wk, "alice")
	loose := newTestTask(t, wk, "alice", "Loose one", false, "list", "") // alice's Inbox: in no list
	wk.Settings().Users = nil
	entries := []history.LogEntry{{Tasks: []string{loose.ID}}}
	for _, a := range []access.Asker{{}, access.AsUser("alice")} {
		if ct := wk.TasksOfChanges(a, entries, true); len(ct.Seen) != 0 {
			t.Errorf("%q in sharing mode is told %v", a.Name, ct.Seen)
		}
	}
}
