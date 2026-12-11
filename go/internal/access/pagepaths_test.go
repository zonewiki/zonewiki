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
