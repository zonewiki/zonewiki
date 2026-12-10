package content

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// The wiki's pages (pages.go): listing, safe paths, link targets and
// backlinks, renames' references; and the tasks syntax's tag rules.

func TestReferenceWrites(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"old-page": "# Old\n\ncontent\n", "referencer": "# Ref\n\n[[old-page]]\n", "no-link": "# No Link\n\nbody\n"})
	got, errs := cn.referenceWrites(access.Asker{}, cn.linksInto(access.Asker{}, map[string]string{"old-page": "new-page"}), "old-page", "new-page", "", nil)
	if len(errs) > 0 || len(got) != 1 || got[0].Path != filepath.Join(cn.Cfg.Data, "referencer.md") || *got[0].Text != "# Ref\n\n[[new-page]]\n" || !got[0].MayFail {
		t.Errorf("the pages to write: %+v, %v", got, errs)
	}
	if b, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, "referencer.md")); string(b) != "# Ref\n\n[[old-page]]\n" {
		t.Errorf("referencer written before its write: %q", b)
	}
	if got, errs := cn.referenceWrites(access.Asker{}, cn.linksInto(access.Asker{}, map[string]string{"no-link": "elsewhere"}), "no-link", "elsewhere", "", nil); got != nil || errs != nil {
		t.Errorf("nothing links to no-link: %+v, %v", got, errs)
	}
	gone := "# Ref\n"
	if got, _ := cn.referenceWrites(access.Asker{}, cn.linksInto(access.Asker{}, map[string]string{"old-page": "new-page"}), "old-page", "new-page", "", map[string]*string{filepath.Join(cn.Cfg.Data, "referencer.md"): &gone}); got != nil {
		t.Errorf("the text a write gives the page isn't the one re-pointed: %+v", got)
	}
}

// A file whose links can't be re-pointed (here an unreadable task list)
// doesn't stop the others, and the caller hears of it.
func TestRelinkingReportsWhatFailed(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"old-page": "# Old\n", "referencer": "# Ref\n\n[[old-page]]\n"})
	tasks := filepath.Join(cn.Cfg.Data, taskfiles.DirName, "tasks.json")
	if err := os.MkdirAll(filepath.Dir(tasks), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tasks, []byte("{not json"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.RenamePageRefs(cn.taskReferences(cn.linksInto(access.Asker{}, map[string]string{"old-page": "new-page"}), "old-page", "new-page", "")); err == nil {
		t.Error("RenamePageRefs: no error")
	}
	from, to := filepath.Join(cn.Cfg.Data, "old-page.md"), filepath.Join(cn.Cfg.Data, "new-page.md")
	got, _, linkErr, err := cn.MoveWithLinks(access.AsUser(""), [][2]string{{from, to}}, map[string]string{"old-page": "new-page"}, map[string]string{"new-page": to}, nil)
	if err != nil || len(got) != 1 || !pagefiles.Exists(to) {
		t.Errorf("the move and the page's link: %q, %v", got, err)
	}
	var left *LinksLeft
	if !errors.As(linkErr, &left) || !strings.Contains(linkErr.Error(), "not every link") {
		t.Errorf("error: %v", linkErr)
	}
}

// A folder move that fails part way moves back what it moved.
func TestMoveFolderFailingMovesBack(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"a/one": "# One\n", "a/two": "# Two\n"})
	// b/two.md is a folder with something in it: the second rename fails.
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "b", "two.md", "x"), 0o777); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cn.MoveFolder(access.AsUser(""), "a", "b", "Move a/ to b/", nil); err == nil {
		t.Fatal("no error")
	}
	for _, slug := range []string{"a/one", "a/two"} {
		if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug)+".md")) {
			t.Errorf("%s isn't back", slug)
		}
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, "b", "one.md")) {
		t.Error("b/one.md stayed")
	}
}

