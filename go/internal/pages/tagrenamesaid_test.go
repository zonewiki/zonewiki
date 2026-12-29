package pages

import (
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// A tag's rename made in part is told as such, by its kind; any other
// kind (made whole: "") says nothing. What its user only reads is told
// beside either, and alone.
func TestTagRenamedInPartSaid(t *testing.T) {
	for kind, want := range map[storage.LeftWhy]string{
		storage.LeftUncommitted: string(msgTagRenamedInPartUncommitted), storage.LeftNewChanged: string(msgTagRenamedInPartChanged),
		storage.LeftOldChanged: string(msgTagRenamedInPartChanged), storage.LeftFailed: string(msgTagRenamedInPartFailed), "": "", "other": "",
	} {
		if got := TagRenamedInPartSaid(kind, false, 0); got != want {
			t.Errorf("TagRenamedInPartSaid(%q) = %q, not %q", kind, got, want)
		}
		if got := TagRenamedInPartSaid(kind, true, 0); got != strings.TrimPrefix(want+". "+string(msgTagRenamedKept), ". ") {
			t.Errorf("TagRenamedInPartSaid(%q), some kept = %q", kind, got)
		}
	}
}

// The settings kept are said by their number alone, after what else is
// left; none, or no number of any, says nothing.
func TestTagRenamedSaysTheSettingsKept(t *testing.T) {
	t.Parallel()
	one := "1 filter tab or setting for new tasks keeps the old tag: you can't change it, or the new name doesn't fit there"
	three := "3 filter tabs or settings for new tasks keep the old tag: you can't change them, or the new name doesn't fit there"
	for n, want := range map[int]string{-1: "", 0: "", 1: one, 3: three} {
		if got := TagRenamedInPartSaid("", false, n); got != want {
			t.Errorf("%d kept: %q", n, got)
		}
	}
	if got := TagRenamedInPartSaid(storage.LeftFailed, true, 3); got != string(msgTagRenamedInPartFailed)+". "+string(msgTagRenamedKept)+". "+three {
		t.Errorf("all three: %q", got)
	}
}
