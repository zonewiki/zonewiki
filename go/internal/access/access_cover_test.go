package access

// Who reads the name of a task list in a commit's message (HideCommitNames,
// listChangeHidden: told by the registries as the commit had them), and
// the small decisions of who may do or see what beside it: the public
// mode, managing a list, the spaces offered for a new one, the folders
// that hold places, uploads, unsaved files, the guide's folders, the
// spaces the task tools reach and the private spaces search offers.

import (
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// A wiki is public only with users to tell its visitors from.
func TestPublicModeNeedsUsers(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	ac.Cfg.Public = store.PublicView
	if got := ac.PublicMode(); got != "" {
		t.Errorf("without users: %q", got)
	}
	withUsers(t, ac, "alice")
	if got := ac.PublicMode(); got != store.PublicView {
		t.Errorf("with users: %q", got)
	}
}

// A waiting upload is its uploader's alone, never a visitor's, though
// visitors' uploads are by that name.
func TestUploadedByVisitorNever(t *testing.T) {
	t.Parallel()
	if UploadedBy(AsUser(store.Visitor), store.Visitor) {
		t.Error("a visitor's upload is a visitor's")
	}
	if UploadedBy(AsUser("bob"), "alice") {
		t.Error("alice's upload is bob's")
	}
	if !UploadedBy(AsUser("alice"), "alice") {
		t.Error("alice's upload isn't hers")
	}
}

// The wiki's guide pulls pages from the main space's folder only: not
// from the places' folders nor Zonewiki's own (_…, .…).
func TestGuidePullRefusesOwnFolders(t *testing.T) {
	t.Parallel()
	for rel, want := range map[string]bool{
		"notes/a.md":      true,
		"a.md":            true,
		"spaces/dev/a.md": false,
		"Private/a.md":    false,
		"groups/a.md":     false,
		"_tasks/a.md":     false,
		".zone/a.md":      false,
		"notes/_assets/a": false,
		"notes/../x/a.md": false,
		"":                false,
		"/etc/passwd":     false,
	} {
		if got := InMainFolder(rel); got != want {
			t.Errorf("InMainFolder(%q) = %v", rel, got)
		}
	}
}

// Without users nothing is kept nowhere; with them private/ and groups/
// and the name spaces at the top are.
func TestKeptNowhereWithoutUsers(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	if _, _, ok := ac.KeptNowhere("private/x.md"); ok {
		t.Error("without users private/ is nowhere")
	}
	withUsers(t, ac, "alice")
	if folder, spaces, ok := ac.KeptNowhere("Private/x.md"); !ok || spaces || folder != "private" {
		t.Errorf("private/: %q %v %v", folder, spaces, ok)
	}
	if folder, spaces, ok := ac.KeptNowhere("Spaces.md"); !ok || !spaces || folder != place.SpacesDir {
		t.Errorf("spaces.md: %q %v %v", folder, spaces, ok)
	}
	if _, _, ok := ac.KeptNowhere("notes/x.md"); ok {
		t.Error("notes/ is nowhere")
	}
}

// The guide's history is the main space's; a space's is its own.
func TestGuidePastIsMainSpace(t *testing.T) {
	t.Parallel()
	if got := (place.Place{Kind: place.OfGuide}).SpaceOfPast(); got != place.Everyone() {
		t.Errorf("the guide's: %+v", got)
	}
	dev := SpacePlace("dev")
	if got := dev.SpaceOfPast(); got != dev {
		t.Errorf("dev's: %+v", got)
	}
}
