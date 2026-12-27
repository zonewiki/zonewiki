package access

import (
	"testing"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// spaceListsWiki: a wiki with a made space, frsh, owned by owner, whose
// registry (landed in the wiki's store, whichever keeps it) has the list
// newplan; outsider is in no space.
func spaceListsWiki(t *testing.T) *Access {
	t.Helper()
	ac, _ := configAccess(t, storetest.EntriesUser("owner", "")+storetest.EntriesUser("outsider", ""))
	writeSpace(t, ac, "frsh", "members = owner:owns\n")
	reg := ac.TaskFiles.ListsPath(taskmodel.SpaceOwner("frsh"))
	putTestFile(t, ac, strictFindRel(t, ac, reg), `{"lists": [{"name": "newplan"}]}`+"\n")
	storetest.StartStores(t, ac.Store, ac.Settings()) // frsh's store, its folder made by hand
	return ac
}

// The strict listing under a space's folder is that space's pages to who
// sees it, and none to who doesn't, in either store.
func TestSeenPagesStrictListsNoUnseenSpaceOnSQLiteToo(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	putTestFile(t, ac, "frsh/plan.md", "# Plan\n")
	for user, want := range map[string]int{"owner": 1, "outsider": 0} {
		if got, err := ac.SeenPagesStrict(AsUser(user), "frsh"); err != nil || len(got) != want {
			t.Errorf("%s under frsh: %v, %v; want %d pages", user, got, err, want)
		}
	}
}