func TestParseWikilinkRoundTrips(t *testing.T) {
	t.Parallel()
	for _, link := range []string{"[[Page]]", "[[Page|Label]]", "[[Page#Sec]]", "[[ a/b #Sec|Label ]]", "[[#Sec]]", "[[Page#]]", "[[Page|]]"} {
		if got := mdtext.ParseWikilink(link).String(); got != link {
			t.Errorf("%s came back as %s", link, got)
		}
	}
	l := mdtext.ParseWikilink("[[Old Page#Intro|see]]")
	if l.Page != "Old Page" || l.Section != "Intro" || l.Label != "see" || !l.HasSection || !l.HasLabel {
		t.Errorf("parts %+v", l)
	}
}

func TestRenameTagInText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ in, want string }{
		{"[[tasks: list=shop keep=1]]", "[[tasks: list=shop keep=1]]"}, // a list is no tag (tasksyntax.RenameListInText)
		{"[[tasks: tag=work,-shop]]", "[[tasks: tag=work,-food]]"},
		{"[[tasks: tag=#shop|home new=shop,x]]", "[[tasks: tag=#food|home new=food,x]]"},
		{"[[tasks: list=shopping tag=workshop labels=shop,b]]", "[[tasks: list=shopping tag=workshop labels=shop,b]]"},
		{"[go](/tasks?list=shop)", "[go](/tasks?list=shop)"},
		{"[go](/tasks?view=open&tag=shop#x)", "[go](/tasks?view=open&tag=food#x)"},
		{"http://wiki.lan/tasks?list=shop and /tasks?tag=a%7Cshop", "http://wiki.lan/tasks?list=shop and /tasks?tag=a%7Cfood"},
		{"[go](/tasks?list=other&view=shop)", "[go](/tasks?list=other&view=shop)"},
		{"/mytasks?list=shop", "/mytasks?list=shop"},
		{"#shop and shop stay, [[shop]] too", "#shop and shop stay, [[shop]] too"},
		{"`[[tasks: list=shop]]` and `/tasks?list=shop`", "`[[tasks: list=shop]]` and `/tasks?list=shop`"},
		{"```\n[[tasks: list=shop]]\n```\n", "```\n[[tasks: list=shop]]\n```\n"},
	} {
		if got := tasksyntax.RenameTagInText(c.in, "shop", "food"); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
	if got := tasksyntax.RenameTagInText("[[tasks: list=shop tag=shop]]", "shop", "Food"); got != "[[tasks: list=shop tag=Food]]" {
		t.Errorf("a tag keeps its spelling, a list of that name its name: %q", got)
	}
}

// A list's rename in text: the embeds and /tasks links that name it, by
// what the renamer says an address becomes; code and everything else stay.
// Here the main space's shop becomes food.
func TestRenameListInText(t *testing.T) {
	t.Parallel()
	keep := func(ref string, home access.Owner) string {
		if tasksyntax.ListRefIn(ref, home) != "shop" {
			return ref
		}
		a := tasksyntax.ParseListAddress(ref)
		a.Name = "food"
		return a.String()
	}
	for _, c := range []struct{ in, want string }{
		{"[[tasks: list=shop keep=1]]", "[[tasks: list=food keep=1]]"},
		{"[[tasks:  LIST=Shop   view=open]]", "[[tasks:  LIST=food   view=open]]"},
		{"[[tasks: list=main/shop]]", "[[tasks: list=main/food]]"},
		{"[[tasks: list=dev/shop]]", "[[tasks: list=dev/shop]]"},
		{"[[tasks: tag=shop new=shop]]", "[[tasks: tag=shop new=shop]]"},
		{"[[tasks: list=shopping labels=shop,b]]", "[[tasks: list=shopping labels=shop,b]]"},
		{"[go](/tasks?list=shop)", "[go](/tasks?list=food)"},
		{"http://wiki.lan/tasks?view=open&list=shop#x and /tasks?tag=shop", "http://wiki.lan/tasks?view=open&list=food#x and /tasks?tag=shop"},
		{"[go](/tasks?list=main%2Fshop)", "[go](/tasks?list=main/food)"},
		{"[go](/tasks?list=dev/shop)", "[go](/tasks?list=dev/shop)"},
		{"/mytasks?list=shop", "/mytasks?list=shop"},
		{"#shop and shop stay, [[shop]] too", "#shop and shop stay, [[shop]] too"},
		{"`[[tasks: list=shop]]` and `/tasks?list=shop`", "`[[tasks: list=shop]]` and `/tasks?list=shop`"},
		{"```\n[[tasks: list=shop]]\n```\n", "```\n[[tasks: list=shop]]\n```\n"},
	} {
		if got := tasksyntax.RenameListInText(c.in, taskmodel.SharedOwner, keep); got != c.want {
			t.Errorf("%q: got %q, want %q", c.in, got, c.want)
		}
	}
	// On a page of the space dev an embed's plain name is dev's list, a
	// link's the main space's, as the Tasks page reads it.
	for _, c := range []struct{ in, want string }{
		{"[[tasks: list=shop]]", "[[tasks: list=shop]]"},
		{"[[tasks: list=main/shop]]", "[[tasks: list=main/food]]"},
		{"[go](/tasks?list=shop)", "[go](/tasks?list=food)"},
	} {
		if got := tasksyntax.RenameListInText(c.in, taskmodel.SpaceOwner("dev"), keep); got != c.want {
			t.Errorf("on dev's page %q: got %q, want %q", c.in, got, c.want)
		}
	}
}

