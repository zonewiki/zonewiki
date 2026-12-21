package access

// The pages IterPages walks and the paths SafePath refuses (test moved
// from the wiki's pages_ext_test.go).

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

func TestIterPagesSkipsUnderscoreAndHiddenFolders(t *testing.T) {
	t.Parallel()
	pages := map[string]string{"main/index": "# Home\n", "main/top": "# Top\n", "main/a/b/deep": "# Deep\n"}
	for _, skipped := range []string{"_assets/x", ".leaf/y", ".zone/y", ".git/objects/z", "a/_drafts/w", "a/.hidden/v"} {
		if store.OpenerInUse() == nil { // another store's rules refuse these names
			pages["main/"+skipped] = "# no\n"
		}
	}
	ac := testAccess(t, pages)
	var slugs []string
	for _, p := range ac.IterPages() {
		slugs = append(slugs, p.Slug)
		if filepath.Ext(p.Path) != ".md" {
			t.Errorf("not a page: %s", p.Path)
		}
	}
	sort.Strings(slugs)
	if !reflect.DeepEqual(slugs, []string{"main/a/b/deep", "main/index", "main/top"}) {
		t.Errorf("pages %q", slugs)
	}
	// What IterPages skips no route reads or writes; a page named _x is fine.
	for _, slug := range []string{"main/.leaf/index/n", "main/.zone/index/n", "main/.git/n", "main/_tasks/n", "main/a/_drafts/n", "main/a/.hidden/n", "main/a/../.leaf/n"} {
		if accessOpens(ac, slug) {
			t.Errorf("SafePath(%q) allowed", slug)
		}
	}
	for _, slug := range []string{"main/_notes", "main/a/_notes"} {
		if !accessOpens(ac, slug) {
			t.Errorf("SafePath(%q) refused", slug)
		}
	}
}

// oneStoreRules: the wiki's name rules under OneStore (rulesUnder).
var oneStoreRules = rulesUnder(func() place.StoreLayout { return place.OneStore })

// The wiki's file rule (fileOK, the store's NameRules.File) takes a file
// a page's name could be and an upload in each of the uploads' folders
// (place.UploadFolderGlobs), and nothing else: no temp file or staged
// copy (a leading "."), no upload in a folder no glob names or under a
// "*" no page's folder could be, nothing of .zone, .git or another "_"
// folder.
func TestTheFileRuleTakesUploads(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{"notes/x.pdf", "index.md", "_assets/x.png", "spaces/dev/_assets/plan.pdf", "spaces/~/alice/_assets/x.png",
		"spaces/~/alice/notes/_assets/n.png", "_tasks/files/0b6e-4f/_assets/f.txt", "spaces/dev/_tasks/files/t1/_assets/g.txt",
		"spaces/~/alice/_tasks/files/t1/_assets/h.txt", "spaces/~/alice/journal/_tasks/files/t1/_assets/j.txt",
		"_assets/Scan 1 (final).JPEG"} {
		if !fileOK(place.OneStore, rel) || !oneStoreRules.FileOK(rel) {
			t.Errorf("%q refused", rel)
		}
	}
	for _, rel := range []string{"_x/hand.pdf", ".x/y", ".zone/config", ".git/HEAD", "_assets/.x.png.tmp-1", "_assets/.moving-x.png",
		"_tasks/open.json", "_tasks/files/t1/notes.txt", "notes/_assets/z.png", "spaces/~/_assets/x.png", "spaces/~alice/_assets/x.png",
		"spaces/_x/_assets/x.png", "spaces/.x/_assets/x.png", "spaces/a:b/_assets/x.png", "spaces/con/_assets/x.png",
		"_tasks/files/_t/_assets/x.png", "spaces/~/alice/_x/_assets/x.png", "spaces/~/alice/~b/_assets/x.png", "_assets/a\x01b.png",
		"_assets/con.png", "_assets/x.", "_assets/", "_assets/sub/x.png", "../_assets/x.png", "_assets/../.zone/config",
		"spaces/~/alice/a/b/_assets/x.png", "_ASSETS/x.png", `spaces/"q/_assets/x.png`} {
		if oneStoreRules.FileOK(rel) {
			t.Errorf("%q taken", rel)
		}
	}
}

// The file rule takes the task files and registries (taskfiles.TaskRel)
// of each place's _tasks folder and of a list's folder in it, by their
// names, and nothing else under a _tasks folder: no other name, no
// registry in a list's folder, no folder no owner has, no "~" placed
// where no user's folder is.
func TestTheFileRuleTakesTaskFiles(t *testing.T) {
	t.Parallel()
	for _, rel := range []string{"_tasks/tasks.json", "_tasks/closed.json", "_tasks/closed-2026-03.json", "_tasks/lists.json",
		"_tasks/lists/shop/tasks.json", "_tasks/lists/shop/closed-2025-12.json", "spaces/dev/_tasks/closed.json",
		"spaces/dev/_tasks/lists.json", "spaces/~/alice/_tasks/tasks.json", "spaces/~/alice/_tasks/lists/own/closed.json",
		"spaces/~/alice/journal/_tasks/tasks.json"} {
		if !oneStoreRules.FileOK(rel) {
			t.Errorf("%q refused", rel)
		}
	}
	for _, rel := range []string{"_tasks/tasks.json.tmp", "_tasks/.tasks.json", "_tasks/closed-26-03.json", "_tasks/lists/shop/lists.json",
		"_tasks/lists/tasks.json", "_tasks/lists/shop/sub/tasks.json", "_tasks/lists/.x/tasks.json", "notes/_tasks/tasks.json",
		"spaces/~alice/_tasks/tasks.json", "spaces/~/_tasks/tasks.json", "spaces/dev/x/_tasks/tasks.json", "_tasks/files/t1/tasks.json",
		"spaces/~/alice/_tasks/files/t1/lists.json", "_TASKS/tasks.json", "_tasks/../.zone/tasks.json"} {
		if oneStoreRules.FileOK(rel) {
			t.Errorf("%q taken", rel)
		}
	}
}

