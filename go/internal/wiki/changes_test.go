package wiki

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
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

// changesSay: the messages of user's Changes, one per line.
func changesSay(wk *Wiki, user string) string {
	var out []string
	for _, e := range must(wk.WikiChanges(access.AsUser(user), ChangesOf{}, 100)) {
		out = append(out, e.Msg)
	}
	return strings.Join(out, "\n")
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