func TestRenamedTags(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		in, want []string
		changed  bool
	}{
		{[]string{"a", "Shop", "b"}, []string{"a", "food", "b"}, true},
		{[]string{"food", "shop"}, []string{"food"}, true},
		{[]string{"Food", "shop"}, []string{"Food"}, true},
		{[]string{"a"}, []string{"a"}, false},
		{[]string{}, []string{}, false},
	} {
		got, changed := tasklogic.RenamedTags(c.in, "shop", "food")
		if !slices.Equal(got, c.want) || changed != c.changed {
			t.Errorf("%q: got %q %v", c.in, got, changed)
		}
	}
}

// A page that is gone doesn't stay in the per-page cache: the next look at
// the wiki's pages drops it (it used to stay for as long as Zonewiki ran).
func TestPageMetaForgetsPagesThatAreGone(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"a": "# A\n\n[[b]]\n", "b": "# B\n", "c": "# C\n\n[[b]]\n"})
	at := clock(t, cn, time.Date(2026, 5, 1, 12, 0, 0, 0, time.Local))
	cached := func(slug string) bool {
		cn.metaMu.Lock()
		defer cn.metaMu.Unlock()
		_, ok := cn.MetaCache[slug]
		return ok
	}
	if got := cn.FindBacklinks("b"); len(got) != 2 || !cached("a") || !cached("c") {
		t.Fatalf("backlinks %v, cached a %v c %v", got, cached("a"), cached("c"))
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "c.md")); err != nil {
		t.Fatal(err)
	}
	*at = at.Add(2 * time.Minute) // a look at every page: at most once a minute
	if got := cn.FindBacklinks("b"); len(got) != 1 || got[0].Slug != "a" {
		t.Errorf("backlinks after the delete: %v", got)
	}
	if cached("c") || !cached("a") {
		t.Errorf("cached: c %v (gone), a %v (there)", cached("c"), cached("a"))
	}
	// Asked for by name: gone at once.
	_ = os.Remove(filepath.Join(cn.Cfg.Data, "a.md"))
	if title, _ := cn.PageMeta(filepath.Join(cn.Cfg.Data, "a.md"), "a"); title != "A" || cached("a") {
		t.Errorf("a: title %q, cached %v", title, cached("a"))
	}
}

