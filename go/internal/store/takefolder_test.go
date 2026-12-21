package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// takeFolderStore: a store of its own (testStore) on a folder in format
// format, git on where history (Caps.History) is, the spaces dev, plans
// and alice's journal listed in its spaces' files, and the folders dirs
// (each a wiki rel; ".git" in it makes it a repository). Not taken yet.
func takeFolderStore(t *testing.T, format string, history bool, dirs ...string) *Store {
	t.Helper()
	st := testStore(t, nil)
	st.Cfg.Caps.History = history
	files := map[string]string{
		FormatFileName:                         format,
		people.SpaceFileName("dev"):            "title = Dev\n",
		people.SpaceFileName("plans"):          "title = Plans\n",
		people.SpaceFileName("~alice/journal"): "title = Journal\n",
	}
	for rel, text := range files {
		p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for _, d := range dirs {
		if err := os.MkdirAll(filepath.Join(st.Cfg.Data, filepath.FromSlash(d)), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// takeFolderScan: st's folder taken (TakeFolder), the settings put in
// effect with the spaces' files (StartSettings) and the users alice and
// carol, then the stores scanned; the scan's error.
func takeFolderScan(t *testing.T, st *Store) error {
	t.Helper()
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	st.StartSettings(st.Settings())
	withUsers(t, st, "alice", "carol")
	return st.scanStores()
}

// Under SpaceStores the keys are read from the folders and judged by the
// registry, one row per line of design-6e's section 3.
func TestTakeFolderKeysFromFolders(t *testing.T) {
	for _, c := range []struct {
		name       string
		dirs       []string
		history    bool
		key        storage.StoreKey
		want       bool
		unopenable bool
	}{
		{"listed with .git", []string{"dev/.git"}, true, "dev", true, false},
		{"main always listed", []string{"main/.git"}, true, "main", true, false},
		{"a user's home", []string{"~/alice/home/.git"}, true, "~/alice/home", true, false},
		{"not listed with .git", []string{"ops/.git"}, true, "ops", false, false},
		{"a user not listed", []string{"~/bob/home/.git"}, true, "~/bob/home", false, false},
		{"listed without .git", []string{"plans"}, true, "plans", true, true},
		{"a private space without .git", []string{"~/alice/journal"}, true, "~/alice/journal", true, true},
		{"not listed without .git", []string{"junk"}, true, "junk", false, false},
		{"listed, no folder", nil, true, "plans", false, false},
		{"listed without .git, no git", []string{"plans"}, false, "plans", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := takeFolderStore(t, "4\n", c.history, c.dirs...)
			if err := takeFolderScan(t, st); err != nil {
				t.Fatal(err)
			}
			if st.Layout() != place.SpaceStores {
				t.Fatalf("layout %v", st.Layout())
			}
			keys := st.storeKeys()
			if got := slices.Contains(keys, c.key); got != c.want {
				t.Errorf("%q a key: %v, want %v (keys %q)", c.key, got, c.want, keys)
			}
			if got := st.unopenableErr(c.key) != nil; got != c.unopenable {
				t.Errorf("%q can't be opened: %v, want %v", c.key, got, c.unopenable)
			}
			if slices.Contains(keys, "") {
				t.Errorf("the wiki's top is a key: %q", keys)
			}
		})
	}
}

// A listed store whose folder has no repository is a key that can't be
// opened: reading, listing, its history and a landing all fail with why,
// never as an empty store or no history.
func TestTakeFolderListedWithoutGitFailsReadLogListLand(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "4\n", true, "plans")
	writePage(t, st, "plans/p.md")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	p := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	if _, _, err := p.Read(ctx, "plans/p"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Read: %v, want why the store can't be opened", err)
	}
	listed := 0
	if err := p.List(ctx, storage.Whole(), func(storage.PageInfo) bool { listed++; return true }); err == nil {
		t.Errorf("List: nil error, %d pages; want the store's error", listed)
	}
	if _, err := p.HistoryOf("plans"); err == nil {
		t.Error("HistoryOf: nil error, want why the store can't be opened")
	}
	if none, err := st.NoRepository("plans"); none || err == nil {
		t.Errorf("NoRepository: %v, %v; want an error, never no history", none, err)
	}
	if sha, err := st.Land(Landing{User: "alice", Message: "Update plans/p", Paths: []string{filepath.Join(st.Cfg.Data, "plans", "p.md")}}); err == nil {
		t.Errorf("Land: %q, nil error; want refused", sha)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans", ".git")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a repository was made in plans: %v", err)
	}
}

// A scan that can't list a folder, or a registry whose spaces' files
// can't be listed, is an error and leaves the table as it was: never no
// stores.
func TestTakeFolderScanErrorNotEmpty(t *testing.T) {
	for _, c := range []struct {
		name    string
		breakIt func(t *testing.T, st *Store)
	}{
		{"~ is no folder", func(t *testing.T, st *Store) {
			if err := os.WriteFile(filepath.Join(st.Cfg.Data, place.UserMark), nil, 0o666); err != nil {
				t.Fatal(err)
			}
		}},
		{"the spaces' files can't be listed", func(t *testing.T, st *Store) {
			dir := filepath.Join(st.Cfg.Data, people.StateDirName, people.SpaceFilesDir)
			if err := os.RemoveAll(dir); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dir, nil, 0o666); err != nil {
				t.Fatal(err)
			}
			st.StartSettings(st.Settings())
		}},
		{"a listed store is no folder", func(t *testing.T, st *Store) {
			if err := os.WriteFile(filepath.Join(st.Cfg.Data, "plans"), nil, 0o666); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
			if err := takeFolderScan(t, st); err != nil {
				t.Fatal(err)
			}
			before := st.storeKeys()
			c.breakIt(t, st)
			if err := st.scanStores(); err == nil {
				t.Errorf("scan: nil error, keys %q", st.storeKeys())
			}
			if got := st.storeKeys(); !slices.Equal(got, before) || len(got) != 2 {
				t.Errorf("keys after a failed scan %q, want %q", got, before)
			}
		})
	}
	t.Run("no spaces' files read", func(t *testing.T) {
		st := takeFolderStore(t, "4\n", true, "main/.git")
		if err := st.TakeFolder(st.Cfg); err != nil {
			t.Fatal(err)
		}
		st.Current.Store(&Settings{})
		if err := st.scanStores(); err == nil {
			t.Errorf("scan without the spaces' files: nil error, keys %q", st.storeKeys())
		}
	})
}

