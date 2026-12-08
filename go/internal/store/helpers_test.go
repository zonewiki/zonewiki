package store

// The helpers the store's own tests call: a store alone (testStore), made
// as the wiki's testWiki makes a wiki, but without one: no main space, and
// hooks that do nothing.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// testStore gives the test a store of its own: a fresh folder with these
// pages (slug → text; pages under secret/ are not for sharing) and the
// settings testWiki writes, the config pointed at it with git off, the
// settings in effect; its hooks do nothing (New refuses nil ones). When
// the test ends, a pack it started and a change of the settings waiting
// have ended, so that its folder can go.
func testStore(t testing.TB, pages map[string]string) *Store {
	t.Helper()
	dir := t.TempDir()
	for slug, text := range pages {
		p := filepath.Join(dir, filepath.FromSlash(slug)+".md")
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := settingsfile.Write(filepath.Join(dir, ".zone", "config"), "noshare = #noshare, secret/\n"); err != nil {
		t.Fatal(err)
	}
	st := New(func(Commit) {}, func(old, s *Settings) {})
	c, s, err := st.LoadConfig(func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] })
	if err != nil {
		t.Fatal(err)
	}
	c.GitEnabled = false
	st.Cfg = c
	st.Current.Store(s)
	t.Cleanup(func() { settleStore(st) })
	return st
}

// settleStore: what the store still has running ended, as Wiki.Settle
// waits for it: a pack a commit started (waited for up to ten seconds),
// and a change of the settings waiting for the requests running.
func settleStore(st *Store) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		st.Packing.Lock()
		running := st.Packing.Running
		st.Packing.Unlock()
		if !running || time.Now().After(end) {
			break
		}
	}
	st.Draining.Wait()
}

// set changes a variable for one test.
func set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// clock replaces now for a test.
func clock(t *testing.T, st *Store, at time.Time) *time.Time {
	t.Helper()
	cur := at
	set(t, &st.Clock, func() time.Time { return cur })
	return &cur
}

// writePage writes a page's file, # P, at rel (a path from the wiki's
// folder), with no commit.
func writePage(t *testing.T, st *Store, rel string) {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
}

// withUsers: the settings in effect have these users, and no others.
func withUsers(t *testing.T, st *Store, names ...string) {
	t.Helper()
	st.Settings().Users = map[string]*User{}
	for _, n := range names {
		st.Settings().Users[n] = &User{Name: n}
	}
}

// fileText: the file's text, "" where it can't be read.
func fileText(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return string(b)
}

// must: v, where err is nil; a panic, failing the test, otherwise.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// mustParse: the settings file's text read, as people.ParseConfig reads it.
func mustParse(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// storeSyncs: atomicfile.SyncFile swapped, till the test ends, for one
// that syncs nothing and keeps what it was asked to: a file's or folder's
// path, "" for every file (atomicfile.SyncAll). Not for a test that runs
// in parallel. (The wiki's tests have it as selectiveSyncs.)
func storeSyncs(t *testing.T) func() []string {
	var mu sync.Mutex
	var synced []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		path := ""
		if f != nil {
			path = f.Name()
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

// storeDurablyWritten: path was written by atomicfile.WriteDurable: a temp
// file of it synced, its folder after. (The wiki's tests' durablyWritten.)
func storeDurablyWritten(synced []string, path string) bool {
	dir, base := filepath.Split(path)
	i := slices.IndexFunc(synced, func(s string) bool { return strings.HasPrefix(s, dir+"."+base+".tmp-") })
	return i >= 0 && slices.Contains(synced[i+1:], filepath.Clean(dir))
}
