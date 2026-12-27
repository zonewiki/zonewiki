package content

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
)

// A tag only a page bob doesn't see has is no tag to him, as one nobody
// has: in the main space, whose guide he reads, in a made space and in a
// home.
func TestTagRenameTellsNoHiddenPagesTag(t *testing.T) {
	cn := testContent(t, map[string]string{
		"main/wiki-guide": "# Guide\n", "main/hidden": "# H\n\n[[tasks: tag=ofmain]]\n",
		"dev/hidden":          "# H\n\n[[tasks: tag=ofdev]]\n",
		"~/alice/home/hidden": "# H\n\n[[tasks: tag=ofalice]]\n",
	})
	accesstest.Groups(t, cn.Access, nil, "alice:dev", "bob")
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = alice:owns\n")
	bob := access.AsUser("bob")
	if !cn.CanSee(bob, "main/wiki-guide") || cn.CanSee(bob, "main/hidden") {
		t.Fatal("bob reads the wiki's guide in the main space, and not its other page")
	}
	_, none := cn.CheckTagRename(bob, "nosuchtag", "other", false)
	if none == nil {
		t.Fatal("a tag nobody has is renamed")
	}
	for _, tag := range []string{"ofmain", "ofdev", "ofalice"} {
		if _, err := cn.CheckTagRename(bob, tag, "other", false); err == nil || err.Error() != none.Error() {
			t.Errorf("bob renames %s: %v; want %v", tag, err, none)
		}
		if _, err := cn.CheckTagRename(access.AsUser("alice"), tag, "other", false); err != nil {
			t.Errorf("alice renames %s: %v", tag, err)
		}
	}
}

// A backslash at a name's end would make the pipe after it in a filter
// (tag=b|c) the name's own; one inside a name is as good as any sign.
func TestTagRenameRefusesABackslashAtTheEnd(t *testing.T) {
	cn := testContent(t, map[string]string{"main/page": "# Page\n\n[[tasks: tag=b|c]]\n"})
	alice := access.AsUser("alice")
	for name, bad := range map[string]bool{`x\`: true, `x\\`: true, `x\y`: false} {
		_, err := cn.CheckTagRename(alice, "b", name, false)
		if got := err != nil && err.Error() == pages.MsgTagRenameBadName.With().String(); got != bad || !bad && err != nil {
			t.Errorf("a tag renamed to %q: %v", name, err)
		}
	}
}
