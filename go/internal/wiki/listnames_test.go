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
	"groups/dev/lists.md", "# Dev's\n\n[[tasks: list=devlist]]\n\n[[tasks: list=shop]]\n\n[[tasks: list=general]]\n",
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
// is, and so is dev's list on the main page, which bob reads and isn't in
// dev (dev/devlist would tell him of the space and its list); code as it
// is.
var namedTexts = map[string]string{
	"lists.md": "# Lists\n\n[[tasks: list=shop]]\n\n[[tasks: list=devlist]]\n\n[[tasks: list=gifts]]\n\n[[tasks: list=gifts]]\n\n" +
		"[Gifts](/tasks?list=gifts), [Books](/tasks?list=private/books), [Dev](/tasks?list=devlist)\n\n```\n[[tasks: list=devlist]]\n```\n",
	"spaces/dev/lists.md":    "# Dev's\n\n[[tasks: list=devlist]]\n\n[[tasks: list=main/shop]]\n\n[[tasks: list=main/general]]\n",
	"spaces/~alice/lists.md": "# Mine\n\n[[tasks: list=gifts]]\n\n[[tasks: list=main/gifts]]\n\n[[tasks: list=main/shop]]\n\n[[tasks: list=dev/devlist]]\n",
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
	{"spaces/dev/lists", false, "main/general", "general", ""},
	{"spaces/~alice/lists", false, "gifts", "private/gifts", ""},
	{"spaces/~alice/lists", false, "main/gifts", "gifts", ""},
	{"spaces/~alice/lists", false, "main/shop", "shop", ""},
	{"spaces/~alice/lists", false, "dev/devlist", "dev/devlist", ""},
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
// that shows each reader what it showed them before, in the move's one
// commit; a name that showed alice her own list and bob the shared one
// stays, and its page is named for a look; the wiki is marked, and a next
// start names nothing again.
func TestMoveToSpacesNamesListsByAddress(t *testing.T) {
	wk := listsLayoutWiki(t)
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	checkNamed(t, wk)
	if got := gitOut(wk, "log", "-1", "--format=%an|%s"); got != "Zonewiki|"+spacesMoveMessage {
		t.Errorf("the last commit: %s", got)
	}
	if got := gitOut(wk, "status", "--porcelain", "--untracked-files=all"); got != "" {
		t.Errorf("not committed: %q", got)
	}
	if !Exists(wk.listNamesMark()) {
		t.Error("no mark")
	}
	head := gitOut(wk, "rev-parse", "HEAD")
	if err := wk.NameListsByAddress(1); err != nil || gitOut(wk, "rev-parse", "HEAD") != head {
		t.Errorf("a later start named them again: %v", err)
	}
	checkNamed(t, wk)
}

// The dry run says how many pages and pins the upgrade names the lists on,
// and which page it leaves for a look.
func TestMoveToSpacesDryRunNamesLists(t *testing.T) {
	wk := listsLayoutWiki(t)
	before := wikiFiles(t, wk)
	lines, err := wk.SpacesMoveDryRun()
	if err != nil {
		t.Fatal(err)
	}
	said := strings.Join(lines, "\n")
	for _, want := range []string{"It names the task lists by their addresses on 3 pages: lists.md, spaces/dev/lists.md, spaces/~alice/lists.md.",
		"It names 4 pins of 2 users by their lists' addresses: alice, bob.",
		"LOOK: it leaves as they are the list names on 1 pages or tasks that named another list to each reader, " +
			"or a space's list to some who aren't in it, which no one address keeps: lists.md."} {
		if !strings.Contains(said, want) {
			t.Errorf("the dry run doesn't say %q:\n%s", want, said)
		}
	}
	sameFiles(t, before, wikiFiles(t, wk))
}

// A start killed after any step of a move that names lists goes on to what
// one that wasn't killed makes.
func TestMoveToSpacesNamesListsAfterAKill(t *testing.T) {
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

// movedWiki: a wiki in format 2 that an earlier start moved into spaces/
// before the upgrade named the lists (its commit in the history, moved
// true) or that was made in format 2 (moved false), with the pages and
// pins that name its lists the way before addresses.
func movedWiki(t *testing.T, moved bool) *Wiki {
	t.Helper()
	wk := layoutWiki(t, "2")
	if err := wk.writeMainSpaceAtStart("", true); err != nil {
		t.Fatal(err)
	}
	writeWikiFiles(t, wk, "Lists",
		"_tasks/lists.json", `{"lists": [{"name": "shop"}, {"name": "gifts"}]}`,
		"spaces/dev/_tasks/lists.json", `{"lists": [{"name": "devlist"}]}`,
		"spaces/~alice/_tasks/lists.json", `{"lists": [{"name": "gifts"}], "pinned": ["gifts", "shared/gifts", "devlist"]}`,
		"lists.md", "# Lists\n\n[[tasks: list=devlist]]\n\n[[tasks: list=shared/gifts]]\n",
		"spaces/dev/lists.md", "# Dev's\n\n[[tasks: list=shop]]\n",
		"spaces/~alice/lists.md", "# Mine\n\n[[tasks: list=shop]]\n")
	if moved {
		if r := wk.RunGit("commit", "-q", "--allow-empty", "-m", spacesMoveMessage); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
	}
	return wk
}

// movedNamed: what movedWiki's pages say once its lists are named.
var movedNamed = map[string]string{
	"lists.md":               "# Lists\n\n[[tasks: list=devlist]]\n\n[[tasks: list=gifts]]\n", // dev's list, on a page bob reads: left
	"spaces/dev/lists.md":    "# Dev's\n\n[[tasks: list=main/shop]]\n",
	"spaces/~alice/lists.md": "# Mine\n\n[[tasks: list=main/shop]]\n",
}

// A wiki an earlier start moved into spaces/ without naming the lists has
// them named at its next start, once, in a commit of their own, and is
// marked; the dry run says it beforehand. One made in format 2, and one
// marked, are left as they are.
func TestNameListsByAddressAfterAnEarlierMove(t *testing.T) {
	wk := movedWiki(t, true)
	lines, err := wk.SpacesMoveDryRun()
	if said := strings.Join(lines, "\n"); err != nil || !strings.Contains(said, "It names the task lists by their addresses on 3 pages") ||
		!strings.Contains(said, "It names 3 pins of 1 users") {
		t.Errorf("the dry run: %v\n%s", err, said)
	}
	if err := wk.NameListsByAddress(2); err != nil {
		t.Fatal(err)
	}
	for rel, want := range movedNamed {
		if got := fileText(t, filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); got != want {
			t.Errorf("%s:\n%s\nnot\n%s", rel, got, want)
		}
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, []string{"private/gifts", "gifts", "dev/devlist"}) {
		t.Errorf("alice's pins: %q", got)
	}
	if got := gitOut(wk, "log", "-1", "--format=%an|%s"); got != "Zonewiki|"+listNamesMessage {
		t.Errorf("the last commit: %s", got)
	}
	if got := gitOut(wk, "status", "--porcelain", "--untracked-files=all"); got != "" || !Exists(wk.listNamesMark()) || Exists(wk.listNamesJournal()) {
		t.Errorf("not committed (%q), no mark, or the journal left", got)
	}
	// Once: a page written back the old way since stays so.
	writeWikiFiles(t, wk, "Back", "lists.md", "# Lists\n\n[[tasks: list=shared/gifts]]\n")
	if err := wk.NameListsByAddress(2); err != nil || fileText(t, filepath.Join(wk.Cfg.Data, "lists.md")) != "# Lists\n\n[[tasks: list=shared/gifts]]\n" {
		t.Errorf("named again: %v", err)
	}

	for _, c := range []struct {
		name   string
		marked bool
	}{{"made in format 2", false}, {"marked", true}} {
		t.Run(c.name, func(t *testing.T) {
			wk := movedWiki(t, c.marked) // marked: moved, and marked since
			if c.marked && wk.markListNames() != nil {
				t.Fatal("no mark")
			}
			before := wikiFiles(t, wk)
			if lines, err := wk.SpacesMoveDryRun(); err != nil || strings.Contains(strings.Join(lines, "\n"), "names the task lists") {
				t.Errorf("the dry run: %v %q", err, lines)
			}
			if err := wk.NameListsByAddress(2); err != nil {
				t.Fatal(err)
			}
			after := wikiFiles(t, wk)
			delete(after, ".zone/"+listNamesMarkName)
			delete(before, ".zone/"+listNamesMarkName)
			sameFiles(t, before, after)
			if !Exists(wk.listNamesMark()) {
				t.Error("not marked")
			}
		})
	}
}

// A start killed after any of NameListsByAddress's steps goes on to what
// one that wasn't killed makes.
func TestNameListsByAddressAfterAKill(t *testing.T) {
	whole := movedWiki(t, true)
	if err := whole.NameListsByAddress(2); err != nil {
		t.Fatal(err)
	}
	for k := 0; k <= len(whole.listNamesSteps(&listNamesFix{})); k++ {
		t.Run(strconv.Itoa(k)+" steps", func(t *testing.T) {
			wk := movedWiki(t, true)
			fix, err := wk.beginListNames(2)
			if err != nil || fix == nil {
				t.Fatalf("the beginning: %v", err)
			}
			for i, step := range wk.listNamesSteps(fix)[:k] {
				if err := step(); err != nil {
					t.Fatalf("step %d: %v", i, err)
				}
			}
			if err := wk.NameListsByAddress(2); err != nil {
				t.Fatal(err)
			}
			sameFiles(t, comparable(t, whole), comparable(t, wk))
			if a, b := gitOut(wk, "log", "--format=%an|%s"), gitOut(whole, "log", "--format=%an|%s"); a != b {
				t.Errorf("the history:\n%s\nnot as\n%s", a, b)
			}
		})
	}
}

// A move whose journal an earlier build wrote (no list names in it) and
// this build finishes names no list and leaves no mark; its commit says
// nothing of the lists, so the next start's later step names them.
func TestMoveJournalOfAnEarlierBuildLeavesTheNamesDue(t *testing.T) {
	wk := listsLayoutWiki(t)
	if wk.markListNames() != nil { // so the plan names none, as an earlier build's
		t.Fatal("no mark")
	}
	m := beginMove(t, wk)
	m.Named = false
	if os.Remove(wk.listNamesMark()) != nil || wk.writeSpacesJournal(m) != nil {
		t.Fatal("the earlier build's journal")
	}
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	if Exists(wk.listNamesMark()) || strings.Contains(gitOut(wk, "log", "-1", "--format=%B"), listNamesTrailer) {
		t.Fatal("marked, or the commit says the lists are named")
	}
	if !wk.listNamesDue(2) {
		t.Fatal("the later naming isn't due")
	}
	if err := wk.NameListsByAddress(2); err != nil {
		t.Fatal(err)
	}
	checkNamed(t, wk)
	if !Exists(wk.listNamesMark()) || wk.listNamesDue(2) {
		t.Error("not marked, or due again")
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

// A wiki whose lists were named by their addresses and that lost its mark
// since (an import, a .zone/ from an older backup) isn't named again: the
// history holds Zonewiki's commit that named them, after the move's, so
// alice's pin of the main space's gifts stays, and nothing is committed.
func TestNameListsByAddressOnceWithoutTheMark(t *testing.T) {
	wk := movedWiki(t, true)
	if err := wk.NameListsByAddress(2); err != nil {
		t.Fatal(err)
	}
	want := []string{"private/gifts", "gifts", "dev/devlist"}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, want) {
		t.Fatalf("alice's pins after the first naming: %q", got)
	}
	if err := os.Remove(wk.listNamesMark()); err != nil { // an import, a .zone/ from an older backup
		t.Fatal(err)
	}
	head := gitOut(wk, "rev-parse", "HEAD")
	if err := wk.NameListsByAddress(2); err != nil {
		t.Fatal(err)
	}
	if got := wk.TaskFiles.ReadLists(taskmodel.UserOwner("alice")).Pinned; !slices.Equal(got, want) {
		t.Errorf("alice's pins named a second time: %q, not %q (a commit %q)", got, want, gitOut(wk, "log", "-1", "--format=%s"))
	}
	if gitOut(wk, "rev-parse", "HEAD") != head {
		t.Errorf("a second naming committed: %s", gitOut(wk, "log", "-1", "--stat", "--format=%an|%s"))
	}
}

// Only Zonewiki's own commit of the move tells a wiki moved before the
// lists were named: a wiki made in format 2 whose mark is gone, with a
// user's commit whose message holds the move's words, is left as it is.
func TestNameListsByAddressDueOnlyByZonewikisCommit(t *testing.T) {
	wk := movedWiki(t, false)
	if err := wk.markListNames(); err != nil {
		t.Fatal(err)
	}
	note := filepath.Join(wk.Cfg.Data, "notes.md")
	if err := os.WriteFile(note, []byte("# Notes\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wk.GitCommit("bob", "Plan: "+spacesMoveMessage+" next week", note); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(wk.listNamesMark()); err != nil { // export and import
		t.Fatal(err)
	}
	before := wikiFiles(t, wk)
	if err := wk.NameListsByAddress(2); err != nil {
		t.Fatal(err)
	}
	after := wikiFiles(t, wk)
	delete(after, ".zone/"+listNamesMarkName)
	delete(before, ".zone/"+listNamesMarkName)
	for k, v := range after {
		if before[k] != v {
			t.Errorf("%s changed: a wiki made with addresses was named again, by bob's commit message (%s)", k,
				gitOut(wk, "log", "-1", "--format=%an|%s"))
		}
	}
}

// A move in a wiki marked as naming its lists by their addresses (made in
// format 2, its host having private/ moved with spaces-move-due) names
// nothing again: alice's pin of the main space's gifts and dev's page's
// shop (dev's, which dev hasn't made yet) stay as they are.
func TestMoveToSpacesLeavesAMarkedWikisNames(t *testing.T) {
	wk := layoutWiki(t, "2")
	if err := wk.writeMainSpaceAtStart("", true); err != nil {
		t.Fatal(err)
	}
	writeWikiFiles(t, wk, "Lists",
		"_tasks/lists.json", `{"lists": [{"name": "shop"}, {"name": "gifts"}]}`,
		"spaces/dev/_tasks/lists.json", `{"lists": [{"name": "devlist"}]}`,
		"spaces/~alice/_tasks/lists.json", `{"lists": [{"name": "gifts"}], "pinned": ["gifts", "private/gifts"]}`,
		"spaces/dev/lists.md", "# Dev's\n\n[[tasks: list=shop]]\n")
	if err := wk.markListNames(); err != nil {
		t.Fatal(err)
	}
	writeWikiFiles(t, wk, "", "private/alice/diary.md", "# Diary\n")
	if err := os.WriteFile(wk.spacesDue(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startMove(t, wk); err != nil || !Exists(filepath.Join(wk.Cfg.Data, "spaces/~alice/diary.md")) {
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
	moved, err := taskfiles.ReadStrict(filepath.Join(wk.Cfg.Data, "spaces", "~alice", "_tasks", "tasks.json"))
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

// The move writes no made space's address into a page one of whose readers
// isn't in that space: lists.md names dev's devlist, and bob, who reads it
// and isn't in dev, would read of the space and its list in the page, in
// the embed's line and in the move's diff. The name stays, for a look.
func TestMoveToSpacesNamesNoSpaceToWhoIsntInIt(t *testing.T) {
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
	if !slices.Contains(lookAfterMove(t, wk), "lists.md") {
		t.Error("lists.md isn't named for a look")
	}
}

// earlierMovedWiki: a wiki in format 2 with users from cfg, the main
// space's lists shop and gifts, dev's devlist, and a main page embedding
// devlist the old way (dev's list to who is in dev); earlierMove commits
// the move as an earlier build made it, so the naming is due.
func earlierMovedWiki(t *testing.T, cfg string, files ...string) *Wiki {
	t.Helper()
	wk, _ := configWiki(t, strings.ReplaceAll(cfg, "password = x", "password = "+HashPassword("pw")))
	writeWikiFiles(t, wk, "", ".zone-format", "2\n")
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if err := wk.writeMainSpaceAtStart("", true); err != nil {
		t.Fatal(err)
	}
	writeWikiFiles(t, wk, "Lists", append([]string{
		"_tasks/lists.json", `{"lists": [{"name": "shop"}, {"name": "gifts"}]}`,
		"spaces/dev/_tasks/lists.json", `{"lists": [{"name": "devlist"}]}`,
		"lists.md", "# Lists\n\n[[tasks: list=devlist]]\n"}, files...)...)
	return wk
}

func earlierMove(t *testing.T, wk *Wiki) {
	t.Helper()
	if r := wk.RunGit("commit", "-q", "--allow-empty", "-m", spacesMoveMessage); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
}

const bothInDev = "[user alice]\npassword = x\ngroups = dev\n[user bob]\npassword = x\ngroups = dev\n"

// A public wiki's visitors read its main pages and are in no made space:
// where every user is in dev, a main page's devlist stays as written,
// as dev/devlist would tell visitors of dev.
func TestNameListsByAddressNamesNoSpaceToVisitors(t *testing.T) {
	wk := earlierMovedWiki(t, bothInDev)
	earlierMove(t, wk)
	wk.Cfg.Public = PublicView
	if !wk.CanSee(AsUser(Visitor), "lists") || wk.CanSee(AsUser(Visitor), "spaces/dev/index") {
		t.Fatal("setup: the visitor reads lists and isn't in dev")
	}
	if err := wk.NameListsByAddress(2); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "lists.md")); strings.Contains(got, "dev/") {
		t.Errorf("a visitor of the public wiki reads dev's name in the main page:\n%s", got)
	}
}

// A disabled user counts as a reader as she would once back: carol,
// disabled and not in dev, reads the main page then, so its devlist stays.
func TestNameListsByAddressCountsADisabledReader(t *testing.T) {
	wk := earlierMovedWiki(t, bothInDev+"[user carol]\npassword = x\ndisabled = yes\n")
	earlierMove(t, wk)
	if err := wk.NameListsByAddress(2); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "lists.md")); strings.Contains(got, "dev/") {
		t.Errorf("carol (disabled now, not in dev) reads dev's name in the main page once enabled:\n%s", got)
	}
}

// A wiki where only a task's link names a list the old way has it named
// too, not only marked.
func TestNameListsByAddressNamesTasksAlone(t *testing.T) {
	wk := earlierMovedWiki(t, "[user alice]\npassword = x\ngroups = dev\n[user bob]\npassword = x\n",
		"spaces/~alice/_tasks/lists.json", `{"lists": [{"name": "gifts"}]}`)
	writeWikiFiles(t, wk, "Page", "lists.md", "# Lists\n")
	p := filepath.Join(wk.Cfg.Data, "spaces", "~alice", "_tasks", "tasks.json")
	tasks := []*Task{{ID: "t-link", Title: "Buy", Description: "From [my gifts](/tasks?list=gifts)", List: "gifts", CreatedAt: "2026-01-02T10:00:00"}}
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || taskfiles.Write(p, tasks) != nil {
		t.Fatal("task")
	}
	if err := wk.GitCommit("", "Task", p); err != nil {
		t.Fatal(err)
	}
	earlierMove(t, wk)
	if !wk.listNamesDue(2) {
		t.Fatal("setup: not due")
	}
	if err := wk.NameListsByAddress(2); err != nil {
		t.Fatal(err)
	}
	got, err := taskfiles.ReadStrict(p)
	if err != nil || len(got) != 1 {
		t.Fatal(err)
	}
	if !strings.Contains(got[0].Description, "list=private/gifts") {
		t.Errorf("alice's task keeps %q (marked: %v): her link now opens the main space's gifts", got[0].Description, Exists(wk.listNamesMark()))
	}
}

// A task edited by hand between two starts of the later naming keeps its
// text, and the log says so, as of a page.
func TestNameListsByAddressKeepsAnEditedTask(t *testing.T) {
	wk := earlierMovedWiki(t, "[user alice]\npassword = x\ngroups = dev\n",
		"spaces/~alice/_tasks/lists.json", `{"lists": [{"name": "gifts"}]}`)
	p := filepath.Join(wk.Cfg.Data, "spaces", "~alice", "_tasks", "tasks.json")
	tasks := []*Task{{ID: "t-link", Title: "Buy", Description: "From [my gifts](/tasks?list=gifts)", List: "gifts", CreatedAt: "2026-01-02T10:00:00"}}
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || taskfiles.Write(p, tasks) != nil || wk.GitCommit("", "Task", p) != nil {
		t.Fatal("task")
	}
	earlierMove(t, wk)
	if fix, err := wk.beginListNames(2); err != nil || fix == nil {
		t.Fatalf("the beginning: %v", err)
	}
	tasks[0].Description = "From [gifts](/tasks?list=gifts), by hand"
	if err := taskfiles.Write(p, tasks); err != nil {
		t.Fatal(err)
	}
	said := stderrOf(t, func() {
		if err := wk.NameListsByAddress(2); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(said, "the task t-link changed since the start began naming the task lists") {
		t.Errorf("the log:\n%s", said)
	}
	if got, _ := taskfiles.ReadStrict(p); len(got) != 1 || got[0].Description != tasks[0].Description {
		t.Errorf("the edited task: %+v", got)
	}
}
