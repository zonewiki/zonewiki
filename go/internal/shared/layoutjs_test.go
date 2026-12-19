package shared

import (
	"io/fs"
	"regexp"
	"testing"

	"zonewiki/internal/place"
)

// js/layout.js, in the browser code built into the binary (BuiltInPublic),
// spells the two folders the browser code needs (SPACES, USERS) once; they
// are package place's SpacesDir and UsersDir, and the test fails when the
// two drift apart.
func TestLayoutJSHoldsPlacesFolders(t *testing.T) {
	b, err := fs.ReadFile(BuiltInPublic, "js/layout.js")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"SPACES": place.SpacesDir, "USERS": place.UsersDir} {
		m := regexp.MustCompile(`(?m)^export const ` + name + ` = '([^']*)';`).FindSubmatch(b)
		if m == nil {
			t.Errorf("layout.js has no `export const %s = '…';`", name)
		} else if string(m[1]) != want {
			t.Errorf("layout.js %s = %q, place has %q", name, m[1], want)
		}
	}
}
