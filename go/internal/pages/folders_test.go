package pages

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

// pastContentSlugsOf: the slugs of a folder's pages, in their order.
func pastContentSlugsOf(l pagefiles.FolderList) []string {
	var out []string
	for _, p := range l.Pages {
		out = append(out, p.Slug)
	}
	return out
}

func TestAFolderListsWhatItsAskerFinds(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{
		"main/recipes/index":               "# Recipes\n\nWhat we cook.\n",
		"main/recipes/bread":               "# Bread\n\n- Flour, water and salt.\n",
		"main/recipes/apple-pie":           "---\ntldr: Grandma's.\n---\n# Apple Pie\n\nLong text.\n",
		"main/recipes/cakes/sponge":        "# Sponge\n",
		"main/recipes/cakes/tarts/lime":    "# Lime\n",
		"main/recipes/hidden/x":            "---\ntags: noshare\n---\n# X\n",
		layouttest.Own("alice", "diary"):   "# Diary\n",
		layouttest.Own("bob", "plans/x"):   "# X\n",
		layouttest.Space("dev", "roadmap"): "# Roadmap\n",
	})
	accesstest.Groups(t, cn.Access, nil, "alice", "bob:dev") // dev bob's alone
	alice := &shared.Req{User: access.AsUser("alice")}

	l, ok := cn.ListFolder(alice, "main/recipes", pagefiles.FolderAsk{})
	if !ok || !reflect.DeepEqual(pastContentSlugsOf(l), []string{"main/recipes/index", "main/recipes/apple-pie", "main/recipes/bread"}) {
		t.Fatalf("pages: %v %v", ok, pastContentSlugsOf(l))
	}
	if l.Pages[1].Title != "Apple Pie" || l.Pages[1].Summary != "Grandma's." || l.Pages[2].Summary != "Flour, water and salt." ||
		l.Pages[0].Summary != "What we cook." {
		t.Errorf("titles and summaries: %+v", l.Pages)
	}
	want := []pagefiles.Subfolder{{Name: "cakes", Path: "main/recipes/cakes", Pages: 2}, {Name: "hidden", Path: "main/recipes/hidden", Pages: 1}}
	if !reflect.DeepEqual(l.Folders, want) {
		t.Errorf("folders: %+v", l.Folders)
	}

	// The whole subtree on request.
	deep, _ := cn.ListFolder(alice, "main/recipes/cakes", pagefiles.FolderAsk{Deep: true})
	if !reflect.DeepEqual(pastContentSlugsOf(deep), []string{"main/recipes/cakes/tarts/lime", "main/recipes/cakes/sponge"}) {
		t.Errorf("subtree: %v", pastContentSlugsOf(deep))
	}

	// By last edit, the index first all the same.
	old := time.Now().Add(-time.Hour)
	x2Older(t, cn, "main/recipes/bread.md", old, "main/recipes/apple-pie.md")
	byEdit, _ := cn.ListFolder(alice, "main/recipes", pagefiles.FolderAsk{ByEdit: true})
	if !reflect.DeepEqual(pastContentSlugsOf(byEdit), []string{"main/recipes/index", "main/recipes/apple-pie", "main/recipes/bread"}) {
		t.Errorf("by edit: %v", pastContentSlugsOf(byEdit))
	}
	x2Older(t, cn, "main/recipes/apple-pie.md", old.Add(-time.Hour), "main/recipes/bread.md")
	byEdit, _ = cn.ListFolder(alice, "main/recipes", pagefiles.FolderAsk{ByEdit: true})
	if !reflect.DeepEqual(pastContentSlugsOf(byEdit), []string{"main/recipes/index", "main/recipes/bread", "main/recipes/apple-pie"}) {
		t.Errorf("by edit: %v", pastContentSlugsOf(byEdit))
	}

	// Sharing mode leaves out what isn't for sharing, and a folder that
	// holds nothing else is none.
	sharing := &shared.Req{User: access.AsUser("alice"), Sharing: true}
	if l, _ := cn.ListFolder(sharing, "main/recipes", pagefiles.FolderAsk{}); len(l.Folders) != 1 || l.Folders[0].Name != "cakes" {
		t.Errorf("sharing: %+v", l.Folders)
	}
	if _, ok := cn.ListFolder(sharing, "main/recipes/hidden", pagefiles.FolderAsk{}); ok {
		t.Error("a folder of a page not for sharing")
	}

	// The main space's top lists its own folders; a personal space's top
	// is its owner's alone, and spaces/ is no space's folder.
	top, ok := cn.ListFolder(alice, "main", pagefiles.FolderAsk{})
	if !ok || len(top.Folders) != 1 || top.Folders[0].Path != "main/recipes" || top.Folders[0].Pages != 6 {
		t.Errorf("top: %+v", top.Folders)
	}
	if own, ok := cn.ListFolder(alice, layouttest.Own("alice"), pagefiles.FolderAsk{}); !ok || !reflect.DeepEqual(pastContentSlugsOf(own), []string{layouttest.Own("alice", "diary")}) {
		t.Errorf("her own: %v", pastContentSlugsOf(own))
	}
	for _, folder := range []string{layouttest.Own("bob"), layouttest.Own("bob", "plans"), layouttest.Space("dev"), "spaces", "~", "nothing", "main/recipes/", "main/Recipes", "main/recipes/../recipes"} {
		if l, ok := cn.ListFolder(alice, folder, pagefiles.FolderAsk{}); ok || len(l.Pages)+len(l.Folders) > 0 {
			t.Errorf("%s: %+v", folder, l)
		}
	}
}

