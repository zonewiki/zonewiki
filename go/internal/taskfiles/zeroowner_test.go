package taskfiles

import (
	"errors"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/taskmodel"
)

// The store refuses the zero Owner (a field never set) wherever an owner's
// files are read strictly or written, with ErrNoOwner, whatever its Folder
// says: the fixture's keptIn files it at the wiki's top, where the shared
// tasks are, as OwnerFolder did before it asked Check. Nothing is
// written. Seen failing before the store asked Check (the registry was
// pended at _tasks/lists.json, the reads answered the shared tasks).
func TestTheStoreRefusesTheZeroOwner(t *testing.T) {
	f := newStore(t, "alice")
	f.write(t, "alice", []*Task{task("s1", taskmodel.SharedOwner(), "")}, nil, "Make")
	var zero Owner
	f.Lock()
	defer f.Unlock()
	refused := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, taskmodel.ErrNoOwner) {
			t.Errorf("%s of the zero owner: %v, want ErrNoOwner", what, err)
		}
	}
	_, err := f.WriteListsOf(zero, &Registry{})
	refused("WriteListsOf", err)
	_, err = f.WriteListsLocked(asker.User("alice"), zero, &Registry{})
	refused("WriteListsLocked", err)
	_, err = f.ReadListsStrict(zero)
	refused("ReadListsStrict", err)
	_, _, err = f.OwnerTasksStrict(zero)
	refused("OwnerTasksStrict", err)
	_, err = f.Files([]Owner{zero})
	refused("Files", err)
	refused("mayWrite", f.mayWrite(asker.User("alice"), zero))
	refused("FileMendedLocked", f.FileMendedLocked(asker.User("alice"), "Mend", []Owner{zero}, func(*Task) {}))
	if got := f.ReadLists(zero); len(got.Lists) != 0 {
		t.Errorf("ReadLists of the zero owner: %v", got.Lists)
	}
	if got := f.OpenOf(zero); len(got) != 0 {
		t.Errorf("OpenOf of the zero owner: the tasks %v", got)
	}
}
