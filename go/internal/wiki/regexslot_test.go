package wiki

import (
	"context"
	"testing"
)

// One user's searches for a pattern leave the others a slot, and one past
// their own waits until its request ends, not for ever, taking none.
func TestARegexSlotIsWaitedForAsLongAsTheRequest(t *testing.T) {
	t.Parallel()
	wk := NewWiki()
	ended, end := context.WithCancel(context.Background())
	end()
	var held []func()
	for len(held) <= 1000 {
		free, err := wk.RegexSlot(ended, "anna")
		if err != nil {
			break
		}
		held = append(held, free)
	}
	if n := len(held); n == 0 || n > 1000 {
		t.Fatalf("anna has %d slots at once", n)
	}
	free, err := wk.RegexSlot(ended, "ben")
	if err != nil {
		t.Fatalf("ben beside anna: %v", err)
	}
	free()
	held[0]()
	if _, err := wk.RegexSlot(ended, "anna"); err != nil {
		t.Errorf("one given back: %v", err)
	}
}