// A folder shows each page's summary as its text is now: an edit (a new
// mtime) shows the new one, not the one worked out before it.
func TestAFolderShowsTheSummaryOfThePageAsEdited(t *testing.T) {
	t.Parallel()
	folderShowsTheSummaryAsEdited(t)
}

// TestAFolderShowsTheSummaryOfThePageAsEdited on SQLite.
func TestOnSQLiteAFolderShowsTheSummaryOfThePageAsEdited(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAFolderShowsTheSummaryOfThePageAsEdited")
	folderShowsTheSummaryAsEdited(t)
}

// folderShowsTheSummaryAsEdited: TestAFolderShowsTheSummaryOfThePageAsEdited, on the store in use.
func folderShowsTheSummaryAsEdited(t *testing.T) {
	cn := testPages(t, map[string]string{"main/notes/a": "# A\n\nFirst.\n", "main/notes/b": "# B\n\nBee.\n"})
	summaries := func() []string {
		l, _ := cn.ListFolder(&shared.Req{}, "main/notes", pagefiles.FolderAsk{})
		var out []string
		for _, p := range l.Pages {
			out = append(out, p.Summary)
		}
		return out
	}
	cn.FindBacklinks(nil, "main/notes/b", cn.MetaPages(nil)) // the page meta, without summaries
	if got := summaries(); !reflect.DeepEqual(got, []string{"First.", "Bee."}) {
		t.Fatalf("summaries: %q", got)
	}
	accesstest.ByHand(t, cn.Access, "main/notes/a.md", storeText("# A\n\nSecond.\n"))
	if !storetest.KeptWhole() { // a new mtime on disk, as an edit gives
		later := time.Now().Add(time.Hour)
		if err := os.Chtimes(filepath.Join(cn.Cfg.Data, "main/notes/a.md"), later, later); err != nil {
			t.Fatal(err)
		}
	}
	if got := summaries(); !reflect.DeepEqual(got, []string{"Second.", "Bee."}) {
		t.Errorf("summaries after the edit: %q", got)
	}
}

// FoundFolder: the deepest of a folder and those it is in that holds a
// page, however deep below it the page is; none in the wiki's top, unless
// the top itself is asked for.
func TestFoundFolderIsTheDeepestThatHoldsAPage(t *testing.T) {
	cn := testPages(t, map[string]string{"main/index": "# Home\n", "main/recipes/deep/more/soup": "# Soup\n"})
	for dir, want := range map[string]string{"main/recipes/deep/new": "main/recipes/deep", "main/recipes/deep": "main/recipes/deep",
		"main/recipes/other/x": "main/recipes", "nowhere/x": ""} {
		if got, _ := cn.FoundFolder(&shared.Req{}, dir); got != want {
			t.Errorf("FoundFolder(%q) = %q, want %q", dir, got, want)
		}
	}
	if _, ok := cn.FoundFolder(&shared.Req{}, "nowhere/x"); ok {
		t.Error("FoundFolder(nowhere/x) found the top")
	}
	if _, ok := cn.FoundFolder(&shared.Req{}, "main"); !ok {
		t.Error("FoundFolder of the main space's top found no page")
	}
}

// No one's pages are listed nowhere by place alone, with no request whose
// asker HiddenPage would hide them from: the main space's top counts no
// page in no store (~/ghost/home/x, x_y/z, stray at the top), and a
// folder of no one's lists nothing, not even its own pages.
func TestNoOnesPagesAreListedNowhere(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{
		"main/index":  "# Home\n",
		"main/docs/a": "# A\n",
	})
	for _, rel := range []string{"~/ghost/home/x", "x_y/z", "stray"} { // in no store: no user ghost, no space x_y
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# Secret\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	accesstest.Users(t, cn.Access, "alice")
	l, ok := cn.ListFolder(nil, "main", pagefiles.FolderAsk{Deep: true})
	if !ok || !reflect.DeepEqual(pastContentSlugsOf(l), []string{"main/index", "main/docs/a"}) ||
		!reflect.DeepEqual(l.Folders, []pagefiles.Subfolder{{Name: "docs", Path: "main/docs", Pages: 1}}) {
		t.Errorf("the top: %v %v %+v", ok, pastContentSlugsOf(l), l.Folders)
	}
	for _, folder := range []string{"spaces", "~/ghost/home", "~/ghost", "x_y"} {
		if l, ok := cn.ListFolder(nil, folder, pagefiles.FolderAsk{Deep: true}); ok || len(l.Pages)+len(l.Folders) > 0 {
			t.Errorf("%s lists %v %+v", folder, pastContentSlugsOf(l), l.Folders)
		}
	}
}
