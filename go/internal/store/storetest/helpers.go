package storetest

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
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

// FileSettings: the settings s a test put together in memory written as the
// settings file path, their users (a password each) and groups, for the
// doors that read the file too (a space's member list written).
func FileSettings(t testing.TB, path string, s *people.Settings) {
	t.Helper()
	text := ""
	for _, name := range slices.Sorted(maps.Keys(s.Users)) {
		u := s.Users[name]
		text += EntriesUser(name, "groups = "+strings.Join(u.Groups, ", ")+"\n")
		if u.Role != "" {
			text += "role = " + u.Role + "\n"
		}
	}
	for _, group := range slices.Sorted(maps.Keys(s.Includes)) {
		text += "[group " + group + "]\nincludes = " + strings.Join(s.Includes[group], ", ") + "\n"
	}
	f, err := people.ParseConfig(text)
	if err == nil {
		_, err = people.LoadSettings(f)
	}
	if err == nil {
		err = settingsfile.Write(path, text)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// SyncsRecorded: atomicfile.SyncFile swapped, till the test
// ends, for one that syncs nothing and keeps what it was asked to: a file's or folder's
// path. at, when not nil, is called at each before it is kept. Not for a
// test that runs in parallel.
func SyncsRecorded(t *testing.T, at func(path string)) func() []string {
	plaintest.Alone(t)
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

// RefusedWith: whether err is a refusal of this kind.
func RefusedWith(err error, kind refusal.Refusal) bool {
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

// FilesIn: paths, each folder among them as the files in it: a landing is
// handed files, as whether a folder's lie as they did can't be told.
func FilesIn(t *testing.T, paths ...string) []string {
	t.Helper()
	var files []string
	for _, path := range paths {
		if st, err := os.Lstat(path); err != nil || !st.IsDir() {
			files = append(files, path) // one that is gone too: a deletion
			continue
		}
		if err := filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				files = append(files, p)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	return files
}
