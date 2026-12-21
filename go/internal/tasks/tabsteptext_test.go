package tasks

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// tabStepTextPage: a page of tabStepTextWiki's, its embeds of before
// format 3.
const tabStepTextPage = "# Plans\n\n[[tasks: mine=1]]\n\n[[tasks: list=shop view=today labels=a,b]]\n\n[[tasks:]]\n\n`[[tasks: mine=1]]`\n"

// tabStepTextWiki: tabStepWiki's wiki with the page plans.md
// (tabStepTextPage), alice's private page with an embed of My tasks, and
// a task of #shop whose description shows #shop on Today, committed.
func tabStepTextWiki(t *testing.T) *Tasks {
	t.Helper()
	cn, _ := tabStepWiki(t)
	listsContentWriteWikiFiles(t, cn, "Pages", layouttest.Main+"/plans.md", tabStepTextPage,
		layouttest.Own("alice", "mine.md"), "[[tasks: mine=1 limit=2]]\n")
	path := cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "tasks.json")
	storeTasksByHand(t, cn, path, &access.Task{ID: "0a1b2c3d-0000-4000-8000-0000000000a1", Title: "Shop", List: "shop",
		Description: "See [[tasks: list=shop view=today]].", CreatedAt: "2026-01-01T10:00:00"})
	if err := storeCommit(t, cn, "", "By hand", path); err != nil {
		t.Fatal(err)
	}
	return cn
}

// tabStepTextOf: the text of the file at rel (in the wiki), as the store
// holds it.
func tabStepTextOf(t *testing.T, cn *Tasks, rel string) string {
	t.Helper()
	return storeFile(t, cn, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)))
}

// The step rewrites every page's and task's embeds as format 3 reads
// them, in its place's landing (the main space's with its registry,
// alice's with hers), code left alone; a second run writes nothing.
func TestTabStepRewritesPagesAndTasksOnce(t *testing.T) {
	t.Parallel()
	cn := tabStepTextWiki(t)
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	want := "# Plans\n\n[[tasks: list=mine]]\n\n[[tasks: list=shop view=Now]]\n\n[[tasks: view=Today]]\n\n`[[tasks: mine=1]]`\n"
	if got := tabStepTextOf(t, cn, layouttest.Main+"/plans.md"); got != want {
		t.Errorf("plans.md:\n%s\nwant\n%s", got, want)
	}
	if got := tabStepTextOf(t, cn, layouttest.Own("alice", "mine.md")); got != "[[tasks: list=mine]]\n" {
		t.Errorf("alice's page: %q", got)
	}
	tasks := storeFile(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "tasks.json"))
	if !strings.Contains(tasks, "See [[tasks: list=shop view=Now]].") {
		t.Errorf("the task file:\n%s", tasks)
	}
	subjects := tabStepSubjects(t, cn)
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	if got := tabStepSubjects(t, cn); len(got) != len(subjects) {
		t.Errorf("a second run committed: %q, before it %q", got, subjects)
	}
}

// A step cut off before alice's place landed rewrites her page at the
// next run, and leaves the main space's, rewritten, as it is.
func TestTabStepTextCutOffDoesTheRest(t *testing.T) {
	t.Parallel()
	cn := tabStepTextWiki(t)
	oldReg := tabStepText(cn, taskmodel.UserOwner("alice"))
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	plans := tabStepTextOf(t, cn, layouttest.Main+"/plans.md")
	tabStepWrite(t, cn, taskmodel.UserOwner("alice"), oldReg) // her place's landing not made
	listsContentWriteWikiFiles(t, cn, "By hand", layouttest.Own("alice", "mine.md"), "[[tasks: mine=1 limit=2]]\n")
	subjects := tabStepSubjects(t, cn)
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	if got := tabStepTextOf(t, cn, layouttest.Own("alice", "mine.md")); got != "[[tasks: list=mine]]\n" {
		t.Errorf("alice's page after the rest: %q", got)
	}
	if got := tabStepTextOf(t, cn, layouttest.Main+"/plans.md"); got != plans {
		t.Errorf("plans.md changed again:\n%s", got)
	}
	if got := tabStepSubjects(t, cn); len(got) != len(subjects)+1 {
		t.Errorf("the rest's commits: %q, before it %q", got, subjects)
	}
}

