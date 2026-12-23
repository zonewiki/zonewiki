package spaces

import (
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// storageOnDisk: the bytes of every file in the wiki's folder but the
// repositories (.git) and Zonewiki's own (.zone, .zone-format), read
// here of the disk alone.
func storageOnDisk(t *testing.T, wk *spacesTestWiki) (n int64) {
	t.Helper()
	err := filepath.WalkDir(wk.Cfg.Data, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && slices.Contains([]string{".git", ".zone"}, d.Name()) {
			return filepath.SkipDir
		}
		if i, err := d.Info(); err != nil {
			return err
		} else if i.Mode().IsRegular() && d.Name() != store.OldFormatFileName {
			n += i.Size()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// What storage-max is judged by is every file of the wiki, in whatever
// space: a user's home, a made space and a private one made while the wiki
// runs, each closed, one deleted for good (which frees its room), and what
// a removed user leaves on the disk.
func TestStorageCountsEverySpace(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("SQLite counts its files on disk")
	}
	wk, _ := spacesConfig(t, spacesEntriesUser("alice", "")+spacesEntriesUser("dana", "role = admin\n"))
	alice := access.AsUser("alice")
	counts := func(when string, more int64) (used int64) {
		t.Helper()
		wk.ForgetUsage()
		used, err := wk.UsedBytes(false)
		if disk := storageOnDisk(t, wk); err != nil || used != disk {
			t.Errorf("%s: %d bytes counted, %v; %d on the disk", when, used, err, disk)
		}
		if used < more {
			t.Errorf("%s: %d bytes counted, fewer than the %d just written", when, used, more)
		}
		return used
	}
	land := func(rel string, size int) {
		t.Helper()
		text := string(make([]byte, size))
		spacesSQLiteLand(t, wk, "alice", rel, &text)
	}
	counts("before the pages are opened", 0)
	wk.PageStore()
	before := counts("at the start", 0)
	land("~/alice/home/big.md", 1000)
	counts("a page in a user's home", before+1000)
	mustDo(t, changeSpaceOf(wk, func(ph shared.PagesHeld) error {
		_, err := wk.MakePrivateSpaceOp(ph, alice, "journal", "Journal")
		return err
	}))
	land("~/alice/journal/big.md", 2000)
	counts("a private space made while running", before+3000)
	if _, err := wk.MakeSpaceOp(access.AsUser("dana"), "shed", "Shed", nil); err != nil {
		t.Fatal(err)
	}
	land("shed/big.md", 4000)
	counts("a made space made while running", before+7000)
	spacesWriteSpace(t, wk, "shed", "title = Shed\nmembers = alice:owns\nended = yes\n")
	spacesWriteSpace(t, wk, "~alice/journal", "title = Journal\nended = yes\n")
	full := counts("both closed", before+7000)
	if _, err := deleteYes(t, wk, "alice", "shed", "shed"); err != nil {
		t.Fatal(err)
	}
	if freed := full - counts("one deleted for good", before+3000); freed < 4000 {
		t.Errorf("%d bytes freed by its deletion, want its 4000", freed)
	}
	changeUser(t, wk, func(f *settingsfile.File) { f.RemoveUser("alice") })
	held := counts("alice removed, her spaces left on the disk", before+3000)

	// So her files take the room they take, from whoever is left.
	s := *wk.Settings()
	s.StorageMax = held + 10
	wk.Current.Store(&s)
	if err := wk.CheckRoom(11); !spacesRefusedWith(err, refusal.RefusedFull) {
		t.Errorf("11 bytes where 10 are left: %v", err)
	}
	if err := wk.CheckRoom(10); err != nil {
		t.Errorf("10 bytes where 10 are left: %v", err)
	}
}

// changeSpaceOf: do under the pages' lock.
func changeSpaceOf(wk *spacesTestWiki, do func(ph shared.PagesHeld) error) (err error) {
	wk.WithPagesLocked(func(ph shared.PagesHeld) { err = do(ph) })
	return err
}
