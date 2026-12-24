package storetest

import (
	"os"
	"slices"
	"sync"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/taskfiles"
)

// MustParse: text read as a settings file.
func MustParse(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// EntriesUser: a user's section of a settings file, with more lines.
func EntriesUser(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// PastContentSelectiveSyncs: atomicfile.SyncFile swapped, till the test
// ends, for one that syncs nothing and keeps what it was asked to: a file's or folder's
// path. at, when not nil, is called at each before it is kept. Not for a
// test that runs in parallel.
func PastContentSelectiveSyncs(t *testing.T, at func(path string)) func() []string {
	var mu sync.Mutex
	var synced []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		path := f.Name()
		if at != nil {
			at(path)
		}
		mu.Lock()
		defer mu.Unlock()
		synced = append(synced, path)
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(synced)
	}
}

// MoveRefusedWith: whether err is a refusal of this kind.
func MoveRefusedWith(err error, kind refusal.Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == kind
}

// PendingListsLanded: a test's registry written (WriteListsOf: pending)
// and landed at once as Zonewiki's (CommitFilesLocked), as what a test
// sets up before what it tests; WriteListsOf's paths.
func PendingListsLanded(s *taskfiles.Store, owner taskfiles.Owner, r *taskfiles.Registry) ([]string, error) {
	paths, err := s.WriteListsOf(owner, r)
	if err != nil {
		return nil, err
	}
	return paths, s.CommitFilesLocked(asker.Asker{}, "Set up lists", false, paths...)
}
