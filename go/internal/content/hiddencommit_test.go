package content

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/store/storetest"
)

// A commit by hand of files hidden from everyone alone, in a space's own
// .zone/ too (an adopted repository's from an older Zonewiki, which took
// its .zone/ out in these words), is left out of Changes for everyone, as
// any commit of nothing its reader sees; the commit after it is listed.
func TestACommitOfHiddenFilesAloneIsLeftOut(t *testing.T) {
	storeOnDiskOnly(t, "hidden files git tracked, and their untracking")
	t.Parallel()
	cn := testContent(t, nil)
	storetest.GitOn(t, cn.Store)
	hidden := map[string]bool{}
	for _, rel := range []string{".zone/config", ".zonefoo/x.md"} {
		pastContentWriteRel(t, cn, "main/"+rel, "x\n")
		r5GitOut(t, cn, "add", "-f", rel)
		r5GitOut(t, cn, "commit", "-q", "-m", "Track it")
		hidden[r5GitOut(t, cn, "rev-parse", "HEAD")] = true
		r5GitOut(t, cn, "rm", "-q", "--cached", rel)
		r5GitOut(t, cn, "commit", "-q", "-m", "Stop keeping Zonewiki's own files in git")
		hidden[r5GitOut(t, cn, "rev-parse", "HEAD")] = true
	}
	pastContentWriteRel(t, cn, "main/seen.md", "# Seen\n")
	r5GitOut(t, cn, "add", "seen.md")
	r5GitOut(t, cn, "commit", "-q", "-m", "Create main/seen")
	for _, users := range []bool{false, true} {
		if users {
			accesstest.Users(t, cn.Access, "alice")
		}
		for _, user := range []access.Asker{access.AsUser(""), access.AsUser("alice")} {
			entries := plaintest.Must(cn.WikiChanges(user, history.ChangesOf{}, 10))
			if len(entries) == 0 || string(entries[0].Sha.ID) != r5GitOut(t, cn, "rev-parse", "HEAD") {
				t.Fatalf("users %v, %v: the commit of a page isn't listed: %+v", users, user, entries)
			}
			for _, e := range entries {
				if hidden[string(e.Sha.ID)] {
					t.Errorf("users %v, %v: listed: %+v", users, user, e)
				}
			}
		}
	}
}
