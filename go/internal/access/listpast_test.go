package access

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/pagefiles"
)

// listPastSlugs: the slugs of pages, by name.
func listPastSlugs(pages []pagefiles.PageFile) []string {
	var out []string
	for _, p := range pages {
		out = append(out, p.Slug)
	}
	slices.Sort(out)
	return out
}

// Who finds which page doesn't change where a space's store can't be
// listed: who isn't in dev finds every page they did, who is all but
// dev's, and nobody one of a place they aren't in. The spaces before and
// after dev in a listing are both among them.
func TestVisiblePagesPastAStoreThatCantBeListed(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be read")
	ac := testAccess(t, map[string]string{"art/a": "# A\n", "dev/d": "# D\n", "main/m": "# M\n",
		"~/alice/home/h": "# H\n", "~/bob/home/h": "# H\n"})
	withGroups(t, ac, nil, "alice:art", "bob:dev")
	storeReadsStores(t, ac)
	want := map[string][]string{
		"alice": {"art/a", "main/m", "~/alice/home/h"},
		"bob":   {"dev/d", "main/m", "~/bob/home/h"},
	}
	for who, pages := range want {
		if got := listPastSlugs(ac.VisiblePages(AsUser(who))); !slices.Equal(got, pages) {
			t.Fatalf("%s finds %q, want %q", who, got, pages)
		}
	}
	shut := filepath.Join(ac.Cfg.Data, "dev")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	want["bob"] = []string{"main/m", "~/bob/home/h"}
	for who, pages := range want {
		if got := listPastSlugs(ac.VisiblePages(AsUser(who))); !slices.Equal(got, pages) {
			t.Errorf("with dev shut %s finds %q, want %q", who, got, pages)
		}
	}
	if got := listPastSlugs(ac.IterPages()); !slices.Equal(got, []string{"art/a", "main/m", "~/alice/home/h", "~/bob/home/h"}) {
		t.Errorf("with dev shut the wiki lists %q", got)
	}
}
