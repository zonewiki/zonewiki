package content

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// testContent's pages are in the wiki's own store, whichever keeps it:
// content reads them back (ListPages), so that a test of what someone
// doesn't see never passes because the page isn't there at all.
func TestTestContentPutsItsPagesInTheWikisStore(t *testing.T) {
	cn := testContent(t, map[string]string{"main/x": "# X\n\n[[tasks: list=jam]]\n"})
	accesstest.Users(t, cn.Access, "alice")
	ref := mustList(t, sharedtest.HoldPages(t, cn), cn, "alice", "jam", false)
	if got, _, _ := cn.ListPages(&shared.Req{User: access.AsUser("alice")}, ref); len(got) != 1 || got[0].Slug != "main/x" {
		t.Errorf("the pages with jam's embed: %+v, want main/x", got)
	}
}
