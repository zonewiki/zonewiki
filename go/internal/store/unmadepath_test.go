package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// unmadePathWant: the folder of the store key in st's wiki folder, its
// links resolved.
func unmadePathWant(t *testing.T, st *Store, key string) string {
	t.Helper()
	data, err := filepath.EvalSymlinks(st.Cfg.Data)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(data, filepath.FromSlash(key))
}

// unmadePathNothingMade: asking made nothing in st: no folder at the
// store key's place, nothing in .zone/tmp, no key in the table.
func unmadePathNothingMade(t *testing.T, st *Store, key string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, filepath.FromSlash(key))); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("%s: something at its place: %v", key, err)
	}
	firstWriteTmpEmpty(t, st)
	if keys := takeFolderKeys(st); len(keys) != 0 {
		t.Errorf("keys %q, want none", keys)
	}
}

// A listed store not made yet (a made space without a folder, a listed
// user's home, a kept private space) has its folder, the wiki's folder
// resolved, from unmadePath; asking makes nothing. The pages' router
// gives a page's file there.
func TestUnmadePathListed(t *testing.T) {
	st := firstWriteStore(t, true)
	for _, key := range []string{"plans", "~/carol/home", "~/alice/journal"} {
		if got, err := st.unmadePath(storage.StoreKey(key)); err != nil || got != unmadePathWant(t, st, key) {
			t.Errorf("unmadePath(%s): %q, %v; want %q", key, got, err, unmadePathWant(t, st, key))
		}
		unmadePathNothingMade(t, st, key)
	}
	pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	p, err := pages.PagePath(t.Context(), "plans/a/b")
	if want := filepath.Join(unmadePathWant(t, st, "plans"), "a", "b.md"); err != nil || p != want {
		t.Errorf("PagePath(plans/a/b): %q, %v; want %q", p, err, want)
	}
}

// A store not listed (no such space, a user not in the settings, a
// private space not kept) and any store under a table the folders don't
// give is ErrNotExist; a registry that can't judge is an error, never
// read as not listed; nothing is made.
func TestUnmadePathNotListed(t *testing.T) {
	st := firstWriteStore(t, true)
	for _, key := range []string{"ops", "~/bob/home", "~/alice/notes"} {
		if got, err := st.unmadePath(storage.StoreKey(key)); !errors.Is(err, storage.ErrNotExist) || got != "" {
			t.Errorf("unmadePath(%s): %q, %v; want ErrNotExist", key, got, err)
		}
		unmadePathNothingMade(t, st, key)
	}
	st.Current.Store(&Settings{Users: map[string]*User{"alice": {Name: "alice"}}}) // no spaces' files read
	if got, err := st.unmadePath("plans"); err == nil || errors.Is(err, storage.ErrNotExist) || got != "" {
		t.Errorf("unmadePath(plans), the spaces' files not read: %q, %v; want an error", got, err)
	}
	unmadePathNothingMade(t, st, "plans")

	old := takeFolderStore(t, "3\n", true, "main/.git")
	if err := old.TakeFolder(old.Cfg); err == nil {
		t.Fatal("format 3 taken")
	}
	if got, err := old.unmadePath("plans"); !errors.Is(err, storage.ErrNotExist) || got != "" {
		t.Errorf("unmadePath(plans) in format 3: %q, %v; want ErrNotExist", got, err)
	}
}

