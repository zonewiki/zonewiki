package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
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
// is, code as it is.
var namedTexts = map[string]string{
	"lists.md": "# Lists\n\n[[tasks: list=shop]]\n\n[[tasks: list=dev/devlist]]\n\n[[tasks: list=gifts]]\n\n[[tasks: list=gifts]]\n\n" +
		"[Gifts](/tasks?list=gifts), [Books](/tasks?list=private/books), [Dev](/tasks?list=dev/devlist)\n\n```\n[[tasks: list=devlist]]\n```\n",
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
	{"lists", false, "dev/devlist", "dev/devlist", ""},
	{"lists", false, "gifts", "gifts", "gifts"},
	{"lists", true, "private/books", "", "private/books"},
	{"lists", true, "dev/devlist", "dev/devlist", ""},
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
		"LOOK: it leaves as they are the list names on 1 pages that named another list to each reader, which no one address keeps: lists.md."} {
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
	"lists.md":               "# Lists\n\n[[tasks: list=dev/devlist]]\n\n[[tasks: list=gifts]]\n",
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
