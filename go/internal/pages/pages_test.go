package pages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
)

// The wiki's pages (pages.go): listing, safe paths, link targets and
// backlinks, renames' references.

func TestReferenceWrites(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/old-page": "# Old\n\ncontent\n", "main/referencer": "# Ref\n\n[[old-page]]\n", "main/no-link": "# No Link\n\nbody\n"})
	got, _, errs := cn.referenceWrites(access.Asker{}, cn.linksInto(access.Asker{}, map[string]string{"main/old-page": "main/new-page"}), "main/old-page", "main/new-page", "", nil)
	if len(errs) > 0 || len(got) != 1 || got[0].Path != filepath.Join(cn.Cfg.Data, "main", "referencer.md") || *got[0].Text != "# Ref\n\n[[new-page]]\n" || !got[0].MayFail {
		t.Errorf("the pages to write: %+v, %v", got, errs)
	}
	if b := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "referencer.md")); b != "# Ref\n\n[[old-page]]\n" {
		t.Errorf("referencer written before its write: %q", b)
	}
	if got, _, errs := cn.referenceWrites(access.Asker{}, cn.linksInto(access.Asker{}, map[string]string{"main/no-link": "main/elsewhere"}), "main/no-link", "main/elsewhere", "", nil); got != nil || errs != nil {
		t.Errorf("nothing links to no-link: %+v, %v", got, errs)
	}
	gone := "# Ref\n"
	if got, _, _ := cn.referenceWrites(access.Asker{}, cn.linksInto(access.Asker{}, map[string]string{"main/old-page": "main/new-page"}), "main/old-page", "main/new-page", "", map[string]*string{filepath.Join(cn.Cfg.Data, "main", "referencer.md"): &gone}); got != nil {
		t.Errorf("the text a write gives the page isn't the one re-pointed: %+v", got)
	}
}

// A file whose links can't be re-pointed (here an unreadable task list)
// doesn't stop the others, and the caller hears of it.
func TestRelinkingReportsWhatFailed(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/old-page": "# Old\n", "main/referencer": "# Ref\n\n[[old-page]]\n"})
	ph := sharedtest.HoldPages(t, cn)
	accesstest.ByHand(t, cn.Access, "main/"+taskfiles.DirName+"/tasks.json", storeText("{not json"))
	from, to := filepath.Join(cn.Cfg.Data, "main", "old-page.md"), filepath.Join(cn.Cfg.Data, "main", "new-page.md")
	got, linkErr, err := cn.MoveWithLinks(ph, access.AsUser(""), [][2]string{{from, to}}, map[string]string{"main/old-page": "main/new-page"}, map[string]string{"main/new-page": to}, "Move", "main/new-page", "", nil, nil)
	if err != nil || len(got) != 1 || accesstest.File(t, cn.Access, to) == "" {
		t.Errorf("the move and the page's link: %q, %v", got, err)
	}
	var left *LinksLeft
	if !errors.As(linkErr, &left) || !strings.Contains(linkErr.Error(), "not every link") {
		t.Errorf("error: %v", linkErr)
	}
}

// A folder move that fails part way moves back what it moved.
func TestMoveFolderFailingMovesBack(t *testing.T) {
	storeOnDiskOnly(t, "a folder with something in it where a moved page's file goes")
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a/one": "# One\n", "main/a/two": "# Two\n"})
	ph := sharedtest.HoldPages(t, cn)
	// b/two.md is a folder with something in it: the second rename fails.
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "main", "b", "two.md", "x"), 0o777); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cn.moveFolder(ph, access.AsUser(""), "main/a", "main/b", "Move a/ to b/", "", nil, nil); err == nil {
		t.Fatal("no error")
	}
	for _, slug := range []string{"main/a/one", "main/a/two"} {
		if !pagedisk.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug)+".md")) {
			t.Errorf("%s isn't back", slug)
		}
	}
	if pagedisk.Exists(filepath.Join(cn.Cfg.Data, "main", "b", "one.md")) {
		t.Error("b/one.md stayed")
	}
}

