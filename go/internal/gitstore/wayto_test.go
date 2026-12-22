package gitstore

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// The way to a store's folder: there, a part not there, the first link or
// file on it named and nothing past it looked at, and a part that can't be
// looked at the error, never "not there". The data folder itself may be a
// link.
func TestWayToAStoresFolder(t *testing.T) {
	top := t.TempDir()
	data := filepath.Join(top, "data")
	if err := os.MkdirAll(filepath.Join(data, "~/alice/home"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "raw"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for from, to := range map[string]string{"data/~/bob": "data/~/alice", "data/lost": "none", "linked": "data"} {
		if err := os.Symlink(filepath.Join(top, to), filepath.Join(top, from)); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		data, folder string
		there        bool
		blocked      string
		link         bool
	}{
		{"data", "~/alice/home", true, "", false},
		{"linked", "~/alice/home", true, "", false},
		{"data", "~/alice/journal", false, "", false},
		{"data", "~/carol/home", false, "", false},
		{"data", "~/bob", false, "data/~/bob", true},
		{"data", "~/bob/home", false, "data/~/bob", true},
		{"data", "lost", false, "data/lost", true},
		{"data", "raw", false, "data/raw", false},
		{"data", "raw/home", false, "data/raw", false},
	} {
		blocked := ""
		if c.blocked != "" {
			blocked = filepath.Join(top, c.blocked)
		}
		there, at, link, err := WayTo(filepath.Join(top, c.data), c.folder)
		if err != nil || there != c.there || at != blocked || link != c.link {
			t.Errorf("%s in %s: there %v, blocked %q, link %v, %v; want %v, %q, %v", c.folder, c.data, there, at, link, err, c.there, blocked, c.link)
		}
	}
	there, at, _, err := WayTo(filepath.Join(data, "raw"), "home") // below a file: ENOTDIR
	if err == nil || errors.Is(err, fs.ErrNotExist) || there || at != "" {
		t.Errorf("below a file: there %v, blocked %q, %v; want an error, not \"not there\"", there, at, err)
	}
}
