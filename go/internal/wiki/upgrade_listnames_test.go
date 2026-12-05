// Tests of the upgrade to spaces (the upgrade_*.go files), which runs once
// per wiki, at the start that upgrades it, and is frozen but for fixes.

package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// writeWikiFiles writes each path's text (path, text, path, text …) into
// the wiki, and commits them when message is given.
func writeWikiFiles(t *testing.T, wk *Wiki, message string, files ...string) {
	t.Helper()
	var paths []string
	for i := 0; i+1 < len(files); i += 2 {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(files[i]))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(files[i+1]), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if message != "" {
		if err := wk.GitCommit("", message, paths...); err != nil {
			t.Fatal(err)
		}
	}
}

// The lists of listsLayoutWiki, and the pages that name them the way
// before addresses: the main space's shop, gifts and general; alice's own
// gifts (beside the shared one) and bob's own books; dev's devlist and its
// general (alice is in dev, bob isn't).
var formerListFiles = []string{
	"_tasks/lists.json", `{"lists": [{"name": "shop"}, {"name": "gifts"}, {"name": "general"}]}`,
	"groups/dev/_tasks/lists.json", `{"lists": [{"name": "devlist"}, {"name": "general"}]}`,
	"lists.md", "# Lists\n\n[[tasks: list=shop]]\n\n[[tasks: list=devlist]]\n\n[[tasks: list=gifts]]\n\n[[tasks: list=shared/gifts]]\n\n" +
		"[Gifts](/tasks?list=gifts), [Books](/tasks?list=books), [Dev](/tasks?list=devlist)\n\n```\n[[tasks: list=devlist]]\n```\n",
	"groups/dev/lists.md", "# Dev's\n\n[[tasks: list=devlist]]\n\n[[tasks: list=shop]]\n\n[[tasks: list=general]]\n\n[Dev](/tasks?list=devlist)\n",
	"private/alice/lists.md", "# Mine\n\n[[tasks: list=gifts]]\n\n[[tasks: list=shared/gifts]]\n\n[[tasks: list=shop]]\n\n[[tasks: list=devlist]]\n",
}

// The pins before addresses: alice's and bob's (in their own registries).
var formerPinFiles = []string{
	"private/alice/_tasks/lists.json", `{"lists": [{"name": "gifts"}], "pinned": ["gifts", "shop", "shared/gifts", "devlist"]}`,
	"private/bob/_tasks/lists.json", `{"lists": [{"name": "books"}], "pinned": ["books", "gifts"]}`,
}

// listsLayoutWiki: oldLayoutWiki with the lists and the pages and pins
// that name them the way before addresses, committed.
func listsLayoutWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := oldLayoutWiki(t)
	writeWikiFiles(t, wk, "Lists", append(slices.Clone(formerListFiles), formerPinFiles...)...)
	return wk
}

// What the pages of listsLayoutWiki say after the upgrade: each name the
// address that names to each reader what it named before, a name that
// named alice's own list on a link and the shared one to bob left as it
// is, and so is dev's list on the main page and on alice's own page: a
// made space's address is written into that space's texts alone, where a
// link to dev's list on dev's page says dev/devlist; code as it is.
var namedTexts = map[string]string{
	"lists.md": "# Lists\n\n[[tasks: list=shop]]\n\n[[tasks: list=devlist]]\n\n[[tasks: list=gifts]]\n\n[[tasks: list=gifts]]\n\n" +
		"[Gifts](/tasks?list=gifts), [Books](/tasks?list=private/books), [Dev](/tasks?list=devlist)\n\n```\n[[tasks: list=devlist]]\n```\n",
	"spaces/dev/lists.md":     "# Dev's\n\n[[tasks: list=devlist]]\n\n[[tasks: list=main/shop]]\n\n[[tasks: list=general]]\n\n[Dev](/tasks?list=dev/devlist)\n",
	"spaces/~/alice/lists.md": "# Mine\n\n[[tasks: list=gifts]]\n\n[[tasks: list=main/gifts]]\n\n[[tasks: list=main/shop]]\n\n[[tasks: list=devlist]]\n",
}

