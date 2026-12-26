package store

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/modetest"
)

// storePlaceStore: a store of format 4 whose folder holds what
// StorePlaceOnDisk is asked of: folders (dirs), files and links.
func storePlaceStore(t *testing.T) *Store {
	t.Helper()
	st := takeFolderStore(t, "4\n", false, "main", "full/deep", "empty", "Garden", "both", "~/alice/journal", "~/Dave/home", "elsewhere/x")
	for _, f := range []string{"plain", "BOTH", "~/alice/note"} {
		if err := os.WriteFile(filepath.Join(st.Cfg.Data, filepath.FromSlash(f)), []byte("x"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for _, l := range []string{"link", "~/erin"} {
		if err := os.Symlink(filepath.Join(st.Cfg.Data, "elsewhere"), filepath.Join(st.Cfg.Data, filepath.FromSlash(l))); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// StorePlaceOnDisk tells a folder (an empty one too) from a file or a
// link at a store's place, its name and its user's in any case, and is an
// error where the way goes through a link: never "nothing there".
func TestStorePlaceOnDiskSaysWhatLiesThere(t *testing.T) {
	t.Parallel()
	st := storePlaceStore(t)
	for _, c := range []struct {
		key                     string
		there, notFolder, fails bool
	}{
		{key: "loft"},
		{key: "full", there: true},
		{key: "empty", there: true},
		{key: "garden", there: true},
		{key: "both", there: true},
		{key: "plain", there: true, notFolder: true},
		{key: "link", there: true, notFolder: true},
		{key: "~/alice/journal", there: true},
		{key: "~/alice/note", there: true, notFolder: true},
		{key: "~/alice/loft"},
		{key: "~/bob/home"},
		{key: "~/dave/home", there: true},
		{key: "~/erin/x", fails: true},
		{key: "~/erin/home", fails: true},
		{key: "~/alice", there: true}, // the folder a user's stores lie in
		{key: "~/dave", there: true},
		{key: "~/erin", there: true, notFolder: true},
		{key: "~/bob"},
	} {
		there, notFolder, err := st.StorePlaceOnDisk(c.key)
		if there != c.there || notFolder != c.notFolder || (err != nil) != c.fails {
			t.Errorf("%s: there %v, no folder %v, %v; want %v, %v, failing %v", c.key, there, notFolder, err, c.there, c.notFolder, c.fails)
		}
	}
}

// A folder on the way that can't be listed is the error, not a free place.
func TestStorePlaceOnDiskFailsWhereItCantList(t *testing.T) {
	t.Parallel()
	if !modetest.FolderModeHolds(t) {
		t.Skip("this process lists a folder past its mode")
	}
	st := storePlaceStore(t)
	for key, dir := range map[string]string{"~/alice/loft": "~/alice", "~/bob/home": "~", "~/bob": "~", "loft": ""} {
		dir = filepath.Join(st.Cfg.Data, filepath.FromSlash(dir))
		if err := os.Chmod(dir, 0o311); err != nil {
			t.Fatal(err)
		}
		_, _, err := st.StorePlaceOnDisk(key)
		if cerr := os.Chmod(dir, 0o755); cerr != nil {
			t.Fatal(cerr)
		}
		if err == nil {
			t.Errorf("%s: no error with %s unlisted", key, dir)
		}
	}
}

// StorePlaceAt finds what lies at exactly the key's folder, by its path,
// not another case's; a link on the way, or a folder there that can't be
// entered, is the error.
func TestStorePlaceAtFindsOnlyTheExactName(t *testing.T) {
	t.Parallel()
	st := storePlaceStore(t)
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "garden")); err == nil {
		t.Skip("this disk ignores case")
	}
	for key, want := range map[string]string{
		"loft": "", "garden": "", "~/dave/home": "", "~/alice/loft": "", "~/bob/home": "",
		"full": "full", "empty": "empty", "plain": "plain", "link": "link", "~/alice/note": "~/alice/note",
	} {
		if want != "" {
			want = filepath.Join(st.Cfg.Data, filepath.FromSlash(want))
		}
		if at, err := st.StorePlaceAt(key); at != want || err != nil {
			t.Errorf("%s: %q, %v; want %q", key, at, err, want)
		}
	}
	if at, err := st.StorePlaceAt("~/erin/x"); at != "" || err == nil {
		t.Errorf("behind a link: %q, %v; want the error", at, err)
	}
	if !modetest.FolderModeHolds(t) {
		return
	}
	alice := filepath.Join(st.Cfg.Data, "~", "alice")
	if err := os.Chmod(alice, 0o600); err != nil {
		t.Fatal(err)
	}
	at, err := st.StorePlaceAt("~/alice/loft")
	if cerr := os.Chmod(alice, 0o755); cerr != nil {
		t.Fatal(cerr)
	}
	if at != "" || err == nil {
		t.Errorf("in a folder it can't enter: %q, %v; want the error", at, err)
	}
}