// A page that can't be read is left as it is and logged; the step does
// the rest and isn't stopped by it. Not parallel: it reads the log.
func TestTabStepSkipsAPageItCantRead(t *testing.T) {
	storeOnDiskOnly(t, "a page its mode makes unreadable")
	cn := tabStepTextWiki(t)
	path := filepath.Join(cn.Cfg.Data, layouttest.Main, "plans.md")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("the mode doesn't keep this user out")
	}
	var err error
	logged := stderrOf(t, func() { err = tabStepRun(t, cn) })
	if err != nil {
		t.Fatalf("the step stopped: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logged, "main/plans: can't be read") {
		t.Errorf("not logged: %q", logged)
	}
	if got := tabStepTextOf(t, cn, layouttest.Main+"/plans.md"); got != tabStepTextPage {
		t.Errorf("plans.md changed:\n%s", got)
	}
	if got := tabStepTextOf(t, cn, layouttest.Own("alice", "mine.md")); got != "[[tasks: list=mine]]\n" {
		t.Errorf("alice's page: %q", got)
	}
}

// The step's text rules as the step gives them: every embed a page
// renders is stepped, as web's renderMd finds them (past the front matter
// and code, each TasksRE match): one in an indented block, escaped, in an
// HTML comment, across lines, and one whose words hold a blank line.
func TestTabStepTextStepsWhatAPageRenders(t *testing.T) {
	t.Parallel()
	src := tabStepSources(map[access.Owner]*taskfiles.Registry{}, true)
	in := "Text\n\n    [[tasks: mine=1]]\n\n\\[[tasks: mine=1]]\n\n<!-- [[tasks: mine=1]] -->\n\n- [[tasks: mine=1\n  limit=2 tag=x]]\n\n[[tasks: mine=1\n\nlimit=2]] `[[tasks: mine=1]]`\n"
	want := "Text\n\n    [[tasks: list=mine]]\n\n\\[[tasks: list=mine]]\n\n<!-- [[tasks: list=mine]] -->\n\n- [[tasks: list=mine tag=x]]\n\n[[tasks: list=mine]] `[[tasks: mine=1]]`\n"
	if got := tasksyntax.StepTabsText(in, tasksyntax.TabStepHome{Lists: taskmodel.SharedOwner(), SeesMain: true}, src, ""); got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// tabStepVersionFiles: x1VersionFiles of the main space's history and, on
// git, of alice's too, her home's repository its own (the SQLite store
// keeps one history of both).
func tabStepVersionFiles(t *testing.T, cn *Tasks, prefix string) [][]string {
	t.Helper()
	out := x1VersionFiles(t, cn, prefix)
	if store.OpenerInUse() != nil {
		return out
	}
	home := layouttest.Own("alice")
	for _, sha := range strings.Fields(storetest.GitIn(t, cn.Store, home, "log", "--format=%H", "--grep=^"+prefix).Stdout) {
		out = append(out, strings.Fields(storeKeyRels(home, storetest.GitIn(t, cn.Store, home, "show", "--name-only", "--format=", sha).Stdout)))
	}
	return out
}

// Each place's pages land in its own commit: alice's private page with
// her registry, the main space's with its own and the task file.
func TestTabStepLandsEachPageInItsPlace(t *testing.T) {
	t.Parallel()
	cn := tabStepTextWiki(t)
	if err := tabStepRun(t, cn); err != nil {
		t.Fatal(err)
	}
	versions := tabStepVersionFiles(t, cn, commitwords.ViewsTabsGiven.Say())
	found, hers := 0, layouttest.Own("alice")+"/"
	for _, files := range versions {
		private := slices.ContainsFunc(files, func(f string) bool { return strings.HasPrefix(f, hers) })
		for _, f := range files {
			if strings.HasPrefix(f, hers) != private {
				t.Errorf("a commit of two places: %q", files)
				break
			}
		}
		if slices.Contains(files, layouttest.Own("alice", "mine.md")) || slices.Contains(files, layouttest.Main+"/plans.md") {
			found++
		}
	}
	if found != 2 {
		t.Errorf("the pages' commits: %q", versions)
	}
}

// A task file that can't be read (alice's) is left as it is and logged;
// the step does the rest. No list named all, whose rename reads every
// task file. Not parallel: it reads the log.
func TestTabStepSkipsATaskFileItCantRead(t *testing.T) {
	storeOnDiskOnly(t, "a task file its mode makes unreadable")
	cn := tabStepTextWiki(t)
	tabStepWrite(t, cn, taskmodel.SharedOwner(), `{"lists": [{"name": "shop", "labels": "Buy,Now", "limit": "3"}]}`)
	alice := taskmodel.UserOwner("alice")
	listsContentWriteTasks(t, cn, alice, &access.Task{ID: "0a1b2c3d-0000-4000-8000-0000000000a2", Title: "Mine",
		Description: "[[tasks: mine=1]]", CreatedAt: "2026-01-01T10:00:00"})
	path := cn.TaskFiles.OpenPath(alice)
	if err := storeCommit(t, cn, "", "By hand", path); err != nil {
		t.Fatal(err)
	}
	before := storeFile(t, cn, path)
	listsContentUnreadable(t, path)
	var err error
	logged := stderrOf(t, func() { err = tabStepRun(t, cn) })
	if err != nil {
		t.Fatalf("the step stopped: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(logged, "can't be read, its tasks' task views are left as they are") {
		t.Errorf("not logged: %q", logged)
	}
	if got := storeFile(t, cn, path); got != before {
		t.Errorf("the task file changed:\n%s", got)
	}
	if got := tabStepTextOf(t, cn, layouttest.Own("alice", "mine.md")); got != "[[tasks: list=mine]]\n" {
		t.Errorf("alice's page: %q", got)
	}
	if shop := storeFile(t, cn, cn.TaskFiles.PathIn(taskmodel.SharedOwner(), "shop", "tasks.json")); !strings.Contains(shop, "view=Now") {
		t.Errorf("the shop's task file:\n%s", shop)
	}
}

// A listing of the pages or of the task files that fails stops the step,
// nothing of the text written; the next start does it. No list named all,
// whose rename lists them too.
func TestTabStepStopsWhereAListingFails(t *testing.T) {
	storeOnDiskOnly(t, "a folder its mode makes unlistable")
	t.Parallel()
	for _, folder := range []string{layouttest.Main + "/notes", layouttest.ListDir(layouttest.Main, "shop")} {
		cn := tabStepTextWiki(t)
		tabStepWrite(t, cn, taskmodel.SharedOwner(), `{"lists": [{"name": "shop", "labels": "Buy,Now", "limit": "3"}]}`)
		listsContentWriteWikiFiles(t, cn, "Pages", layouttest.Main+"/notes/a.md", "A\n")
		dir := filepath.Join(cn.Cfg.Data, filepath.FromSlash(folder))
		listsContentUnreadable(t, dir)
		if err := tabStepRun(t, cn); err == nil || !strings.Contains(err.Error(), "can't be listed") {
			t.Errorf("%s unlistable: the step went on: %v", folder, err)
		}
		if err := os.Chmod(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := tabStepTextOf(t, cn, layouttest.Main+"/plans.md"); got != tabStepTextPage {
			t.Errorf("%s unlistable: plans.md changed:\n%s", folder, got)
		}
	}
}

// The step names the main space's tabs in the text of a place only where
// every reader of it sees the main space (Within, as a rename inside the
// main space re-points links), asked of the text's own place: with the
// main space narrowed to dev, in its own, dev's and alice's, not in ops'
// (vera), bob's private text nor the guide's, though its lists are the
// main space's.
func TestTabStepHomeSeesTheMainSpaceAsItsReaders(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	for _, c := range []struct {
		lists   access.Owner
		readers place.Place
		want    bool
	}{
		{taskmodel.SharedOwner(), cn.OwnerPlace(taskmodel.SharedOwner()), true},
		{taskmodel.SpaceOwner("dev"), cn.OwnerPlace(taskmodel.SpaceOwner("dev")), true},
		{taskmodel.UserOwner("alice"), cn.OwnerPlace(taskmodel.UserOwner("alice")), true},
		{taskmodel.SpaceOwner("ops"), cn.OwnerPlace(taskmodel.SpaceOwner("ops")), false},
		{taskmodel.UserOwner("bob"), cn.OwnerPlace(taskmodel.UserOwner("bob")), false},
		{cn.ListsHome("wiki-guide"), cn.PlaceOf("wiki-guide"), false},
	} {
		if got := cn.tabStepHome(c.lists, c.readers); got.SeesMain != c.want || got.Lists != c.lists {
			t.Errorf("%s in %+v: %+v, want SeesMain %v", c.lists, c.readers, got, c.want)
		}
	}
}