// shown: what each reader saw before the upgrade where a page names a list
// (the page; link: a /tasks?list= link, read where there is no page; the
// address as written after the upgrade): the list's address where there is
// no page, "" for none.
var shown = []struct {
	page       string
	link       bool
	ref        string
	alice, bob string
}{
	{"lists", false, "shop", "shop", "shop"},
	{"lists", false, "gifts", "gifts", "gifts"},
	{"lists", true, "private/books", "", "private/books"},
	{"spaces/dev/lists", false, "devlist", "dev/devlist", ""},
	{"spaces/dev/lists", false, "main/shop", "shop", ""},
	{"spaces/dev/lists", false, "general", "dev/general", ""},
	{"spaces/dev/lists", true, "dev/devlist", "dev/devlist", ""},
	{"spaces/~/alice/lists", false, "gifts", "private/gifts", ""},
	{"spaces/~/alice/lists", false, "main/gifts", "gifts", ""},
	{"spaces/~/alice/lists", false, "main/shop", "shop", ""},
}

// checkNamed: wk's pages say namedTexts, and each name on them shows each
// user who reads the page the list it showed them before (shown), and no
// other; the pins are named by their lists' addresses.
func checkNamed(t *testing.T, wk *Wiki) {
	t.Helper()
	for rel, want := range namedTexts {
		if got := fileText(t, filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); got != want {
			t.Errorf("%s:\n%s\nnot\n%s", rel, got, want)
		}
	}
	for _, c := range shown {
		for user, want := range map[string]string{"alice": c.alice, "bob": c.bob} {
			if !wk.CanSee(AsUser(user), c.page) {
				continue
			}
			lists := wk.TaskLists(AsUser(user))
			l, ok := wk.ListOnPage(c.ref, c.page, lists)
			if c.link {
				l, ok = ResolveList(c.ref, lists)
			}
			if got := map[bool]string{true: l.Ref}[ok]; got != want {
				t.Errorf("%s on %s shows %s %q, not %q", c.ref, c.page, user, got, want)
			}
		}
	}
	for user, want := range map[string][]string{"alice": {"private/gifts", "shop", "gifts", "dev/devlist"}, "bob": {"private/books", "gifts"}} {
		if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner(user)).Pinned; !slices.Equal(got, want) {
			t.Errorf("%s's pins: %q, not %q", user, got, want)
		}
	}
}

// The upgrade names every list on the pages and in the pins by the address
// that shows each reader what it showed them before, in the move's commit
// of the links; a name that showed alice her own list and bob the shared one
// stays, and its page is named for a look; a next start names nothing
// again.
func TestMoveToSpacesNamesListsByAddress(t *testing.T) {
	t.Parallel()
	wk := listsLayoutWiki(t)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	checkNamed(t, wk)
	if got := gitOut(wk, "log", "-1", "--format=%an|%s"); got != "Zonewiki|"+spacesLinksMessage {
		t.Errorf("the last commit: %s", got)
	}
	if got := gitOut(wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
		t.Errorf("not committed: %q", got)
	}
	head := gitOut(wk, "rev-parse", "HEAD")
	if _, err := startMove(t, wk); err != nil || gitOut(wk, "rev-parse", "HEAD") != head {
		t.Errorf("a later start named them again: %v", err)
	}
	checkNamed(t, wk)
}

// The dry run says how many pages and pins the upgrade names the lists on,
// and which page it leaves for a look.
func TestMoveToSpacesDryRunNamesLists(t *testing.T) {
	t.Parallel()
	wk := listsLayoutWiki(t)
	before := wikiFiles(t, wk)
	lines, err := wk.SpacesMoveDryRun()
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(lines, "\n")
	for _, want := range []string{"It names the task lists by their addresses on 3 pages: lists.md, spaces/dev/lists.md, spaces/~/alice/lists.md.",
		"It names 4 pins of 2 users by their lists' addresses: alice, bob.",
		"LOOK: it leaves as they are the list names on 2 pages or tasks that named another list to each reader, " +
			"or a made space's list outside that space, where its address isn't written: lists.md, spaces/~/alice/lists.md."} {
		if !strings.Contains(said, want) {
			t.Errorf("the dry run doesn't say %q:\n%s", want, said)
		}
	}
	sameFiles(t, before, wikiFiles(t, wk))
}

