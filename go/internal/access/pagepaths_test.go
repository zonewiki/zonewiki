package access

// The pages IterPages walks and the paths SafePath refuses (test moved
// from the wiki's pages_ext_test.go).

import (
	"path/filepath"
	"reflect"
	"sort"
	"testing"
)

func TestIterPagesSkipsUnderscoreAndHiddenFolders(t *testing.T) {
	t.Parallel()
	pages := map[string]string{"index": "# Home\n", "top": "# Top\n", "a/b/deep": "# Deep\n"}
	for _, skipped := range []string{"_assets/x", ".leaf/y", ".zone/y", ".git/objects/z", "a/_drafts/w", "a/.hidden/v"} {
		pages[skipped] = "# no\n"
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
	if !reflect.DeepEqual(slugs, []string{"a/b/deep", "index", "top"}) {
		t.Errorf("pages %q", slugs)
	}
	// What IterPages skips no route reads or writes; a page named _x is fine.
	for _, slug := range []string{".leaf/index/n", ".zone/index/n", ".git/n", "_tasks/n", "a/_drafts/n", "a/.hidden/n", "a/../.leaf/n"} {
		if ac.SafePath(slug) != "" {
			t.Errorf("SafePath(%q) allowed", slug)
		}
	}
	for _, slug := range []string{"_notes", "a/_notes"} {
		if ac.SafePath(slug) == "" {
			t.Errorf("SafePath(%q) refused", slug)
		}
	}
}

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
		"spaces/~/alice/_tasks/files/t1/_assets/h.txt", "_assets/Scan 1 (final).JPEG"} {
		if !fileOK(rel) || !pageRules.FileOK(rel) {
			t.Errorf("%q refused", rel)
		}
	}
	for _, rel := range []string{"_x/hand.pdf", ".x/y", ".zone/config", ".git/HEAD", "_assets/.x.png.tmp-1", "_assets/.moving-x.png",
		"_tasks/open.json", "_tasks/files/t1/notes.txt", "notes/_assets/z.png", "spaces/~/_assets/x.png", "spaces/~alice/_assets/x.png",
		"spaces/_x/_assets/x.png", "spaces/.x/_assets/x.png", "spaces/a:b/_assets/x.png", "spaces/con/_assets/x.png",
		"_tasks/files/_t/_assets/x.png", "spaces/~/alice/_x/_assets/x.png", "spaces/~/alice/~b/_assets/x.png", "_assets/a\x01b.png",
		"_assets/con.png", "_assets/x.", "_assets/", "_assets/sub/x.png", "../_assets/x.png", "_assets/../.zone/config",
		"spaces/~/alice/a/b/_assets/x.png", "_ASSETS/x.png", `spaces/"q/_assets/x.png`} {
		if pageRules.FileOK(rel) {
			t.Errorf("%q taken", rel)
		}
	}
}
