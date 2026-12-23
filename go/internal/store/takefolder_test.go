package store

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// takeFolderStore: a store of its own (testStore) on a folder in format
// format, git on where history (Caps.History) is, the spaces dev, plans
// and alice's journal listed in its spaces' files, and the folders dirs
// (each a wiki rel; ".git" in it makes it a repository, one on the list
// of those Zonewiki made: ListRepos). Not taken yet.
func takeFolderStore(t *testing.T, format string, history bool, dirs ...string) *Store {
	t.Helper()
	st := testStore(t, nil)
	st.Cfg.Caps.History = history
	files := map[string]string{
		formatSaidPath("", format):             format,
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
		if key, ok := strings.CutSuffix(d, "/.git"); ok && repoKeyOK(key) { // a repository Zonewiki made
			if err := ListRepos(st.Cfg.Data, false, RepoMade{Key: key, How: RepoByFormat}); err != nil {
				t.Fatal(err)
			}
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
	_, err := st.scanStores()
	return err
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
			keys := takeFolderKeys(st)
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

// StartStores puts the settings in effect and scans: the stores they
// list are keys, and the folders holding a repository that no space or
// user in them has come back by name (top first, then each user's),
// for an export to refuse; a folder without one is no one's and not named.
func TestStartStoresNamesRepositoriesNoOnes(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "dev/.git", "ops/.git", "junk", "~/alice/home/.git", "~/bob/home/.git", "~/bob/notes/.git")
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	withUsers(t, st, "alice")
	noOnes, err := st.StartStores(st.Settings())
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ops", "~/bob/home", "~/bob/notes"}; !slices.Equal(noOnes, want) {
		t.Errorf("no one's: %q, want %q", noOnes, want)
	}
	if keys := takeFolderKeys(st); !slices.Contains(keys, "dev") || !slices.Contains(keys, "~/alice/home") {
		t.Errorf("keys %q, want dev and ~/alice/home among them", keys)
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
			before := takeFolderKeys(st)
			c.breakIt(t, st)
			if _, err := st.scanStores(); err == nil {
				t.Errorf("scan: nil error, keys %q", takeFolderKeys(st))
			}
			if got := takeFolderKeys(st); !slices.Equal(got, before) || len(got) != 2 {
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
		if _, err := st.scanStores(); err == nil {
			t.Errorf("scan without the spaces' files: nil error, keys %q", takeFolderKeys(st))
		}
	})
}

// A folder in a format before 4 is refused, in formatNotServed's words
// and as IsOlderFormat, whatever repositories lie in it; so are a newer
// one's, one whose format file can't be read, and one without the file
// that holds a store: the table refuses every read and write, for the
// same why. A new folder is taken, its table refusing until its scan,
// which finds no store: never the wiki's top as one.
func TestTakeFolderRefusesAllButFormat4(t *testing.T) {
	for _, c := range []struct {
		name, format string
		dirs         []string
		refused      bool
		older        int
	}{
		{"format 3", "3\n", []string{"main/.git", "dev/.git"}, true, 3},
		{"format 3, the root's repository", "3\n", []string{".git"}, true, 3},
		{"format 2", "2\n", nil, true, 2},
		{"format 1", "1\n", []string{"main/.git"}, true, 1},
		{"no format file, a new folder", "", nil, false, 0},
		{"no format file, the root's repository", "", []string{".git"}, false, 0},
		{"no format file over main's repository", "", []string{".git", "main/.git"}, true, 0},
		{"no format file over a space's repository", "", []string{"dev/.git"}, true, 0},
		{"no format file over the users' folder", "", []string{"~/alice/home"}, true, 0},
		{"no format file, a store's .git can't be looked at", "", []string{"dev"}, true, 0},
		{"a newer Zonewiki's format", "5\n", []string{"main/.git"}, true, 0},
		{"a format file that says four", "four\n", nil, true, 0},
		{"a format file that can't be read", "loop", nil, true, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := takeFolderStore(t, c.format, true, c.dirs...)
			if c.format == "" || c.format == "loop" {
				if err := os.Remove(st.FormatPath()); err != nil {
					t.Fatal(err)
				}
			}
			if c.format == "loop" {
				takeFolderLoop(t, st.FormatPath())
			}
			if strings.Contains(c.name, "can't be looked at") {
				takeFolderLoop(t, filepath.Join(st.Cfg.Data, "dev", ".git"))
			}
			err := st.TakeFolder(st.Cfg)
			if IsOlderFormat(err) != (c.older != 0) || c.older != 0 && err.Error() != formatNotServed(c.older).Error() {
				t.Errorf("refused with %v", err)
			}
			if c.refused {
				if err == nil {
					t.Fatalf("taken, keys %q; want refused", takeFolderKeys(st))
				}
				takeFolderRefusesAll(t, st)
				if _, err := st.StartStores(st.Settings()); err != nil || st.tableErr() == nil {
					t.Errorf("a scan of a refused folder: %v, the table then %v", err, st.tableErr())
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if keys, err := st.storeKeys(); !errors.Is(err, errNotScanned) || keys != nil {
				t.Errorf("before the scan: keys %q, %v; want errNotScanned", keys, err)
			}
			st.StartSettings(st.Settings())
			if _, err := st.scanStores(); err != nil {
				t.Fatal(err)
			}
			if keys, err := st.storeKeys(); err != nil || len(keys) != 0 {
				t.Errorf("a new folder's stores: %q, %v; want none", keys, err)
			}
		})
	}
}

// An import (Importing) isn't told that the folder it was cut off in is in
// an older format, whose archive it lands (.zone-format there already):
// it starts over. The table refuses all the same. Any other refusal it is
// told.
func TestTakeFolderOfAnImportPassesAnOlderFormat(t *testing.T) {
	for format, passed := range map[string]bool{"1\n": true, "2\n": true, "3\n": true, "5\n": false, "four\n": false} {
		st := takeFolderStore(t, format, true, ImportDirName, ".git")
		st.Importing = true
		if err := st.TakeFolder(st.Cfg); (err == nil) != passed {
			t.Errorf("format %q: %v; passed should be %v", format, err, passed)
		}
		takeFolderRefusesAll(t, st)
	}
}

// A store that took no folder yet answers with an error, never an empty
// list of stores.
func TestNewStoresTableRefuses(t *testing.T) {
	st := New(func(Commit) {}, func(old, s *Settings) {})
	if keys, err := st.storeKeys(); !errors.Is(err, errNotTaken) || keys != nil {
		t.Errorf("keys %q, %v; want errNotTaken", keys, err)
	}
	if repos, err := st.Repositories(); err == nil || repos != nil {
		t.Errorf("Repositories: %v, %v; want an error", repos, err)
	}
	if got, err := st.StoreFoldersOnDisk(); err == nil || got != nil {
		t.Errorf("StoreFoldersOnDisk: %v, %v; want an error", got, err)
	}
}

// takeFolderLoop: a link at path to itself, which nothing can follow,
// root neither (ELOOP), so that what reads it fails.
func takeFolderLoop(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(path), path); err != nil {
		t.Fatal(err)
	}
}

// takeFolderRefusesAll: st's table refuses every read and write with
// why: a page's read is no "not there", its history no "none", no
// store is a key.
func takeFolderRefusesAll(t *testing.T, st *Store) {
	t.Helper()
	p := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	if _, _, err := p.Read(context.Background(), "main/index"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Read: %v, want why the stores can't be told", err)
	}
	for _, key := range []storage.StoreKey{"", "main"} {
		if none, err := st.NoRepository(key); err == nil {
			t.Errorf("NoRepository(%q): %v, nil error; want refused", key, none)
		}
	}
	if keys, err := st.storeKeys(); err == nil {
		t.Errorf("storeKeys: %q, nil error; want refused", keys)
	}
	takeFolderRefusesStoreList(t, st)
}

// takeFolderAllRepos: st's repositories (allRepos), the test failed where
// the table refuses.
func takeFolderAllRepos(t *testing.T, st *Store) []*repo {
	t.Helper()
	rs, err := st.allRepos()
	if err != nil {
		t.Fatal(err)
	}
	return rs
}

// Between TakeFolder and the first scan, and after a first scan that
// failed, the table refuses every read and write; a scan that succeeds
// opens it. A folder refused leaves nothing of the one taken before.
func TestTakeFolderUnscannedRefuses(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	takeFolderRefusesAll(t, st)
	st.StartSettings(st.Settings())
	withUsers(t, st, "alice")
	takeFolderLoop(t, filepath.Join(st.Cfg.Data, place.UserMark))
	if _, err := st.scanStores(); err == nil {
		t.Fatal("a scan of a ~ that can't be listed: nil error")
	}
	takeFolderRefusesAll(t, st)
	if err := os.Remove(filepath.Join(st.Cfg.Data, place.UserMark)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.scanStores(); err != nil {
		t.Fatal(err)
	}
	if none, err := st.NoRepository("main"); none || err != nil {
		t.Errorf("NoRepository(main) after the scan: %v, %v", none, err)
	}
	other := takeFolderStore(t, "four\n", true)
	st.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	if err := st.TakeFolder(other.Cfg); err == nil {
		t.Fatal("a format file that says four: taken")
	}
	takeFolderRefusesAll(t, st)
}

// Repositories refuses where the table does: never none, which an
// export would take for a wiki of nothing to copy.
func TestTakeFolderRepositoriesRefusedUnscanned(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git")
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	if repos, err := st.Repositories(); err == nil {
		t.Errorf("Repositories before the scan: %+v, nil error", repos)
	}
}

// The start over a private space's file that is there but a link: its
// store is a key still; over a user's folder of such files that is one:
// refused, naming it, as which are stores can't be told. A file taken away
// lists no store, as before, and refuses nothing.
func TestTakeFolderPrivateSpacesFileAway(t *testing.T) {
	link := func(path string) error {
		return errors.Join(os.Rename(path, path+"-away"), os.Symlink(path+"-away", path))
	}
	for _, c := range []struct {
		name, at string
		away     func(path string) error
		key      bool
		refused  string
	}{
		{"the file a link", "~alice/journal", link, true, ""},
		{"the user's folder a link", "~alice", link, false, ".zone/spaces/~alice"},
		{"the file gone", "~alice/journal", os.Remove, false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := takeFolderStore(t, "4\n", true, "main/.git", "~/alice/journal/.git")
			if err := c.away(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName(c.at)))); err != nil {
				t.Fatal(err)
			}
			err := takeFolderScan(t, st)
			if (err != nil) != (c.refused != "") || err != nil && !strings.Contains(err.Error(), c.refused) {
				t.Fatalf("the scan: %v, want refused naming %q", err, c.refused)
			}
			if got := err == nil && slices.Contains(takeFolderKeys(st), "~/alice/journal"); got != c.key {
				t.Errorf("a key: %v, want %v", got, c.key)
			}
		})
	}
}