// A start killed after any step of a move that names lists goes on to what
// one that wasn't killed makes.
func TestMoveToSpacesNamesListsAfterAKill(t *testing.T) {
	t.Parallel()
	whole := listsLayoutWiki(t)
	if _, err := startMove(t, whole); err != nil {
		t.Fatal(err)
	}
	for k := 0; k <= len(whole.spacesSteps(&spacesMove{})); k++ {
		t.Run(strconv.Itoa(k)+" steps", func(t *testing.T) {
			wk := listsLayoutWiki(t)
			m := beginMove(t, wk)
			for i, step := range wk.spacesSteps(m)[:k] {
				if err := step(); err != nil {
					t.Fatalf("step %d: %v", i, err)
				}
			}
			if _, err := startMove(t, wk); err != nil {
				t.Fatal(err)
			}
			sameAsWhole(t, wk, whole)
			checkNamed(t, wk)
		})
	}
}

// A list's file that can't be read (a folder where it is) stops the start
// before anything is changed, as a page that can't be read does: but for
// the spaces' files in .zone/, which a start writes first.
func TestMoveToSpacesListFileUnreadable(t *testing.T) {
	t.Parallel()
	wk := listsLayoutWiki(t)
	reg := filepath.Join(wk.Cfg.Data, "groups", "dev", "_tasks", "lists.json")
	if err := os.Remove(reg); err != nil || os.Mkdir(reg, 0o777) != nil || os.WriteFile(filepath.Join(reg, "x"), nil, 0o666) != nil {
		t.Fatal("a folder where the registry was")
	}
	before := wikiFiles(t, wk)
	if _, err := startMove(t, wk); err == nil || !strings.Contains(err.Error(), "list's file can't be read") {
		t.Fatalf("the start: %v", err)
	}
	for k, v := range wikiFiles(t, wk) {
		if before[k] != v && !strings.HasPrefix(k, ".zone/") {
			t.Errorf("%s changed", k)
		}
	}
}

// A move whose journal an earlier build wrote (no list names in it), which
// this build resumes, finishes as the journal says and names no list: the
// pages and the pins keep their names (a development wiki of this branch,
// mended by hand).
func TestMoveJournalOfAnEarlierBuildNamesNothing(t *testing.T) {
	t.Parallel()
	wk := listsLayoutWiki(t)
	m, err := wk.planSpacesMove(wk.Settings(), 1)
	if err != nil {
		t.Fatal(err)
	}
	m.Upgrade = false // so newTexts names nothing, as an earlier build's
	if wk.writeSpaceFiles(m) != nil || m.newTexts(wk) != nil || wk.saveFormerDrafts(m) != nil {
		t.Fatal("the earlier build's beginning")
	}
	m.Upgrade = true
	if err := wk.writeSpacesJournal(m); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if Exists(wk.spacesJournal()) || gitOut(wk, "log", "-1", "--format=%an|%s") != "Zonewiki|"+spacesLinksMessage {
		t.Fatalf("the move isn't finished: %s", gitOut(wk, "log", "-1", "--format=%an|%s"))
	}
	for rel, want := range map[string]string{"lists.md": formerListFiles[5], "spaces/~/alice/lists.md": formerListFiles[9]} {
		if got := fileText(t, filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); got != want {
			t.Errorf("%s:\n%s\nnot as it was:\n%s", rel, got, want)
		}
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, []string{"gifts", "shop", "shared/gifts", "devlist"}) {
		t.Errorf("alice's pins: %q", got)
	}
}

// lookAfterMove: the pages and tasks the dry run of listsLayoutWiki's move
// names for a look, asked of a copy of the plan (wk moved already: its
// journal is gone, so the plan is made again on a fresh wiki).
func lookAfterMove(t *testing.T, _ *Wiki) []string {
	t.Helper()
	fresh := listsLayoutWiki(t)
	m, err := fresh.planSpacesMove(fresh.Settings(), 1)
	if err != nil || m.newTexts(fresh) != nil {
		t.Fatal(err)
	}
	return m.Look
}

