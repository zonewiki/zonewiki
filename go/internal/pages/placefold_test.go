package pages

import (
	"testing"
)

// A noshare folder hides each page PlaceOf reads as in it: spelt in
// another case, with the long s or the Kelvin sign too; and each that
// strings.ToLower reads as in it (the dotted capital I, spaces/kİln), as
// it did before: a name that is part of another stays out of it.
func TestNoshareFolderHidesEverySpellingPlaceOfReadsAsIt(t *testing.T) {
	cn := testPages(t, nil)
	cn.Settings().NoshareFolder = []string{"spaces/~/sam/", "spaces/kiln/"}
	for slug, in := range map[string]bool{"spaces/~/sam/x": true, "spaces/~/SAM/x": true, "spaces/~/ſam/x": true, "ſpaces/~/sam/x": true,
		"spaces/Kiln/x": true, "spaces/~/samuel/x": false, "spaces/~/ſamuel/x": false, "spaces/kİln/x": true} {
		if got := cn.InNoshareFolder(slug); got != in {
			t.Errorf("%s: in a noshare folder %v, want %v", slug, got, in)
		}
	}
}