// IterPagesStrict refuses a listing that skipped a folder it can't go
// into (its pages never seen, as IterPages leaves them out) and one that
// fails as a whole: its error, never fewer pages or none. The folder is
// unlisted not by its mode, which root reads past, but by a path too long
// for the system (accessUnlistable). A wiki whose folder became a file
// (ENOTDIR, as root too) fails as a whole, no store of it to be read:
// never an empty wiki.
func TestIterPagesStrictRefusesAFailedListing(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be listed only a disk has")
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# Home\n", "main/a/b": "# B\n", "main/c/d": "# D\n"})
	accessUnlistable(t, ac.Cfg.Data, "main/c")
	if pages, err := ac.IterPagesStrict(); err == nil || len(pages) != 0 {
		t.Errorf("a folder unlisted: %d pages, %v", len(pages), err)
	}
	if got := len(ac.IterPages()); got != 3 {
		t.Errorf("IterPages listed %d pages past the folder, not 3", got)
	}
	if err := os.Rename(ac.Cfg.Data, ac.Cfg.Data+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ac.Cfg.Data, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if pages, err := ac.IterPagesStrict(); err == nil || err.Error() != "a part of the wiki can't be read now" || len(pages) != 0 {
		t.Errorf("the wiki's folder a file: %d pages, %v; want the router's refusal", len(pages), err)
	}
}

// safeSlug's verdicts under OneStore, name by name: the page-name gate refuses and cleans
// the same however its parts are walked ("_" and "." only on a folder, never
// on the last part; "..", a bad rune or a device's name on any part).
func TestSafeSlugVerdicts(t *testing.T) {
	t.Parallel()
	for slug, want := range map[string]string{
		"notes/a": "notes/a", "a": "a", "a/_b": "a/_b", "_a/b": "", "a/./b": "a/b", "a//b": "a/b", "a/": "a",
		"a/b/..": "a", "a/..": "", "..": "", "../x": "", "notes/../../x": "", "": "", ".": "", "/a": "", "/etc/passwd": "",
		"_x": "_x", ".x": ".x", ".x/y": "", "a/.x": "a/.x", "a/.x/y": "", "a/_x/y": "", "a/b/_c": "a/b/_c",
		"~x/y": "", "spaces/~/alice/x": "spaces/~/alice/x", "spaces/~/alice/../..": "spaces", "spaces/~alice/x": "",
		`private\alice\diary`: "", "private./alice/diary": "", "private /alice/diary": "", "odd./x": "", "dots.": "",
		"notes/a ": "", `"quoted`: "", "nul": "", "aux/x": "", "notes/aux": "", "a:b": "", "notes:x/a": "",
		"Café/Über straße": "Café/Über straße", "日本/ページ": "日本/ページ", "a/b\u200b": "a/b\u200b", "a\nb": "", "a/..x": "a/..x", "a/..b/c": "",
		"git~1": "", "a/GIT~1/b": "", "a/.git": "", "a/\u200c.git": "", "zone~2/x": "",
	} {
		got, ok := safeSlug(place.OneStore, slug)
		if got != want || ok != (want != "") {
			t.Errorf("safeSlug(OneStore, %q) = %q, %v; want %q", slug, got, ok, want)
		}
	}
}

// TestSpaceStoreRulesJudgeBelowTheKey: the rules a space's store is held
// to under SpaceStores, asked of the names inside the space (as adopt's
// report asks them of a folder's head), are the wiki's rules of the rel
// the key's folder leads: a page, a file in a page's folder and an
// upload are shown; a dot or underscore folder, a name no page may have
// and a task file outside a _tasks folder's names are not.
func TestSpaceStoreRulesJudgeBelowTheKey(t *testing.T) {
	t.Parallel()
	ac := &Access{}
	for key, names := range map[string][2][]string{
		"dev":             {{"page.md", "notes/a.md", "notes/x.pdf", "_assets/x.png"}, {".github/w.yml", "_x/y.md", "a:b.md", "_tasks/x.json", "con.md"}},
		"~/alice/journal": {{"x.md", "_assets/x.png"}, {".obsidian/app.json", "_drafts/x.md"}},
	} {
		rules := ac.SpaceStoreRules(key)
		shown := func(rel string) bool {
			return storage.KindOf(rules, rel) == storage.KindPage || rules.FileOK(rel)
		}
		for _, rel := range names[0] {
			if !shown(rel) {
				t.Errorf("%s: %q not shown", key, rel)
			}
		}
		for _, rel := range names[1] {
			if shown(rel) {
				t.Errorf("%s: %q shown", key, rel)
			}
		}
	}
}
