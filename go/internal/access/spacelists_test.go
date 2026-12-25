package access

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/store"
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

// A made space's list names are named to who sees its tasks only, in
// whichever store the wiki is kept: the made spaces are the store's
// folders in spaces/, not the disk's.
func TestAMadeSpacesListNameIsHiddenFromAnOutsider(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	msg := "Rename #newplan to x"
	if got := ac.HideCommitNames(AsUser("outsider"), hidePrivateNamesCommit, msg, nil); got == msg {
		t.Errorf("frsh's list is named to an outsider: %q", got)
	}
	if got := ac.HideCommitNames(AsUser("owner"), hidePrivateNamesCommit, msg, nil); got != msg {
		t.Errorf("hidden from frsh's owner: %q", got)
	}
}

// Where the made spaces can't be listed (the store can't be opened, or
// spaces/ read), no list name is known: every one is hidden, never "no
// spaces, the names shown".
func TestTheSpacesListNamesAreHiddenWhereTheSpacesCantBeListed(t *testing.T) {
	t.Parallel()
	ac := spaceListsWiki(t)
	if _, ok := ac.spaceListNames(); !ok {
		t.Fatal("the names aren't read")
	}
	notDir := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(notDir, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ac.Cfg.Data = notDir // a folder that is a file: the store can't be opened, nor spaces/ listed
	if spaces, err := ac.madeSpaces(); err == nil {
		t.Errorf("the made spaces listed: %v", spaces)
	}
	if names, ok := ac.spaceListNames(); ok {
		t.Errorf("the names read: %v", names)
	}
	msg := "Rename #newplan to x"
	if got := ac.HideCommitNames(AsUser("outsider"), hidePrivateNamesCommit, msg, nil); got == msg {
		t.Errorf("frsh's list is named to an outsider: %q", got)
	}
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

// A made space whose folder has no repository and isn't on the list of
// those Zonewiki made (put there by hand, or the list older than it): the
// wiki's top is listed without it, and its lists' names stay hidden.
func TestASpacesFolderMadeByHandKeepsItsListNamesHidden(t *testing.T) {
	accessOnDiskOnly(t, "a repository per space, and the list of them")
	t.Parallel()
	ac := spaceListsWiki(t)
	storetest.GitOn(t, ac.Store)
	mustDo(t, os.RemoveAll(filepath.Join(ac.Cfg.Data, "frsh", ".git")))
	mustDo(t, store.ListRepos(ac.Cfg.Data, true, store.RepoMade{Key: "main", How: store.RepoByFormat}))
	storetest.ReadAgain(ac.Store)
	if spaces, err := ac.madeSpaces(); err != nil || len(spaces) > 0 {
		t.Fatalf("the top: %q, %v", spaces, err)
	}
	everMadeShown(t, ac, "made by hand", "newplan", false, AsUser("outsider"))
	everMadeShown(t, ac, "made by hand", "nolist", true, AsUser("outsider"))
}