// Something on the way to a listed store's place or at it, put there
// after the scan (a file, a link, a folder with a repository of its own,
// a link at the user's folder or at ~), is refused with an error, never
// the folder, and logged once while it stays; nothing is made, nothing
// through the link.
func TestUnmadePathSomethingThere(t *testing.T) {
	for _, c := range []struct {
		name, key string
		put       func(t *testing.T, data, elsewhere string)
	}{
		{"a file at the place", "plans", func(t *testing.T, data, _ string) {
			unmadePathFile(t, filepath.Join(data, "plans"))
		}},
		{"a folder at the place", "~/alice/journal", func(t *testing.T, data, _ string) {
			if err := os.MkdirAll(filepath.Join(data, "~", "alice", "journal", ".git"), 0o777); err != nil {
				t.Fatal(err)
			}
		}},
		{"a link at the place", "plans", func(t *testing.T, data, elsewhere string) {
			unmadePathLink(t, elsewhere, filepath.Join(data, "plans"))
		}},
		{"a link at the user's folder", "~/carol/home", func(t *testing.T, data, elsewhere string) {
			unmadePathLink(t, elsewhere, filepath.Join(data, "~", "carol"))
		}},
		{"a link at ~", "~/carol/home", func(t *testing.T, data, elsewhere string) {
			unmadePathLink(t, elsewhere, filepath.Join(data, "~"))
		}},
		{"a file on the way", "~/carol/home", func(t *testing.T, data, _ string) {
			unmadePathFile(t, filepath.Join(data, "~", "carol"))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := firstWriteStore(t, true)
			elsewhere := t.TempDir()
			c.put(t, st.Cfg.Data, elsewhere)
			logged := finishStderr(t, func() {
				for range 3 {
					got, err := st.unmadePath(storage.StoreKey(c.key))
					if err == nil || errors.Is(err, storage.ErrNotExist) || got != "" {
						t.Errorf("unmadePath(%s): %q, %v; want an error", c.key, got, err)
					}
				}
			})
			if n := strings.Count(logged, "not made yet is refused"); n != 1 {
				t.Errorf("logged %d times, want once: %q", n, logged)
			}
			if es, err := os.ReadDir(elsewhere); err != nil || len(es) != 0 {
				t.Errorf("through the link: %v, %v", es, err)
			}
			firstWriteTmpEmpty(t, st)
			if keys := takeFolderKeys(st); len(keys) != 0 {
				t.Errorf("keys %q, want none", keys)
			}
		})
	}
}

// unmadePathFile: a file at p.
func unmadePathFile(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
}

// unmadePathLink: a link at p to the folder target.
func unmadePathLink(t *testing.T, target, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
}

// A cause logged once is logged again after it was gone (a fix, then the
// same fault).
func TestUnmadePathLogsAgainAfterAFix(t *testing.T) {
	st := firstWriteStore(t, true)
	place := filepath.Join(st.Cfg.Data, "plans")
	logged := finishStderr(t, func() {
		unmadePathFile(t, place)
		st.unmadePath("plans") //nolint:errcheck // the log is asked
		if err := os.Remove(place); err != nil {
			t.Fatal(err)
		}
		if _, err := st.unmadePath("plans"); err != nil {
			t.Errorf("after the fix: %v", err)
		}
		unmadePathFile(t, place)
		st.unmadePath("plans") //nolint:errcheck // the log is asked
	})
	if n := strings.Count(logged, "not made yet is refused"); n != 2 {
		t.Errorf("logged %d times, want twice: %q", n, logged)
	}
}

// A registry's refusal is logged once per cause, whatever the key: the
// spaces' files not read, for a space, a name not listed and a home, once,
// and again after the settings were fixed and answered; a user's spaces'
// files that can't be listed once for all their names, a name of no user
// answering between.
func TestUnmadePathRegistryLoggedOnce(t *testing.T) {
	st := firstWriteStore(t, true)
	good := st.Settings()
	unread := &Settings{Users: map[string]*User{"alice": {Name: "alice"}}} // no spaces' files read
	logged := finishStderr(t, func() {
		st.Current.Store(unread)
		for _, key := range []storage.StoreKey{"plans", "ops", "~/x/y"} {
			st.unmadePath(key) //nolint:errcheck // the log is asked
		}
		st.Current.Store(good)
		if _, err := st.unmadePath("ops"); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("unmadePath(ops) after the fix: %v; want ErrNotExist", err)
		}
		st.Current.Store(unread)
		st.unmadePath("plans") //nolint:errcheck // the log is asked
	})
	if n := strings.Count(logged, "not made yet is refused"); n != 2 {
		t.Errorf("the spaces' files not read: logged %d times, want twice: %q", n, logged)
	}

	alice := filepath.Join(st.StatePath(people.SpaceFilesDir), "~alice")
	if err := os.Chmod(alice, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(alice, 0o777) })
	if _, err := os.ReadDir(alice); err == nil {
		t.Skip("a folder without permissions is read here (root with CAP_DAC_OVERRIDE)")
	}
	logged = finishStderr(t, func() {
		st.Current.Store(good.WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), good.Spaces())))
		for _, key := range []storage.StoreKey{"~/alice/n1", "~/alice/n2", "~/alice/n1", "ops", "~/alice/n1"} {
			st.unmadePath(key) //nolint:errcheck // the log is asked
		}
	})
	if n := strings.Count(logged, "not made yet is refused"); n != 1 {
		t.Errorf("alice's spaces' files unlistable: logged %d times, want once: %q", n, logged)
	}
}