// A page that is gone doesn't stay in the per-page cache: the next look at
// the wiki's pages drops it (it used to stay for as long as Zonewiki ran).
func TestPageMetaForgetsPagesThatAreGone(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "# A\n\n[[b]]\n", "main/b": "# B\n", "main/c": "# C\n\n[[b]]\n"})
	at := clock(t, cn, time.Date(2026, 5, 1, 12, 0, 0, 0, time.Local))
	cached := func(slug string) bool {
		cn.MetaMu.Lock()
		defer cn.MetaMu.Unlock()
		_, ok := cn.MetaCache[slug]
		return ok
	}
	if got := backlinksStampSlugs(t, cn, "main/b"); len(got) != 2 || !cached("main/a") || !cached("main/c") {
		t.Fatalf("backlinks %v, cached a %v c %v", got, cached("main/a"), cached("main/c"))
	}
	accesstest.ByHand(t, cn.Access, "main/c.md", nil)
	*at = at.Add(2 * time.Minute) // a look at every page: at most once a minute
	if got := backlinksStampSlugs(t, cn, "main/b"); !slices.Equal(got, []string{"main/a"}) {
		t.Errorf("backlinks after the delete: %v", got)
	}
	if cached("main/c") || !cached("main/a") {
		t.Errorf("cached: c %v (gone), a %v (there)", cached("main/c"), cached("main/a"))
	}
	// Asked for by name: gone at once.
	accesstest.ByHand(t, cn.Access, "main/a.md", nil)
	if title, _ := cn.PageMeta(filepath.Join(cn.Cfg.Data, "main", "a.md"), "main/a"); title != "A" || cached("main/a") {
		t.Errorf("a: title %q, cached %v", title, cached("main/a"))
	}
}

// A start doesn't pay for the folders' summaries: the page meta that
// backlinks and titles read leaves them out, and a folder listing works
// them out for its own pages and keeps them (a start once took twice as
// long, summing up every page for a page's backlinks).
func TestPageMetaLeavesSummariesToFolders(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "# A\n\nAy.\n\n[[b]]\n", "main/b": "# B\n\nBee.\n"})
	summarized := func() (n, some int) {
		cn.MetaMu.Lock()
		defer cn.MetaMu.Unlock()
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
	cn.FindBacklinks(nil, "main/b", cn.MetaPages(nil))
	cn.PageMeta(filepath.Join(cn.Cfg.Data, "main", "b.md"), "main/b")
	if n, some := summarized(); n+some != 0 {
		t.Fatalf("%d summaries worked out for backlinks and titles, %d kept", n, some)
	}
	if l, _ := cn.ListFolder(&shared.Req{}, "main", pagefiles.FolderAsk{}); len(l.Pages) != 2 || l.Pages[0].Summary != "Ay." {
		t.Fatalf("listing: %+v", l.Pages)
	}
	if n, _ := summarized(); n != 2 {
		t.Errorf("%d summaries kept after a listing, want 2", n)
	}
}

// A summary is kept only on the entry of the text it was worked out from:
// a page edited since its entry was made (another stamp) gives its new
// summary, but the old entry isn't marked as summed up with it.
func TestAFolderKeepsNoSummaryOnAnOlderEntry(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "# A\n\nFirst.\n"})
	p := pagefiles.PageFile{Slug: "main/a", Path: filepath.Join(cn.Cfg.Data, "main", "a.md")}
	e := cn.PageMetaEntryOf(p.Slug)
	accesstest.ByHand(t, cn.Access, "main/a.md", storeText("# A\n\nSecond.\n"))
	if got := cn.folderSummary(context.Background(), p.Slug, e); got != "Second." {
		t.Errorf("summary %q, want the edited text's", got)
	}
	cn.MetaMu.Lock()
	defer cn.MetaMu.Unlock()
	if cached := cn.MetaCache["main/a"]; cached.Summarized || cached.Summary != "" {
		t.Errorf("the older entry holds %q (summarized %v)", cached.Summary, cached.Summarized)
	}
}

// Settings without users (every user removed) still keep a space's folder
// a space's: a page refused there is refused with a space's words, and
// neither it nor a folder in it is offered for a page.
func TestASpacesFolderStaysOneOnceTheUsersAreGone(t *testing.T) {
	cn := testPages(t, nil)
	accesstest.Groups(t, cn.Access, nil, "alice:dev")
	accesstest.ByHand(t, cn.Access, layouttest.Space("dev", "docs/plan.md"), storeText("# Plan\n"))
	accesstest.ByHand(t, cn.Access, "main/notes/a.md", storeText("# A\n"))
	storetest.StartStores(t, cn.Store, cn.Settings()) // dev's store, its folder made by hand
	offered := func(user string) (paths []string) {
		for _, c := range cn.FolderChoices(&shared.Req{User: access.AsUser(user)}) {
			paths = append(paths, c.Path)
		}
		return paths
	}
	if got := offered("alice"); !slices.Contains(got, "dev/docs") {
		t.Fatalf("alice, in dev, is offered %q: the test asks nothing", got)
	}
	cn.Settings().Users = nil
	if got := cn.NotYoursFolder(layouttest.Space("dev", "x")).String(); got != "that folder is in no space of yours" {
		t.Errorf("dev/x refused with %q", got)
	}
	if got := offered(""); slices.ContainsFunc(got, func(f string) bool { return strings.HasPrefix(f, "dev") }) || !slices.Contains(got, "main/notes") {
		t.Errorf("the folders offered: %q", got)
	}
}
