package place_test

import (
	"testing"

	"zonewiki/internal/place"
)

// NameRune holds what a group's, space's or user's name may hold: small
// ASCII letters, digits and "-"; any other rune ends a name.
func TestNameRuneOnlyNameRunes(t *testing.T) {
	for _, r := range "az09-" {
		if !place.NameRune(r) {
			t.Errorf("%q is no name rune", r)
		}
	}
	for _, r := range "A_./~ é\x00" {
		if place.NameRune(r) {
			t.Errorf("%q is a name rune", r)
		}
	}
}
