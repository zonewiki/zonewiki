package pages

import (
	"strings"
	"testing"
)

// A tag's rename made in part is told as such, by its kind; any other
// kind (made whole: "") says nothing. What its user only reads is told
// beside either, and alone.
func TestTagRenamedInPartSaid(t *testing.T) {
	for kind, want := range map[string]string{
		"later": string(msgTagRenamedInPartLater), "left": string(msgTagRenamedInPartLeft), "": "", "other": "",
	} {
		if got := TagRenamedInPartSaid(kind, false); got != want {
			t.Errorf("TagRenamedInPartSaid(%q) = %q, not %q", kind, got, want)
		}
		if got := TagRenamedInPartSaid(kind, true); got != strings.TrimPrefix(want+". "+string(msgTagRenamedKept), ". ") {
			t.Errorf("TagRenamedInPartSaid(%q), some kept = %q", kind, got)
		}
	}
}
