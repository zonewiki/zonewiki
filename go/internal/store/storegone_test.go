package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// A store whose folder is empty, or not there, since it was set up (the
// volume mounted there went) is no space without pages: its listing, its
// reads and a write in it are refused, and the other stores answer; back
// in its place it answers again, also where the stores were read meanwhile.
func TestAStoreWhoseFolderWentIsUnread(t *testing.T) {
	st := firstWriteStore(t, true)
	for _, key := range []string{"dev", "~/alice/journal"} {
		if _, err := firstWriteLand(t, st, key+"/p.md", "# kept\n"); err != nil {
			t.Fatal(err)
		}
	}
	pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	list := func(in storage.Scope) (n int, err error) {
		err = pages.Names(t.Context(), in, func(string) bool { n++; return true })
		return n, err
	}
	if n, err := list(storage.Whole()); n != 2 || err != nil {
		t.Fatalf("all there: %d pages, %v", n, err)
	}
	dev, away := filepath.Join(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")
	if err := os.Rename(dev, away); err != nil {
		t.Fatal(err)
	}
	for _, what := range []string{"dev not there", "dev empty"} {
		if what == "dev empty" {
			if err := os.Mkdir(dev, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		_, err := list(storage.Under("dev"))
		storeWayRefused(t, what+", its listing", err)
		_, err = list(storage.Whole())
		storeWayRefused(t, what+", the whole's", err)
		_, _, err = pages.Read(t.Context(), "dev/p")
		storeWayRefused(t, what+", a read", err)
		_, err = firstWriteLand(t, st, "dev/new.md", "# New\n")
		storeWayRefused(t, what+", a write", err)
		if n, err := list(storage.Under("~/alice/journal")); n != 1 || err != nil {
			t.Errorf("%s: alice's journal has %d pages, %v", what, n, err)
		}
	}
	back := func(what string) {
		t.Helper()
		if err := errors.Join(os.Remove(dev), os.Rename(away, dev)); err != nil {
			t.Fatal(err)
		}
		if n, err := list(storage.Whole()); n != 2 || err != nil {
			t.Errorf("%s: %d pages, %v", what, n, err)
		}
	}
	back("dev back")
	if err := errors.Join(os.Rename(dev, away), os.Mkdir(dev, 0o755)); err != nil {
		t.Fatal(err)
	}
	st.rescanStores()
	_, err := list(storage.Under("dev"))
	storeWayRefused(t, "dev empty, the stores read again", err)
	back("dev back after that")
	if _, err := firstWriteLand(t, st, "dev/new.md", "# New\n"); err != nil {
		t.Errorf("a write in dev, back after that: %v", err)
	}
}

// A repository put in the place of a store that can't be opened, off the
// list of those Zonewiki made, or behind a link, opens nothing.
func TestAStoreIsntOpenedAgainOnAnothersRepository(t *testing.T) {
	for _, what := range []string{"off the list", "behind a link"} {
		st := firstWriteStore(t, true)
		if _, err := firstWriteLand(t, st, "dev/p.md", "# kept\n"); err != nil {
			t.Fatal(err)
		}
		pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
		dev, away := filepath.Join(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")
		if err := os.Rename(dev, away); err != nil {
			t.Fatal(err)
		}
		st.rescanStores()
		put := func() error { return os.Symlink(away, dev) }
		if what == "off the list" {
			put = func() error {
				return errors.Join(os.Rename(away, dev),
					editReposList(st.Cfg.Data, func(list map[string]RepoMade) (bool, error) { delete(list, "dev"); return true, nil }))
			}
		}
		if err := put(); err != nil {
			t.Fatal(err)
		}
		_, _, err := pages.Read(t.Context(), "dev/p")
		storeWayRefused(t, what, err)
	}
}

// A store's folder that lost its .git and can't be listed is said so: an
// error, not a store without pages.
func TestAStoreWhoseFolderCantBeLookedAt(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "dev/p.md", "# kept\n"); err != nil {
		t.Fatal(err)
	}
	dev := filepath.Join(st.Cfg.Data, "dev")
	if err := errors.Join(os.Rename(filepath.Join(dev, ".git"), filepath.Join(t.TempDir(), "git")), os.Chmod(dev, 0o300)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dev, 0o755) })
	if _, err := os.ReadDir(dev); err == nil {
		t.Skip("a folder without permissions is read here (root with CAP_DAC_OVERRIDE)")
	}
	if err := st.servedWay("dev"); err == nil || !strings.Contains(err.Error(), "can't be looked at") {
		t.Errorf("its way: %v", err)
	}
}

// A store that can't be opened, its user's folder a link to where its
// repository is, isn't looked for by a scan at each call: the log says
// nothing more.
func TestAStoreBehindALinkIsntScannedForEachCall(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "~/alice/journal/p.md", "# kept\n"); err != nil {
		t.Fatal(err)
	}
	pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	alice, away := filepath.Join(st.Cfg.Data, "~", "alice"), filepath.Join(t.TempDir(), "alice")
	if err := errors.Join(os.Rename(alice, away), os.Symlink(away, alice)); err != nil {
		t.Fatal(err)
	}
	st.rescanStores()
	log := finishStderr(t, func() {
		_, _, err := pages.Read(t.Context(), "~/alice/journal/p")
		storeWayRefused(t, "a read", err)
	})
	if log != "" {
		t.Errorf("a read logs %q", log)
	}
}
