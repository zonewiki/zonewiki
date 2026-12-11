package access

import (
	"encoding/json"
	"testing"
)

// A space where no one who can sign in writes (its owner disabled) is said
// with names [], never null, which the browser can't read.
func TestASpaceWhereNoOneWritesIsSaidWithNoNames(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "x", "members = alice:reads, erin:owns\n")
	raw, _ := json.Marshal(ac.WritersSaid(AsUser("alice"))["x"])
	if string(raw) != `{"names":[]}` {
		t.Errorf("who writes in x is said as %s", raw)
	}
}
