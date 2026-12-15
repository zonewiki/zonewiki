package tasks

import (
	"errors"
	"fmt"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// What listsLanded says keeps an error's own words where it has them: a
// refusal, a write said already (written or not) and a take-back in part
// are themselves; only a plain failure (a full disk naming a path) becomes
// the not-saved words, not written.
func TestListsLandedKeepsWhatAnErrorSaysOfItself(t *testing.T) {
	refused := refusal.RefuseAs(refusal.RefusedConflict, MsgListsChanged)
	made := pagefiles.MadeInPart("made in part", errors.New("x"))
	takeBack := fmt.Errorf("%w: denied", storage.ErrTakeBack)
	for _, err := range []error{refused, made, takeBack} {
		if got := listsLanded(err); got != err {
			t.Errorf("%v became %v", err, got)
		}
	}
	if !pagefiles.WrittenAnyway(listsLanded(made)) {
		t.Error("a write made in part is said as not written")
	}
	plain := listsLanded(errors.New("open /srv/wiki/.tasks.json-1: no space left on device"))
	if pagefiles.WrittenAnyway(plain) || plain.(interface{ Said() string }).Said() != shared.MsgListsNotSaved.With().String() {
		t.Errorf("a full disk: %v", plain)
	}
}