// A listed user's folder that is no folder (a link, a file) makes their
// stores unopenable, closed private spaces' too, not none; an unlisted user's is left. A .git that
// can't be looked at, or a ~ that can't be listed, fails the scan; a
// build whose store keeps a wiki whole takes format 4 as its one store
// "", no scan, and refuses format 3 (the old paths).
func TestTakeFolderUserFolderNoFolder(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "elsewhere/home/.git")
	for _, u := range []string{"alice", "bob"} {
		if err := os.MkdirAll(filepath.Join(st.Cfg.Data, place.UserMark), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join("..", "elsewhere"), filepath.Join(st.Cfg.Data, place.UserMark, u)); err != nil {
			t.Fatal(err)
		}
	}
	closed := filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("~alice/shed")))
	if err := os.WriteFile(closed, []byte("title = Shed\nended = yes\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[storage.StoreKey]bool{"~/alice/home": true, "~/alice/journal": true, "~/alice/shed": true, "~/bob/home": false} {
		if got := slices.Contains(takeFolderKeys(st), key) && st.unopenableErr(key) != nil; got != want {
			t.Errorf("%q a key that can't be opened: %v, want %v (keys %q)", key, got, want, takeFolderKeys(st))
		}
	}
	gitLoop := takeFolderStore(t, "4\n", true, "main")
	takeFolderLoop(t, filepath.Join(gitLoop.Cfg.Data, "main", ".git"))
	if err := takeFolderScan(t, gitLoop); err == nil {
		t.Errorf("a .git that can't be looked at: nil error, keys %q", takeFolderKeys(gitLoop))
	}
	set(t, &openStore, &Opener{})
	whole := takeFolderStore(t, "4\n", false)
	if err := whole.TakeFolder(whole.Cfg); err != nil || !slices.Equal(takeFolderKeys(whole), []storage.StoreKey{""}) {
		t.Errorf("a build that keeps a wiki whole on format 4: %v, keys %q; want the one store \"\"", err, takeFolderKeys(whole))
	}
	if whole.Layout() != place.SpaceStores {
		t.Errorf("a build that keeps a wiki whole on format 4: layout %v, want SpaceStores' paths", whole.Layout())
	}
	old := takeFolderStore(t, "3\n", false)
	if err := old.TakeFolder(old.Cfg); err == nil {
		t.Error("a build that keeps a wiki whole took format 3")
	}
}

