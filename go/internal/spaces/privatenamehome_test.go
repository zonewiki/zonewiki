package spaces

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
)

// privateNameHomeNone: nothing was written for alice's private space name:
// no file of it in .zone/spaces/.
func privateNameHomeNone(t *testing.T, wk *spacesTestWiki, name string) {
	t.Helper()
	if there, err := wk.SpaceFileThere(PrivateSpaceFile("alice", name)); there || err != nil {
		t.Errorf("a private space's file %s: %v", name, err)
	}
}

// No private space is made named home, the name of the personal space,
// as typed in any case, and nothing is written; index is refused as
// before, with its own reason.
func TestAPrivateSpaceIsNeverMadeNamedHome(t *testing.T) {
	wk := spacesSpacesWiki(t)
	alice := access.AsUser("alice")
	for text, want := range map[string]string{
		"home":    `"home" can't be a private space's name: it is the name of your personal space.`,
		" Home ":  `"home" can't be a private space's name: it is the name of your personal space.`,
		"index":   `"index" can't be a private space's name: it is the name of its home page.`,
		"journal": "",
	} {
		wk.WithPagesLocked(func(ph shared.PagesHeld) {
			_, err := wk.MakePrivateSpaceOp(ph, alice, text, "")
			if want == "" && err != nil || want != "" && (err == nil || err.Error() != want) {
				t.Errorf("%q: %v", text, err)
			}
		})
	}
	privateNameHomeNone(t, wk, "home")
	privateNameHomeNone(t, wk, "index")
}
