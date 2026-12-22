package pages

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
)

// A folder of a narrowed main space is asked by its place where the wiki's
// guide pulls in pages of it: dana, an admin outside that space, writes
// those pages, yet the folder is none to her to move or to file a
// page in; alice, who writes there, is offered it.
func TestAFolderIsJudgedByItsPlaceNotByAPageInIt(t *testing.T) {
	cn := testPages(t, map[string]string{
		"main/wiki-guide": "# Guide\n\n@notes/page.md\n@notes/x.md\n",
		"main/notes/page": "# Page\n", "main/notes/x": "# X\n", "dev/b": "# B\n",
	})
	withGroups(t, cn, nil, "alice:dev", "dana:dev")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	writeSpace(t, cn, place.MainSpaceFile, "members = alice:owns\n")
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "main", "wiki-guide.md")})
	alice, dana := access.AsUser("alice"), access.AsUser("dana")
	if !cn.CanWrite(dana, "main/notes/x") || cn.CanSee(dana, "main/notes/other") {
		t.Fatal("dana writes what the guide pulls in, and sees no other page there")
	}
	_, none := cn.CheckFolderMove(dana, "main/nosuch", "dev/notes", "")
	if _, err := cn.CheckFolderMove(dana, "main/notes", "dev/notes", ""); none == nil || !foldersRefused(err, refusal.RefusedNotFound) {
		t.Errorf("dana moves main/notes: %v; one that isn't there: %v", err, none)
	}
	offered := func(user access.Asker) bool {
		return slices.ContainsFunc(cn.FolderChoices(&shared.Req{User: user}), func(c pagefiles.FolderChoice) bool { return c.Path == "main/notes" })
	}
	if offered(dana) || !offered(alice) {
		t.Errorf("main/notes offered to dana: %v, to alice: %v; want alice alone", offered(dana), offered(alice))
	}
}