// A rescan that makes an opened store unopenable drops it: it reads no
// more.
func TestTakeFolderRescanDropsOpenedStore(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "plans/.git")
	writePage(t, st, "plans/p.md")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	rules := storage.NameRules{Page: func(string) bool { return true }}
	if _, _, err := st.OpenPages(rules).Read(context.Background(), "plans/p"); err != nil {
		t.Fatalf("Read before: %v", err)
	}
	if err := os.Remove(filepath.Join(st.Cfg.Data, "plans", ".git")); err != nil {
		t.Fatal(err)
	}
	if _, err := st.scanStores(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.OpenPages(rules).Read(context.Background(), "plans/p"); err == nil {
		t.Error("Read after plans lost its repository: nil error, want why it can't be opened")
	}
}

// A folder whose name differs from a store's in case alone is said in
// the log, not taken silently for none.
func TestTakeFolderCaseOnlyFolderLogged(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "Dev/.git")
	var err error
	log := finishStderr(t, func() { err = takeFolderScan(t, st) })
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log, "Dev differs from a store's folder (dev) in case alone") {
		t.Errorf("log %q", log)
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
	if got := takeFolderKeys(st); !slices.Equal(got, want) {
		t.Errorf("keys %q, want %q", got, want)
	}
	var folders []storage.StoreKey
	repos, err := st.Repositories()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range repos {
		folders = append(folders, r.Key)
	}
	if !slices.Equal(folders, want) {
		t.Errorf("Repositories %q, want %q", folders, want)
	}
}

// takeFolderKeys: st's stores (storeKeys), none where the table refuses.
func takeFolderKeys(st *Store) []storage.StoreKey {
	keys, _ := st.storeKeys()
	return keys
}

// StoreFoldersOnDisk reads the folder taken alone: of one refused (format
// 3, its spaces' folders with a .git each) it answers none and an error,
// never a listing of folders no store of it has.
func TestStoreFoldersOnDiskRefusedFolder(t *testing.T) {
	st := takeFolderStore(t, "3\n", true, "main/.git", "dev/.git")
	if err := st.TakeFolder(st.Cfg); !IsOlderFormat(err) {
		t.Fatalf("format 3 taken: %v", err)
	}
	if got, err := st.StoreFoldersOnDisk(); err == nil || got != nil {
		t.Errorf("of a refused folder: %v, %v; want none and the error", got, err)
	}
	spaced := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	if err := takeFolderScan(t, spaced); err != nil {
		t.Fatal(err)
	}
	got, err := spaced.StoreFoldersOnDisk()
	if err != nil || !slices.ContainsFunc(got, func(f StoreFolderOnDisk) bool { return f.Key == "dev" && f.Folder }) {
		t.Errorf("of a folder taken: %v, %v; want dev among them", got, err)
	}
}