// A move in a wiki in format 2 (made so, its host having private/ moved
// with spaces-move-due) names nothing: its names are addresses, so alice's
// pin of the main space's gifts and dev's page's shop (dev's, which dev
// hasn't made yet) stay as they are.
func TestMoveToSpacesInFormat2NamesNothing(t *testing.T) {
	t.Parallel()
	wk := layoutWiki(t, "2")
	if err := wk.writeMainSpaceAtStart("", true); err != nil {
		t.Fatal(err)
	}
	writeWikiFiles(t, wk, "Lists",
		"_tasks/lists.json", `{"lists": [{"name": "shop"}, {"name": "gifts"}]}`,
		"spaces/dev/_tasks/lists.json", `{"lists": [{"name": "devlist"}]}`,
		"spaces/~/alice/_tasks/lists.json", `{"lists": [{"name": "gifts"}], "pinned": ["gifts", "private/gifts"]}`,
		"spaces/dev/lists.md", "# Dev's\n\n[[tasks: list=shop]]\n")
	writeWikiFiles(t, wk, "", "private/alice/diary.md", "# Diary\n")
	if err := os.WriteFile(wk.spacesDue(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil || !Exists(filepath.Join(wk.Cfg.Data, "spaces/~/alice/diary.md")) {
		t.Fatalf("the move: %v", err)
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, []string{"gifts", "private/gifts"}) {
		t.Errorf("alice's pins: %q, not [gifts private/gifts]", got)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "spaces/dev/lists.md")); got != "# Dev's\n\n[[tasks: list=shop]]\n" {
		t.Errorf("dev's page: %q", got)
	}
}

// A link to /tasks?list=gifts in the notes of alice's private task, which
// opened her own gifts, opens them after the move too (private/gifts); the
// dry run counts the task.
func TestMoveToSpacesNamesListsInTasks(t *testing.T) {
	t.Parallel()
	wk := listsLayoutWiki(t)
	p := filepath.Join(wk.Cfg.Data, "private", "alice", "_tasks", "tasks.json")
	tasks, err := taskfiles.ReadStrict(p)
	if err != nil {
		t.Fatal(err)
	}
	tasks = append(tasks, &Task{ID: "t-link", Title: "Buy", Description: "From [my gifts](/tasks?list=gifts)", List: "gifts",
		CreatedAt: "2026-01-02T10:00:00"})
	if err := taskfiles.Write(p, tasks); err != nil {
		t.Fatal(err)
	}
	if err := wk.GitCommit("", "Task", p); err != nil {
		t.Fatal(err)
	}
	if lines, err := wk.SpacesMoveDryRun(); err != nil || !strings.Contains(strings.Join(lines, "\n"), "in the text of 1 tasks") {
		t.Errorf("the dry run: %v %q", err, lines)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	moved, err := taskfiles.ReadStrict(filepath.Join(wk.Cfg.Data, "spaces", "~", "alice", "_tasks", "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range moved {
		if task.ID != "t-link" {
			continue
		}
		ref := strings.TrimSuffix(strings.SplitN(task.Description, "list=", 2)[1], ")")
		l, ok := ResolveList(ref, wk.TaskLists(AsUser("alice")))
		if !ok || l.Ref != "private/gifts" {
			t.Errorf("the link in alice's task (%q) opens %q for her, not her own gifts", task.Description, l.Ref)
		}
	}
}

// The move writes no made space's address outside that space: lists.md and
// alice's own page name dev's devlist, and dev/devlist would tell whoever
// reads them, now or later, of the space and its list. The names stay, for
// a look.
func TestMoveToSpacesNamesNoSpaceOutsideIt(t *testing.T) {
	t.Parallel()
	wk := listsLayoutWiki(t)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	bob := AsUser("bob")
	if !wk.CanSee(bob, "lists") || wk.CanSee(bob, "spaces/dev/lists") {
		t.Fatal("bob reads lists and isn't in dev")
	}
	before := formerListFiles[5] // lists.md before
	after := fileText(t, filepath.Join(wk.Cfg.Data, "lists.md"))
	if !strings.Contains(before, "dev/") && strings.Contains(after, "dev/devlist") {
		t.Errorf("the upgrade wrote dev's name and list into a page bob reads:\n%s", after)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "spaces/~/alice/lists.md")); strings.Contains(got, "dev/") {
		t.Errorf("the upgrade wrote dev's name into alice's own page:\n%s", got)
	}
	if look := lookAfterMove(t, wk); !slices.Contains(look, "lists.md") || !slices.Contains(look, "spaces/~/alice/lists.md") {
		t.Errorf("not named for a look: %q", look)
	}
}

// The move after a wiki of an earlier format without users had its first
// users come (usersCame: format 2 at once, the move due) names nothing:
// without users there were no private or group lists, so its names meant
// the main space's lists, as they do now.
func TestMoveToSpacesAfterUsersCameNamesNothing(t *testing.T) {
	t.Parallel()
	wk := listsLayoutWiki(t)
	users := wk.Settings().Users
	wk.Settings().Users = nil
	wk.usersCame(&Settings{}, &Settings{Users: users}, nil)
	wk.Settings().Users = users
	if !Exists(wk.spacesDue()) || fileText(t, wk.formatPath()) != "2\n" {
		t.Fatal("setup: the move isn't due in format 2")
	}
	if lines, err := wk.SpacesMoveDryRun(); err != nil || strings.Contains(strings.Join(lines, "\n"), "It names") {
		t.Errorf("the dry run: %v\n%s", err, strings.Join(lines, "\n"))
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"lists.md": formerListFiles[5], "spaces/~/alice/lists.md": formerListFiles[9]} {
		if got := fileText(t, filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); got != want {
			t.Errorf("%s:\n%s\nnot as it was:\n%s", rel, got, want)
		}
	}
}

// formerWiki: a wiki of format 1 with users from cfg ("password = x" each),
// the shared lists shop and gifts, dev's devlist, and a shared page
// embedding devlist (dev's list to who is in dev), and files, committed.
func formerWiki(t *testing.T, cfg string, files ...string) *Wiki {
	t.Helper()
	wk, _ := configWiki(t, strings.ReplaceAll(cfg, "password = x", "password = "+HashPassword("pw")))
	if err := os.RemoveAll(wk.StatePath(spaceFilesDir)); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(wk.StatePath(spacesLogName))
	wk.takeSpacesNow()
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	writeWikiFiles(t, wk, "Lists", append([]string{".zone-format", "1\n",
		"_tasks/lists.json", `{"lists": [{"name": "shop"}, {"name": "gifts"}]}`,
		"groups/dev/_tasks/lists.json", `{"lists": [{"name": "devlist"}]}`,
		"groups/dev/index.md", "# Dev\n",
		"lists.md", "# Lists\n\n[[tasks: list=devlist]]\n"}, files...)...)
	return wk
}

// Both users of formerWiki in dev.
const bothInDev = "[user alice]\npassword = x\ngroups = dev\n[user bob]\npassword = x\ngroups = dev\n"

// A shared page read by users who are all in dev keeps its name of dev's
// devlist, for a look: who reads it later (a user who comes, one who
// leaves dev, a visitor once the wiki is public) isn't asked.
func TestMoveToSpacesNamesNoSpaceOnASharedPageOfItsMembers(t *testing.T) {
	t.Parallel()
	wk := formerWiki(t, bothInDev)
	m, err := wk.planSpacesMove(wk.Settings(), 1)
	if err != nil || m.newTexts(wk) != nil || !slices.Contains(m.Look, "lists.md") {
		t.Errorf("lists.md isn't named for a look: %v %q", err, m.Look)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "lists.md")); got != "# Lists\n\n[[tasks: list=devlist]]\n" {
		t.Errorf("lists.md:\n%s", got)
	}
}

// A link to dev's devlist in a task of dev's says dev/devlist (a link is
// read where there is no page); the same link in a shared task stays, for
// a look, though every user is in dev.
func TestMoveToSpacesNamesASpaceInItsOwnTasks(t *testing.T) {
	t.Parallel()
	wk := formerWiki(t, bothInDev)
	link := "See [devlist](/tasks?list=devlist)"
	for _, rel := range []string{"groups/dev/_tasks/tasks.json", "_tasks/tasks.json"} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		id := map[bool]string{true: "t-dev", false: "t-shared"}[strings.HasPrefix(rel, "groups")]
		if taskfiles.Write(p, []*Task{{ID: id, Title: "Look", Description: link, CreatedAt: "2026-01-02T10:00:00"}}) != nil || wk.GitCommit("", "Task", p) != nil {
			t.Fatal("task")
		}
	}
	m, err := wk.planSpacesMove(wk.Settings(), 1)
	if err != nil || m.newTexts(wk) != nil || !slices.Contains(m.Look, "the task t-shared") || slices.Contains(m.Look, "the task t-dev") {
		t.Errorf("the look: %v %q", err, m.Look)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"spaces/dev/_tasks/tasks.json": "See [devlist](/tasks?list=dev/devlist)", "_tasks/tasks.json": link} {
		got, err := taskfiles.ReadStrict(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
		if err != nil || len(got) != 1 || got[0].Description != want {
			t.Errorf("%s: %v %+v, not %q", rel, err, got, want)
		}
	}
}

// A pin of dev's devlist is its user's alone: a member's says dev/devlist,
// and a non-member's, which named no list before, stays.
func TestMoveToSpacesNamesAMembersPin(t *testing.T) {
	t.Parallel()
	wk := formerWiki(t, "[user alice]\npassword = x\ngroups = dev\n[user bob]\npassword = x\n",
		"private/alice/_tasks/lists.json", `{"lists": [], "pinned": ["devlist"]}`, "private/alice/index.md", "# Mine\n",
		"private/bob/_tasks/lists.json", `{"lists": [], "pinned": ["devlist"]}`, "private/bob/index.md", "# Mine\n")
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	for user, want := range map[string][]string{"alice": {"dev/devlist"}, "bob": {"devlist"}} {
		if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner(user)).Pinned; !slices.Equal(got, want) {
			t.Errorf("%s's pins: %q, not %q", user, got, want)
		}
	}
}