// A wiki in any format but ReposFormat stays one store, as before: its
// folders aren't scanned, its one key is ""; a format file that can't be
// read is refused, never read as one store.
func TestTakeFolderFormat3StaysOneStore(t *testing.T) {
	for _, format := range []string{"", "3\n", "1\n", "5\n"} {
		st := takeFolderStore(t, format, true, "main/.git", "dev/.git")
		if format == "" {
			if err := os.Remove(st.FormatPath()); err != nil {
				t.Fatal(err)
			}
		}
		if err := takeFolderScan(t, st); err != nil {
			t.Fatalf("format %q: %v", format, err)
		}
		if st.Layout() != place.OneStore || !slices.Equal(st.storeKeys(), []storage.StoreKey{""}) {
			t.Errorf("format %q: layout %v, keys %q; want one store", format, st.Layout(), st.storeKeys())
		}
	}
	st := takeFolderStore(t, "four\n", true, "main/.git")
	if err := st.TakeFolder(st.Cfg); err == nil {
		t.Errorf("a format file that says four: taken, layout %v", st.Layout())
	}
	if err := os.WriteFile(st.FormatPath(), []byte("4\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(st.FormatPath(), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(st.FormatPath()); err == nil {
		t.Log("the format file reads without permission (root): its unreadable case not checked")
	} else if err := st.TakeFolder(st.Cfg); err == nil {
		t.Errorf("an unreadable format file: taken, layout %v", st.Layout())
	}
}

// A listed store with a folder is always a key, opened or not, so that
// everything that lists the stores (HistoryKeys, which the hide rule
// trusts: 4b1's note) lists it.
func TestTakeFolderListedFolderAlwaysAKey(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git", "plans", "~/alice/home", "~/alice/journal/.git", "~/carol/home/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	want := []storage.StoreKey{"dev", "main", "plans", "~/alice/home", "~/alice/journal", "~/carol/home"}
	if got := st.storeKeys(); !slices.Equal(got, want) {
		t.Errorf("keys %q, want %q", got, want)
	}
	var folders []storage.StoreKey
	for _, r := range st.Repositories() {
		folders = append(folders, r.Key)
	}
	if !slices.Equal(folders, want) {
		t.Errorf("Repositories %q, want %q", folders, want)
	}
}
