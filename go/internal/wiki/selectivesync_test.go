package wiki

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// selectiveSyncs: atomicfile.SyncFile swapped, till the test ends, for one
// that syncs nothing and keeps what it was asked to: a file's or folder's
// path. at, when not nil, is called at each before it is kept. Not for a
// test that runs in parallel.
func selectiveSyncs(t *testing.T, at func(path string)) func() []string {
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

// durablyWritten: path was written by atomicfile.WriteDurable: a temp file
// of it synced, its folder after.
func durablyWritten(synced []string, path string) bool {
	dir, base := filepath.Split(path)
	i := slices.IndexFunc(synced, func(s string) bool { return strings.HasPrefix(s, dir+"."+base+".tmp-") })
	return i >= 0 && slices.Contains(synced[i+1:], filepath.Clean(dir))
}

// The files whose old or cut copy would change who sees what, or break a
// recovery, are written durably: a space's file (its members set, an entry
// of a removed user taken out), a list registry, the data format, the
// records of a new task's uploads.
func TestTheFilesOfWhoSeesWhatAreWrittenDurably(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("a")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("b")+"\n")
	synced := selectiveSyncs(t, nil)
	writeUnsaved := func() error {
		wk.UnsavedFiles.Lock()
		defer wk.UnsavedFiles.Unlock()
		wk.LoadUnsaved()
		return wk.WriteUnsaved()
	}
	dev := wk.StatePath(people.SpaceFilesDir, "dev")
	for _, c := range []struct {
		path  string
		write func() error
	}{
		{dev, func() error {
			return wk.SetSpaceMembers("", "dev", []SpaceEntry{{Who: "bob", Role: people.SpaceOwns}, {Who: "alice", Role: people.SpaceWrites}})
		}},
		{dev, func() error { return wk.rewriteSpaceMembers("", "dev", map[string]string{"bob": ""}) }},
		{wk.TaskFiles.ListsPath(taskmodel.SharedOwner), func() error { mustList(t, wk, "alice", "shop", false); return nil }},
		{wk.FormatPath(), func() error { _, err := wk.WriteWikiFormat(store.WikiFormat); return err }},
		{wk.StatePath("unsaved-files.json"), writeUnsaved},
	} {
		before := len(synced())
		if err := c.write(); err != nil {
			t.Fatal(err)
		}
		if got := synced()[before:]; !durablyWritten(got, c.path) {
			t.Errorf("%s not written durably: synced %q", c.path, got)
		}
	}
}

// A watch file of 0 bytes (a write a crash of the host cut off) is none,
// and the next change writes it; one with anything in it that doesn't
// read stays as it is.
func TestAnEmptyWatchFileIsWrittenOver(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", " ", "{"} {
		wk := testWiki(t, map[string]string{"roadmap": "# Roadmap\n"})
		withUsers(t, wk, "alice")
		path := wk.WatchPath("alice")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil || os.WriteFile(path, []byte(text), 0o600) != nil {
			t.Fatal(err)
		}
		wk.SetWatch(access.AsUser("alice"), "roadmap", true)
		_, watched := wk.WatchesOf("alice").Watch["roadmap"]
		b, _ := os.ReadFile(path)
		if written := strings.Contains(string(b), "roadmap"); watched != (text == "") || written != (text == "") {
			t.Errorf("%q: watched %v, the file %q", text, watched, b)
		}
	}
}
