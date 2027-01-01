package access

import (
	"os"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// pastFoldersIn: rel lies in one of the folders.
func pastFoldersIn(rel string, folders []string) bool {
	return slices.ContainsFunc(folders, func(f string) bool { return strings.HasPrefix(rel, f+"/") })
}

// PastFolders holds every folder of whose files an asker sees the past,
// and none of whose they see nothing: a private space without a file any
// more is nobody's, as a closed one.
func TestPastFoldersAreThoseSeenInHistoryOnSQLiteToo(t *testing.T) {
	folders := []string{"main", "dev", "zeta", "gone", "kept", "old", "~/alice/home", "~/alice/plans", "~/alice/shut", "~/alice/trips", "~/bob/home"}
	pages := map[string]string{}
	for _, f := range folders {
		pages[f+"/a"] = "# A\n"
	}
	ac := testAccess(t, pages)
	withGroups(t, ac, nil, "alice:dev", "bob:zeta", "dana")
	for name, text := range map[string]string{"gone": "members = alice:owns\nended = yes\n", "kept": "members = alice:owns\nended = maybe\n",
		"old": "members = alice:owns\narchived = yes\n", "~alice/plans": "title = Plans\n", "~alice/shut": "title = Shut\nended = yes\n", "~alice/trips": "title = Trips\n"} {
		writeSpace(t, ac, name, text)
	}
	storetest.GitOn(t, ac.Store)
	file := ac.StatePath("spaces", "~alice", "trips")
	if err := os.Rename(file, file+".away"); err != nil {
		t.Fatal(err)
	}
	ac.TakeSpacesNow()
	t.Cleanup(func() { // the check at the test's end wants each page in a space
		_ = os.Rename(file+".away", file)
		ac.TakeSpacesNow()
	})
	narrow := AsUser("alice").WithSpaces([]string{"dev"})
	narrow.NoPrivate = true
	parts, err := ac.EveryPart()
	if err != nil {
		t.Fatal(err)
	}
	for who, user := range map[string]Asker{"alice": AsUser("alice"), "bob": AsUser("bob"), "dana": AsUser("dana"), "nobody": AsUser("nobody"), "no one": {},
		"a visitor": AsUser(store.Visitor), "alice for dev": narrow} {
		past, err := ac.PastFolders(user)
		if err != nil {
			t.Fatalf("%s: %v", who, err)
		}
		for _, f := range folders {
			if !storetest.KeptWhole() && !slices.Contains(parts, f) {
				continue // git keeps no store of a folder that is no space's (any more): there is no past to ask
			}
			sees := ac.CanSeeInHistory(user, f+"/a.md")
			if in := pastFoldersIn(f+"/a.md", past); in != sees {
				t.Errorf("%s: the past of %s is seen: %v, among %q: %v", who, f, sees, past, in)
			}
		}
	}
	if alice := AsUser("alice"); !ac.CanSeeInHistory(alice, "~/alice/plans/a.md") || ac.CanSeeInHistory(alice, "~/alice/trips/a.md") || ac.CanSeeInHistory(alice, "~/alice/shut/a.md") {
		t.Error("alice reads the past of plans, and of neither trips, without its file, nor shut")
	}
}

// Which private spaces are alice's can't be told: her past and her places
// are refused, but not a connection of hers without Private, nor bob, nor
// dana, an admin outside the main space, who reads its guide's past.
func TestPrivateSpacesUnreadStopTheirUserAloneOnSQLiteToo(t *testing.T) {
	ac := testAccess(t, map[string]string{"main/a": "# A\n", "~/alice/plans/a": "# A\n"})
	withGroups(t, ac, nil, "alice", "bob", "dana")
	pastFoldersAdminOutside(t, ac)
	writeSpace(t, ac, "~alice/plans", "title = Plans\n")
	storetest.GitOn(t, ac.Store)
	dir := ac.StatePath("spaces", "~alice")
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	ac.TakeSpacesNow()
	narrow := AsUser("alice").WithSpaces([]string{"main"})
	narrow.NoPrivate = true
	for who, c := range map[string]struct {
		user    Asker
		refused bool
	}{"alice": {AsUser("alice"), true}, "alice for main": {narrow, false}, "bob": {AsUser("bob"), false}, "dana": {AsUser("dana"), false}} {
		past, err := ac.PastFolders(c.user)
		if (err != nil) != c.refused || err == nil && !slices.Contains(past, "main") {
			t.Errorf("%s's past: %q, %v; want refused %v", who, past, err, c.refused)
		}
		// Nobody's scope covers what another user keeps, in either build.
		if in, err := ac.SeenPartsScope(c.user, ""); !c.refused && (err != nil || !in.Covers("main/a") || in.Covers("~/alice/plans/a")) {
			t.Errorf("%s's parts: %v, %v; want main's, not alice's plans", who, in, err)
		}
		if !storetest.KeptWhole() {
			continue // on git the places seen are the stores'
		}
		if in, err := ac.SeenPartsScope(c.user, ""); (err != nil) != c.refused || err == nil && !in.Covers("main/a") {
			t.Errorf("%s's places: %v, %v; want refused %v", who, in, err, c.refused)
		}
	}
}

// pastFoldersAdminOutside: dana, a user of ac's, an admin outside the main
// space, which is alice's and bob's.
func pastFoldersAdminOutside(t *testing.T, ac *Access) {
	t.Helper()
	ac.Settings().Users["dana"].Role = people.RoleAdmin
	writeSpace(t, ac, place.MainSpaceFile, "members = alice:owns, bob:writes\n")
}

// An admin outside the main space is given its folder for its guide's past,
// none where git keeps no store of it, and the error where the wiki's parts
// can't be told, never fewer folders.
func TestPastFoldersOfTheGuidesReaderOnSQLiteToo(t *testing.T) {
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice", "bob", "dana")
	pastFoldersAdminOutside(t, ac)
	dana := AsUser("dana")
	if past, err := ac.PastFolders(dana); err != nil || !slices.Contains(past, "main") || slices.Contains(past, "~/alice/home") {
		t.Errorf("dana's past: %q, %v; want main's and not alice's", past, err)
	}
	storetest.Unmade(t, ac.Store, "main")
	if past, err := ac.PastFolders(dana); err != nil || slices.Contains(past, "main") != storetest.KeptWhole() {
		t.Errorf("dana's past, no store of main's made: %q, %v", past, err)
	}
	if storetest.KeptWhole() {
		dir := ac.StatePath("spaces")
		mustDo(t, os.Chmod(dir, 0))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })
		ac.TakeSpacesNow()
	} else {
		mustDo(t, ac.TakeFolder(ac.Cfg)) // its stores not scanned yet
	}
	if past, err := ac.PastFolders(dana); err == nil {
		t.Errorf("dana's past, the parts untold: %q, no error", past)
	}
}
