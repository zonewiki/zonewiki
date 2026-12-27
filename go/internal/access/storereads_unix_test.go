//go:build unix

package access

import (
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// What a user sees is listed past an entry that is no page (a pipe named
// as one), directly in a space's folder as below it; a folder of a space
// they see that can't be listed is the error; nothing of a space they
// don't see is either.
func TestSeenPagesPassOverAPipeAndRefuseAnUnlistedFolder(t *testing.T) {
	accessOnDiskOnly(t, "a page that is a pipe only a disk has")
	t.Parallel()
	ac := testAccess(t, map[string]string{"main/index": "# Home\n", "main/a/b": "# B\n", "dev/a/b": "# B\n"})
	withGroups(t, ac, nil, "alice:dev", "bob")
	storeReadsStores(t, ac)
	listed := func(user string) string {
		t.Helper()
		pages, err := ac.SeenPagesStrict(AsUser(user), "")
		if err != nil {
			return "refused"
		}
		var slugs []string
		for _, p := range pages {
			slugs = append(slugs, p.Slug)
		}
		slices.Sort(slugs)
		return strings.Join(slugs, " ")
	}
	for _, pipe := range []string{"main/pipe.md", "main/a/pipe.md", "dev/pipe.md"} {
		if err := syscall.Mkfifo(filepath.Join(ac.Cfg.Data, filepath.FromSlash(pipe)), 0o600); err != nil {
			t.Fatal(err)
		}
		if a, b := listed("alice"), listed("bob"); a != "dev/a/b main/a/b main/index" || b != "main/a/b main/index" {
			t.Errorf("past %s alice's pages are %q, bob's %q", pipe, a, b)
		}
	}
	accessUnlistable(t, ac.Cfg.Data, "dev/a/zz")
	if a, b := listed("alice"), listed("bob"); a != "refused" || b != "main/a/b main/index" {
		t.Errorf("with a folder of dev unlisted alice's pages are %q, bob's %q", a, b)
	}
}