// A start doesn't pay for the folders' summaries: the page meta that
// backlinks and titles read leaves them out, and a folder listing works
// them out for its own pages and keeps them (a start once took twice as
// long, summing up every page for a page's backlinks).
func TestPageMetaLeavesSummariesToFolders(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"a": "# A\n\nAy.\n\n[[b]]\n", "b": "# B\n\nBee.\n"})
	summarized := func() (n, some int) {
		cn.metaMu.Lock()
		defer cn.metaMu.Unlock()
		for _, e := range cn.MetaCache {
			if e.Summarized {
				n++
			}
			if e.Summary != "" {
				some++
			}
		}
		return n, some
	}
	cn.FindBacklinks("b")
	cn.PageMeta(filepath.Join(cn.Cfg.Data, "b.md"), "b")
	if n, some := summarized(); n+some != 0 {
		t.Fatalf("%d summaries worked out for backlinks and titles, %d kept", n, some)
	}
	if l, _ := cn.ListFolder(&Req{}, "", pagefiles.FolderAsk{}); len(l.Pages) != 2 || l.Pages[0].Summary != "Ay." {
		t.Fatalf("listing: %+v", l.Pages)
	}
	if n, _ := summarized(); n != 2 {
		t.Errorf("%d summaries kept after a listing, want 2", n)
	}
}

// A summary is kept only on the entry of the text it was worked out from:
// a page edited since its entry was made (a later mtime) gives its new
// summary, but the old entry isn't marked as summed up with it.
func TestAFolderKeepsNoSummaryOnAnOlderEntry(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"a": "# A\n\nFirst.\n"})
	p := pagefiles.PageFile{Slug: "a", Path: filepath.Join(cn.Cfg.Data, "a.md")}
	e := cn.PageMetaEntryOf(p.Path, p.Slug)
	if err := os.WriteFile(p.Path, []byte("# A\n\nSecond.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := e.Mtime.Add(time.Hour)
	if err := os.Chtimes(p.Path, later, later); err != nil {
		t.Fatal(err)
	}
	if got := cn.folderSummary(p, e); got != "Second." {
		t.Errorf("summary %q, want the edited text's", got)
	}
	cn.metaMu.Lock()
	defer cn.metaMu.Unlock()
	if cached := cn.MetaCache["a"]; cached.Summarized || cached.Summary != "" {
		t.Errorf("the older entry holds %q (summarized %v)", cached.Summary, cached.Summarized)
	}
}

// What git grep is told to read (seenScope) holds no file user may not see:
// with users, the pages at the wiki's top that are no one's (a page named
// spaces, in any case; one named private or groups is the main space's) are
// left out of the top, as the folders of places they don't see are never
// named; before naming the same.
func TestGrepReadsNoPageAtTheTopNoOneSees(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"index": "# I\n", "private": "# P\n", "Groups": "# G\n", "spaces": "# S\n",
		"spaces/~/alice/x": "# X\n", "notes/a": "# A\n"})
	if _, left := cn.seenScope(access.AsUser("alice")); !slices.Equal(left, []string{"spaces.md"}) {
		t.Errorf("not named yet: %q", left)
	}
	withUsers(t, cn, "alice")
	folders, left := cn.seenScope(access.AsUser("alice"))
	for _, want := range []string{"", "spaces/~/alice", "notes"} {
		if !slices.Contains(folders, want) {
			t.Errorf("no folder %q in %q", want, folders)
		}
	}
	if !slices.Contains(left, "spaces.md") {
		t.Errorf("spaces.md not left out: %q", left)
	}
	// A page named private or groups is the main space's, as index is.
	for _, seen := range []string{"index.md", "private.md", "Groups.md"} {
		if slices.Contains(left, seen) {
			t.Errorf("%s left out: %q", seen, left)
		}
	}
}

// Settings without users (every user removed) still keep spaces/ the
// spaces' folder: a page refused there is refused with a space's words, and
// spaces/ itself is offered as no page's folder.
func TestSpacesStaysTheSpacesFolderOnceTheUsersAreGone(t *testing.T) {
	cn := testContent(t, map[string]string{"spaces/dev/plan": "# Plan\n", "notes/a": "# A\n"})
	cn.Settings().Users = nil
	if got := cn.NotYoursFolder("spaces/dev/x").String(); got != "that folder is a space's you aren't in" {
		t.Errorf("spaces/dev/x refused with %q", got)
	}
	if got := cn.pageFolders(nil); slices.Contains(got, "spaces") || !slices.Contains(got, "notes") {
		t.Errorf("the folders offered: %q", got)
	}
}
