package pages

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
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
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "dana:dev")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = alice:owns\n")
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

// An import's folder is judged by its place too: the guide pulling in the
// index of a folder not there yet (and the page of the name PlaceIn asks
// by) lets no one outside the main space import there, in the words of a
// folder it doesn't name.
func TestAnImportsFolderIsJudgedByItsPlaceNotByAPageInIt(t *testing.T) {
	cn := testPages(t, map[string]string{"main/wiki-guide": "# Guide\n\n@fresh/page.md\n@fresh/index.md\n", "main/x": "# X\n", "dev/b": "# B\n"})
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "dana:dev")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = alice:owns\n")
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "main", "wiki-guide.md")})
	dana := access.AsUser("dana")
	if !cn.CanWrite(dana, "main/fresh/index") {
		t.Fatal("dana doesn't write the index the guide pulls in")
	}
	_, none := cn.checkImportFolder(dana, "main/nosuch")
	_, err := cn.checkImportFolder(dana, "main/fresh")
	if none == nil || err == nil || err.Error() != strings.ReplaceAll(none.Error(), "nosuch", "fresh") {
		t.Errorf("dana imports into main/fresh: %v; into one the guide doesn't name: %v", err, none)
	}
}
