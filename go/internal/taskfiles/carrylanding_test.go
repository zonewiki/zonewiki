package taskfiles

import (
	"errors"
	"maps"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/storage"
)

// A move whose carry can't say what goes along (Carry's error: a folder
// of the task's files that can't all be listed) is refused before
// anything is placed: every file as it was, the error the write's.
func TestACarryThatCantSayWhatGoesRefusesTheWrite(t *testing.T) {
	t.Parallel()
	f := newStore(t, "alice")
	f.Groups = func(asker.Asker) []string { return []string{"garden", "yard"} }
	open, closed := partSeed()
	f.write(t, "alice", open, closed, "Make")
	unlisted := errors.New("the folder can't all be listed")
	f.Carry = func([]Moved) ([]storage.Write, []storage.Expect, error) { return nil, nil, unlisted }
	before := f.look(t)
	f.Lock()
	active, closedNow, err := f.ReadForWriteLocked(asker.User("alice"))
	if err == nil {
		for _, x := range active {
			if x.ID == "o1" {
				x.Owner = garden
				x.List = "beds"
			}
		}
		err = f.WriteBothLocked(asker.User("alice"), active, closedNow, "Move")
	}
	f.Unlock()
	if !errors.Is(err, unlisted) {
		t.Errorf("the write answers %v, want the carry's error", err)
	}
	if after := f.look(t); !maps.Equal(before.bytes, after.bytes) {
		t.Error("a file changed though the carry couldn't say what goes along")
	}
}
