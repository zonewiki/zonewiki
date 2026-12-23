package pages

import (
	"testing"
	"zonewiki/internal/layouttest"
)

// A noshare folder hides each page PlaceOf reads as in it: spelt in
// another case, with the long s or the Kelvin sign too, the space's own folder too; and each that
// strings.ToLower reads as in it (the dotted capital I, spaces/kİln), as
// it did before: a name that is part of another stays out of it.
func TestNoshareFolderHidesEverySpellingPlaceOfReadsAsIt(t *testing.T) {
	cn := testPages(t, nil)
	cn.Settings().NoshareFolder = []string{layouttest.Own("sam") + "/", layouttest.Space("kiln") + "/"}
	for slug, in := range map[string]bool{layouttest.Own("sam", "x"): true, layouttest.Own("SAM", "x"): true, layouttest.Own("ſam", "x"): true, "~/sam/HOME/x": true,
		layouttest.Space("Kiln", "x"): true, layouttest.Own("samuel", "x"): false, layouttest.Own("ſamuel", "x"): false, layouttest.Space("kİln", "x"): true} {
		if got := cn.inNoshareFolder(cn.Settings(), slug); got != in {
			t.Errorf("%s: in a noshare folder %v, want %v", slug, got, in)
		}
	}
}
