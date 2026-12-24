package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// A page moved into a made or a private space, noted landed there, then the
// space's file gone or its user no more in the settings: the start's scan
// lists no such store, so the new page reads as not there while its file is.
// It isn't gone: the removal waits, and the start after the space is back
// finishes the move. With the new file gone too, the removal is left.
func TestFinishUnlistedSpaceIsNoGoneCopy(t *testing.T) {
	for name, c := range map[string]struct {
		key, file string
		users     []string // while the space isn't listed
		keepFile  bool     // the space's file stays
		fileGone  bool     // the new page's file goes too
		after     []string // the parts once the space is back; nil: the move finished
	}{
		"made, its file gone":              {"dev", "dev", []string{"alice"}, false, false, nil},
		"private, its file gone":           {"~/alice/journal", "~alice/journal", []string{"alice"}, false, false, nil},
		"private, its user gone":           {"~/alice/journal", "~alice/journal", []string{"bob"}, true, false, nil},
		"made, its file and the page gone": {"dev", "dev", []string{"alice"}, false, true, []string{partLanded, partLeft}},
	} {
		t.Run(name, func(t *testing.T) {
			st, main, _ := perRepoStore(t, false)
			st.SplitStores([]storage.StoreKey{"main", "dev", "~/alice/journal"})
			into := st.repoOf(storage.StoreKey(c.key))
			for _, key := range []string{"dev", "~/alice/journal"} {
				finishFirstPut(t, st.repoOf(storage.StoreKey(key)), key+"/index.md", "# J\n")
			}
			if err := st.GitSetup(); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"main", "dev", "~/alice/journal"} {
				if err := ListRepos(st.Cfg.Data, false, RepoMade{Key: key, How: RepoByFormat}); err != nil {
					t.Fatal(err)
				}
			}
			path := st.StatePath(people.SpaceFilesDir, filepath.FromSlash(c.file))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			// scanned: the stores as a start finds them, with these users
			scanned := func(want bool, users ...string) {
				t.Helper()
				us := map[string]*people.User{}
				for _, u := range users {
					us[u] = &people.User{Name: u}
				}
				st.StartSettings(&Settings{Users: us})
				st.setStores(nil, false, true, nil)
				if _, err := st.scanStores(); err != nil {
					t.Fatal(err)
				}
				if keys, err := st.storeKeys(); err != nil || slices.Contains(keys, storage.StoreKey(c.key)) != want {
					t.Fatalf("stores %q (%v), want %s listed: %t", keys, err, c.key, want)
				}
				st.OpenPages(storage.NameRules{Page: func(string) bool { return true }, File: func(string) bool { return true }})
			}
			open := func() {
				t.Helper()
				if err := os.WriteFile(path, []byte("title = J\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				scanned(true, "alice")
			}
			open()
			finishKilledPart(t, st, c.key)

			if !c.keepFile {
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			waits := []string{partLanded, partPending}
			if c.fileGone {
				finishRestRemove(t, into, "moved.md")
				waits = c.after
			}
			scanned(false, c.users...)
			finishStart(t, st)
			finishStart(t, st)
			if _, f := sequenceIntentOf(t, st); sequenceFile(main, "main/index.md") != "# main\n" || !slices.Equal(sequenceIntentStates(f), waits) {
				t.Errorf("main/index.md %q, parts %+v; want the old page kept, the parts %v", sequenceFile(main, "main/index.md"), f.Parts, waits)
			}

			open()
			finishStart(t, st)
			if c.after != nil {
				if _, f := sequenceIntentOf(t, st); sequenceFile(main, "main/index.md") != "# main\n" || !slices.Equal(sequenceIntentStates(f), c.after) {
					t.Errorf("the space back: main/index.md %q, parts %+v; want the old page kept, the parts %v", sequenceFile(main, "main/index.md"), f.Parts, c.after)
				}
				return
			}
			_, err := os.Stat(filepath.Join(main.dir(), "index.md"))
			if dirs := sequenceIntentDirs(t, st); len(dirs) != 0 || !errors.Is(err, os.ErrNotExist) || sequenceFile(into, c.key+"/moved.md") != "# main\n" {
				t.Errorf("the space back: intents %v, main/index.md %v; want the move finished", dirs, err)
			}
		})
	}
}
