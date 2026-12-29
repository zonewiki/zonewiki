package access

import (
	"slices"
	"testing"
	"zonewiki/internal/place"
)

// Move folder… offers each user the spaces they write in, a private one, the
// personal among them, by its lock, its title and, where another has it too,
// its name, each with who sees what is put there;
// another's space isn't named.
func TestMoveFolderOffersEachUserTheirSpaces(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	withGroups(t, ac, nil, "alice:dev", "bob")
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	writeSpace(t, ac, "~alice/home", "title = Journal\n")
	for who, want := range map[string][]string{
		"alice": {"main|the main space: its members see it", "dev|dev: its members see it", "~/alice/home|🔒 Journal (home): only you",
			"~/alice/journal|🔒 Journal (journal): only you"},
		"bob": {"main|the main space: its members see it", "~/bob/home|🔒 Private: only you"},
	} {
		var got []string
		for _, f := range ac.FolderTargets(AsUser(who)) {
			got = append(got, f.Folder+"|"+f.Title)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s is offered %q, want %q", who, got, want)
		}
	}
}

// Where only text can stand, a place's sign is a character before the label.
func TestSignedTextPutsThePlacesSignBeforeTheLabel(t *testing.T) {
	t.Parallel()
	for p, want := range map[place.Place]string{
		{Kind: place.OfUser, Name: "alice"}: "🔒 Plans",
		{Kind: place.OfSpace, Name: "dev"}:  "👥 Plans",
		place.Everyone():                    "Plans",
	} {
		if got := SignedText(p, "Plans"); got != want {
			t.Errorf("%+v: %q, want %q", p, got, want)
		}
	}
}