// A wiki where only a task's link names a list the old way (no page, no
// pin) has it named by the move too, and the dry run counts it.
func TestMoveToSpacesNamesTasksAlone(t *testing.T) {
	t.Parallel()
	wk := formerWiki(t, "[user alice]\npassword = x\ngroups = dev\n[user bob]\npassword = x\n",
		"private/alice/_tasks/lists.json", `{"lists": [{"name": "gifts"}]}`, "private/alice/index.md", "# Mine\n")
	writeWikiFiles(t, wk, "Page", "lists.md", "# Lists\n")
	p := filepath.Join(wk.Cfg.Data, "private", "alice", "_tasks", "tasks.json")
	tasks := []*Task{{ID: "t-link", Title: "Buy", Description: "From [my gifts](/tasks?list=gifts)", List: "gifts", CreatedAt: "2026-01-02T10:00:00"}}
	if taskfiles.Write(p, tasks) != nil || wk.GitCommit("", "Task", p) != nil {
		t.Fatal("task")
	}
	if lines, err := wk.SpacesMoveDryRun(); err != nil || !strings.Contains(strings.Join(lines, "\n"), "in the text of 1 tasks") ||
		strings.Contains(strings.Join(lines, "\n"), "It names the task lists by their addresses on") {
		t.Errorf("the dry run: %v\n%s", err, strings.Join(lines, "\n"))
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	got, err := taskfiles.ReadStrict(filepath.Join(wk.Cfg.Data, "spaces", "~", "alice", "_tasks", "tasks.json"))
	if err != nil || len(got) != 1 {
		t.Fatal(err)
	}
	if !strings.Contains(got[0].Description, "list=private/gifts") {
		t.Errorf("alice's task keeps %q: her link now opens the main space's gifts", got[0].Description)
	}
	if st := gitOut(wk, "status", "--porcelain"); st != "" {
		t.Errorf("not committed: %s", st)
	}
}

// listNameSaid: the dry run's lines of the list names (It names …, LOOK: …).
func listNameSaid(t *testing.T, wk *Wiki) []string {
	t.Helper()
	lines, err := wk.SpacesMoveDryRun()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, l := range lines {
		if strings.HasPrefix(l, "It names") || strings.HasPrefix(l, "LOOK:") {
			out = append(out, l)
		}
	}
	return out
}

// A group's owner who isn't in the group saw none of its lists before the
// upgrade: bob's pin of gifts showed him the shared gifts, not dev's, and
// does after it (the move makes him an owner of dev's space, which
// doesn't make dev's gifts what his pin named). The dry run says what the
// start does.
func TestMoveToSpacesNamesByWhatAnOwnerSawBefore(t *testing.T) {
	t.Parallel()
	wk := formerWiki(t, "[user alice]\npassword = x\ngroups = dev\n[user bob]\npassword = x\n[group dev]\nowners = bob\n",
		"groups/dev/_tasks/lists.json", `{"lists": [{"name": "devlist"}, {"name": "gifts"}]}`,
		"private/bob/_tasks/lists.json", `{"lists": [], "pinned": ["gifts"]}`, "private/bob/index.md", "# Mine\n")
	said := listNameSaid(t, wk)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if !wk.CanSee(AsUser("bob"), "spaces/dev/index") {
		t.Fatal("setup: bob isn't in dev's space after the move")
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("bob")).Pinned; !slices.Equal(got, []string{"gifts"}) {
		t.Errorf("bob's pin of the shared gifts says %q: it shows him dev's gifts now", got)
	}
	if slices.ContainsFunc(said, func(l string) bool { return strings.Contains(l, "pins") }) {
		t.Errorf("the dry run names pins the start leaves: %q", said)
	}
}

// A disabled user reads no page now, in the dry run as in the start: a
// link on a shared page that named alice's own gifts (alice disabled) and
// the shared ones to bob is named by bob's alone in both, and the dry run
// says what the start does.
func TestMoveToSpacesDryRunCountsReadersAsTheStart(t *testing.T) {
	t.Parallel()
	wk := formerWiki(t, "[user alice]\npassword = x\ndisabled = yes\n[user bob]\npassword = x\n",
		"private/alice/_tasks/lists.json", `{"lists": [{"name": "gifts"}]}`, "private/alice/index.md", "# Mine\n",
		"links.md", "# Links\n\n[Gifts](/tasks?list=gifts)\n")
	said := listNameSaid(t, wk)
	m := beginMove(t, wk)
	if slices.Contains(m.Look, "links.md") {
		t.Fatalf("setup: the start names links.md for a look, a disabled user counted: %q", m.Look)
	}
	if slices.ContainsFunc(said, func(l string) bool { return strings.Contains(l, "links.md") }) {
		t.Errorf("the dry run names links.md, the start doesn't: %q", said)
	}
}

// A group's owner outside it reads its space's pages after the move, in
// the dry run as in the start: an embed of gifts on dev's page named dev's
// gifts to alice, in dev, and none of dev's to bob, its owner, so the page
// is named for a look in both.
func TestMoveToSpacesDryRunCountsAnOwnerAsTheStart(t *testing.T) {
	t.Parallel()
	wk := formerWiki(t, "[user alice]\npassword = x\ngroups = dev\n[user bob]\npassword = x\n[group dev]\nowners = bob\n",
		"groups/dev/_tasks/lists.json", `{"lists": [{"name": "devlist"}, {"name": "gifts"}]}`,
		"groups/dev/gifts.md", "# Gifts\n\n[[tasks: list=gifts]]\n")
	said := listNameSaid(t, wk)
	m := beginMove(t, wk)
	if !slices.Contains(m.Look, "spaces/dev/gifts.md") {
		t.Fatalf("setup: the start doesn't name dev's page for a look: %q", m.Look)
	}
	if !slices.ContainsFunc(said, func(l string) bool { return strings.Contains(l, "spaces/dev/gifts.md") }) {
		t.Errorf("the dry run doesn't name spaces/dev/gifts.md, the start does: %q", said)
	}
}

// A task in two spaces' files (a move between them that stopped half-way
// leaves it in both) is named in each by that space's rule: the copy in
// dev's file says dev/devlist, the one in the main space's keeps devlist,
// so no made space's name is written into a file outside the space.
func TestMoveToSpacesNamesATaskInTwoSpacesEachByItsOwn(t *testing.T) {
	t.Parallel()
	wk := formerWiki(t, bothInDev)
	link := "See [devlist](/tasks?list=devlist)"
	for _, rel := range []string{"groups/dev/_tasks/tasks.json", "_tasks/tasks.json"} {
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if taskfiles.Write(p, []*Task{{ID: "t-both", Title: "Look", Description: link, CreatedAt: "2026-01-02T10:00:00"}}) != nil || wk.GitCommit("", "Task", p) != nil {
			t.Fatal("task")
		}
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	for rel, want := range map[string]string{"spaces/dev/_tasks/tasks.json": "See [devlist](/tasks?list=dev/devlist)", "_tasks/tasks.json": link} {
		got, err := taskfiles.ReadStrict(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
		if err != nil || len(got) != 1 || got[0].Description != want {
			t.Errorf("%s: %v %+v, not %q", rel, err, got, want)
		}
	}
}

// Before spaces a group's general was named general, as every list was by
// its name alone, and a member's general was their group's (a group's
// lists before the shared ones; the release before spaces, TaskLists): the
// shared page that embeds general showed alice, in dev, dev's general and
// bob the main space's, so it is left for a look, and alice's pin of
// general names dev's general after the upgrade, as it did before.
func TestMoveToSpacesNamesAGroupsGeneralAsBeforeSpaces(t *testing.T) {
	t.Parallel()
	wk := formerWiki(t, "[user alice]\npassword = x\ngroups = dev\n[user bob]\npassword = x\n",
		"_tasks/lists.json", `{"lists": [{"name": "shop"}, {"name": "general"}]}`,
		"groups/dev/_tasks/lists.json", `{"lists": [{"name": "devlist"}, {"name": "general"}]}`,
		"private/alice/_tasks/lists.json", `{"lists": [], "pinned": ["general"]}`, "private/alice/index.md", "# Mine\n",
		"general.md", "# General\n\n[[tasks: list=general]]\n")
	m := beginMove(t, wk)
	if !slices.Contains(m.Look, "general.md") {
		t.Errorf("general.md, which showed alice dev's general and bob the main space's, isn't named for a look: %q", m.Look)
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, []string{"dev/general"}) {
		t.Errorf("alice's pin of dev's general says %q", got)
	}
}

// A user whose tasks are all in their Inbox has no lists' file: their
// tasks' links are named as anyone's, alice's shared/gifts (the shared
// gifts, no address now) as gifts.
func TestMoveToSpacesNamesTasksOfAUserWithoutLists(t *testing.T) {
	t.Parallel()
	wk := formerWiki(t, "[user alice]\npassword = x\n[user bob]\npassword = x\n", "private/alice/index.md", "# Mine\n")
	p := filepath.Join(wk.Cfg.Data, "private", "alice", "_tasks", "tasks.json")
	tasks := []*Task{{ID: "t-inbox", Title: "Buy", Description: "From [the gifts](/tasks?list=shared/gifts)", CreatedAt: "2026-01-02T10:00:00"}}
	if taskfiles.Write(p, tasks) != nil || wk.GitCommit("", "Task", p) != nil {
		t.Fatal("task")
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	got, err := taskfiles.ReadStrict(filepath.Join(wk.Cfg.Data, "spaces", "~", "alice", "_tasks", "tasks.json"))
	if err != nil || len(got) != 1 || !strings.Contains(got[0].Description, "(/tasks?list=gifts)") {
		t.Errorf("alice's task: %v %+v: its link names no list now", err, got)
	}
}
