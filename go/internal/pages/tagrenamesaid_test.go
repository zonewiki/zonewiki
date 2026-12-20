package pages

import "testing"

// A tag's rename made in part is told as such, by its kind; any other
// kind (made whole: "") says nothing.
func TestTagRenamedInPartSaid(t *testing.T) {
	for kind, want := range map[string]string{
		"later": string(msgTagRenamedInPartLater), "left": string(msgTagRenamedInPartLeft), "": "", "other": "",
	} {
		if got := TagRenamedInPartSaid(kind); got != want {
			t.Errorf("TagRenamedInPartSaid(%q) = %q, not %q", kind, got, want)
		}
	}
}
