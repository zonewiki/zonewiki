package wiki_test

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// slugsOf: the slugs of a folder's pages, in their order.
func slugsOf(l wiki.FolderList) []string {
	var out []string
	for _, p := range l.Pages {
		out = append(out, p.Slug)
	}
	return out
}

func TestAFolderListsWhatItsAskerFinds(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{
		"recipes/index":            "# Recipes\n\nWhat we cook.\n",
		"recipes/bread":            "# Bread\n\n- Flour, water and salt.\n",
		"recipes/apple-pie":        "---\ntldr: Grandma's.\n---\n# Apple Pie\n\nLong text.\n",
		"recipes/cakes/sponge":     "# Sponge\n",
		"recipes/cakes/tarts/lime": "# Lime\n",
		"recipes/hidden/x":         "---\ntags: noshare\n---\n# X\n",
		"spaces/~/alice/diary":     "# Diary\n",
		"spaces/~/bob/plans/x":     "# X\n",
		"spaces/dev/roadmap":       "# Roadmap\n",
	})
	wikitest.WithUsers(t, wk, "alice", "bob")
	alice := &wiki.Req{User: access.AsUser("alice")}

	l, ok := wk.ListFolder(alice, "recipes", wiki.FolderAsk{})
	if !ok || !reflect.DeepEqual(slugsOf(l), []string{"recipes/index", "recipes/apple-pie", "recipes/bread"}) {
		t.Fatalf("pages: %v %v", ok, slugsOf(l))
	}
	if l.Pages[1].Title != "Apple Pie" || l.Pages[1].Summary != "Grandma's." || l.Pages[2].Summary != "Flour, water and salt." ||
		l.Pages[0].Summary != "What we cook." {
		t.Errorf("titles and summaries: %+v", l.Pages)
	}
	want := []wiki.Subfolder{{Name: "cakes", Path: "recipes/cakes", Pages: 2}, {Name: "hidden", Path: "recipes/hidden", Pages: 1}}
	if !reflect.DeepEqual(l.Folders, want) {
		t.Errorf("folders: %+v", l.Folders)
	}

	// The whole subtree on request.
	deep, _ := wk.ListFolder(alice, "recipes/cakes", wiki.FolderAsk{Deep: true})
	if !reflect.DeepEqual(slugsOf(deep), []string{"recipes/cakes/tarts/lime", "recipes/cakes/sponge"}) {
		t.Errorf("subtree: %v", slugsOf(deep))
	}

	// By last edit, the index first all the same.
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(wk.Cfg.Data, "recipes/bread.md"), old, old); err != nil {
		t.Fatal(err)
	}
	byEdit, _ := wk.ListFolder(alice, "recipes", wiki.FolderAsk{ByEdit: true})
	if !reflect.DeepEqual(slugsOf(byEdit), []string{"recipes/index", "recipes/apple-pie", "recipes/bread"}) {
		t.Errorf("by edit: %v", slugsOf(byEdit))
	}
	if err := os.Chtimes(filepath.Join(wk.Cfg.Data, "recipes/apple-pie.md"), old.Add(-time.Hour), old.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	byEdit, _ = wk.ListFolder(alice, "recipes", wiki.FolderAsk{ByEdit: true})
	if !reflect.DeepEqual(slugsOf(byEdit), []string{"recipes/index", "recipes/bread", "recipes/apple-pie"}) {
		t.Errorf("by edit: %v", slugsOf(byEdit))
	}

	// Sharing mode leaves out what isn't for sharing, and a folder that
	// holds nothing else is none.
	sharing := &wiki.Req{User: access.AsUser("alice"), Sharing: true}
	if l, _ := wk.ListFolder(sharing, "recipes", wiki.FolderAsk{}); len(l.Folders) != 1 || l.Folders[0].Name != "cakes" {
		t.Errorf("sharing: %+v", l.Folders)
	}
	if _, ok := wk.ListFolder(sharing, "recipes/hidden", wiki.FolderAsk{}); ok {
		t.Error("a folder of a page not for sharing")
	}

	// The main space's top leaves out spaces/; a personal space's top is
	// its owner's alone, and spaces/ itself is no space's folder.
	top, ok := wk.ListFolder(alice, "", wiki.FolderAsk{})
	if !ok || len(top.Folders) != 1 || top.Folders[0].Path != "recipes" || top.Folders[0].Pages != 6 {
		t.Errorf("top: %+v", top.Folders)
	}
	if own, ok := wk.ListFolder(alice, "spaces/~/alice", wiki.FolderAsk{}); !ok || !reflect.DeepEqual(slugsOf(own), []string{"spaces/~/alice/diary"}) {
		t.Errorf("her own: %v", slugsOf(own))
	}
	for _, folder := range []string{"spaces/~/bob", "spaces/~/bob/plans", "spaces/dev", "spaces", "spaces/~", "nothing", "recipes/", "Recipes", "recipes/../recipes"} {
		if l, ok := wk.ListFolder(alice, folder, wiki.FolderAsk{}); ok || len(l.Pages)+len(l.Folders) > 0 {
			t.Errorf("%s: %+v", folder, l)
		}
	}
}

// A folder shows each page's summary as its text is now: an edit (a new
// mtime) shows the new one, not the one worked out before it.
func TestAFolderShowsTheSummaryOfThePageAsEdited(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"notes/a": "# A\n\nFirst.\n", "notes/b": "# B\n\nBee.\n"})
	summaries := func() []string {
		l, _ := wk.ListFolder(&wiki.Req{}, "notes", wiki.FolderAsk{})
		var out []string
		for _, p := range l.Pages {
			out = append(out, p.Summary)
		}
		return out
	}
	wk.FindBacklinks("notes/b") // the page meta, without summaries
	if got := summaries(); !reflect.DeepEqual(got, []string{"First.", "Bee."}) {
		t.Fatalf("summaries: %q", got)
	}
	file := filepath.Join(wk.Cfg.Data, "notes/a.md")
	if err := os.WriteFile(file, []byte("# A\n\nSecond.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(file, later, later); err != nil {
		t.Fatal(err)
	}
	if got := summaries(); !reflect.DeepEqual(got, []string{"Second.", "Bee."}) {
		t.Errorf("summaries after the edit: %q", got)
	}
}

// FoundFolder: the deepest of a folder and those it is in that holds a
// page, however deep below it the page is; none in the wiki's top, unless
// the top itself is asked for.
func TestFoundFolderIsTheDeepestThatHoldsAPage(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"index": "# Home\n", "recipes/deep/more/soup": "# Soup\n"})
	for dir, want := range map[string]string{"recipes/deep/new": "recipes/deep", "recipes/deep": "recipes/deep",
		"recipes/other/x": "recipes", "nowhere/x": ""} {
		if got, _ := wk.FoundFolder(&wiki.Req{}, dir); got != want {
			t.Errorf("FoundFolder(%q) = %q, want %q", dir, got, want)
		}
	}
	if _, ok := wk.FoundFolder(&wiki.Req{}, "nowhere/x"); ok {
		t.Error("FoundFolder(nowhere/x) found the top")
	}
	if _, ok := wk.FoundFolder(&wiki.Req{}, ""); !ok {
		t.Error("FoundFolder of the top found no page")
	}
}
