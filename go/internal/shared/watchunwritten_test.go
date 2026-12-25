package shared

import (
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// watchUnwrittenLog: what f writes in the log. It swaps os.Stderr, the
// process's: never from a test that runs in parallel.
func watchUnwrittenLog(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}

// A change of watches that can't be written, one that leaves none too,
// doesn't count: what is in memory, and who follows a list, is as the file
// had it. Asked again it is tried again, logged once, and kept once the file
// can be written, who follows a list with it.
func TestAChangeOfWatchesNotWrittenDoesNotCount(t *testing.T) {
	for name, want := range map[string]Watched{
		"changed": {Watch: map[string]int64{"main/b": 2}, Lists: map[string]string{"#team": "2026-01-01T10:00"}},
		"emptied": {},
	} {
		t.Run(name, func(t *testing.T) {
			sh := testShared(t, nil)
			if !sh.ChangeWatches("alice", func(w *Watched) bool {
				w.Watch["main/a"], w.Lists = 1, map[string]string{"#old": "2026-01-01T09:00"}
				return true
			}) {
				t.Fatal("not kept")
			}
			change := func() bool {
				return sh.ChangeWatches("alice", func(w *Watched) bool {
					clear(w.Watch) // the maps it is given, not new ones
					clear(w.Lists)
					maps.Copy(w.Watch, want.Watch)
					maps.Copy(w.Lists, want.Lists)
					return true
				})
			}
			follows := func() map[string]map[string]string {
				sh.WatchStore.Lock()
				defer sh.WatchStore.Unlock()
				return maps.Clone(sh.ListFollowsLocked().ByList)
			}
			before, followed := sh.WatchesOf("alice"), follows()
			path := sh.WatchPath("alice")
			blocks := filepath.Join(path, "x") // a folder in the file's place
			if err := errors.Join(os.Remove(path), os.MkdirAll(blocks, 0o755)); err != nil {
				t.Fatal(err)
			}
			log := watchUnwrittenLog(t, func() {
				for range 3 {
					if change() {
						t.Error("said kept while it can't be written")
					}
				}
			})
			if n := strings.Count(log, "could not be written"); n != 1 {
				t.Errorf("logged %d times:\n%s", n, log)
			}
			if got := sh.WatchesOf("alice"); !reflect.DeepEqual(got, before) || !reflect.DeepEqual(follows(), followed) {
				t.Errorf("it counts: %+v, followed %v", got, follows())
			}
			if err := errors.Join(os.Remove(blocks), os.Remove(path)); err != nil {
				t.Fatal(err)
			}
			if !change() {
				t.Error("not kept once it can be")
			}
			now := map[string]map[string]string{}
			for key, since := range want.Lists {
				now[key] = map[string]string{"alice": since}
			}
			if got := follows(); !reflect.DeepEqual(got, now) {
				t.Errorf("followed %v once it is kept, want %v", got, now)
			}
			got, err := ReadWatched(path)
			if name == "emptied" {
				if !errors.Is(err, os.ErrNotExist) || len(sh.Watchers()) != 0 {
					t.Errorf("%+v, %v; watchers %v", got, err, sh.Watchers())
				}
			} else if err != nil || !maps.Equal(got.Watch, want.Watch) || !maps.Equal(got.Lists, want.Lists) {
				t.Errorf("the file has %+v, %v", got, err)
			}
		})
	}
}

// A change is made on a copy that is then written: the copy has every field.
func TestACopyOfWatchesHasEveryField(t *testing.T) {
	const text = `{"watch": {"main/a": 1}, "seen": {"main/a": {"at": 1, "sha": "x"}}, "mail": ["digest"], "mentions": {"main/b": {"at": 1, "by": "bob"}},
		"read": {"at": 1, "mentions": {"main/c": {"at": 1}}, "seen": {"main/a": {"at": 1}}}, "lists": {"#team": "2026-01-01T10:00"},
		"unfollowed": ["t1"], "asks": {"garden/bob": {"at": 1}}, "editor": "visual", "later": 1}`
	path := filepath.Join(t.TempDir(), "alice.json")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := ReadWatched(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := range reflect.TypeFor[Watched]().NumField() {
		if reflect.ValueOf(*w).Field(i).IsZero() {
			t.Errorf("give the test's file a value for %s", reflect.TypeFor[Watched]().Field(i).Name)
		}
	}
	if got := w.clone(); !reflect.DeepEqual(got, *w) {
		t.Errorf("%+v, want %+v", got, *w)
	}
}
