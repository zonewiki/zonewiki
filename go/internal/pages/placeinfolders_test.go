package pages

import (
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

// A folder of a narrowed main space is asked by its place: to dana, an
// admin outside that space who writes the wiki's guide in it, the folder
// is none to move or to file a page in; alice, who writes there, is
// offered it.
func TestAFolderIsJudgedByItsPlace(t *testing.T) {
	cn := testPages(t, map[string]string{
		"main/wiki-guide": "# Guide\n\n@notes/x.md\n",
		"main/notes/x":    "# X\n", "dev/b": "# B\n",
	})
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "dana:dev")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = alice:owns\n")
	alice, dana := access.AsUser("alice"), access.AsUser("dana")
	if !cn.CanWrite(dana, "main/wiki-guide") || cn.CanSee(dana, "main/notes/x") {
		t.Fatal("dana writes the wiki's guide, and sees no other page of the main space")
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

// An import's folder is judged by its place too: the guide's line naming
// the index of a folder not there yet lets no one outside the main space
// import there, in the words of a folder it doesn't name.
func TestAnImportsFolderIsJudgedByItsPlace(t *testing.T) {
	cn := testPages(t, map[string]string{"main/wiki-guide": "# Guide\n\n@fresh/index.md\n", "main/x": "# X\n", "dev/b": "# B\n"})
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "dana:dev")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = alice:owns\n")
	dana := access.AsUser("dana")
	if !cn.CanWrite(dana, "main/wiki-guide") {
		t.Fatal("dana doesn't write the wiki's guide")
	}
	_, none := cn.checkImportFolder(dana, "main/nosuch")
	_, err := cn.checkImportFolder(dana, "main/fresh")
	if none == nil || err == nil || err.Error() != strings.ReplaceAll(none.Error(), "nosuch", "fresh") {
		t.Errorf("dana imports into main/fresh: %v; into one the guide doesn't name: %v", err, none)
	}
}
