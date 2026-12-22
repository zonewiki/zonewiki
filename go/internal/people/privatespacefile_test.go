package people

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A private space's file is there or not; where its folder, or that of all
// the spaces' files, is a link that leads nowhere, or that is missing, or the key is no
// private space's, that is an error, never "not there".
func TestPrivateSpaceFileThere(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	dir, away := filepath.Join(top, "wiki", ".zone", "spaces"), filepath.Join(top, "away", ".zone")
	if err := errors.Join(os.MkdirAll(filepath.Join(dir, "~alice"), 0o700), os.WriteFile(filepath.Join(dir, "~alice", "dev"), nil, 0o600),
		os.Symlink(filepath.Join(top, "none"), filepath.Join(dir, "~bob")), os.MkdirAll(away, 0o700), os.Symlink(filepath.Join(top, "none"), filepath.Join(away, "spaces"))); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		wiki, key      string
		there, refused bool
	}{
		{"wiki", "~/alice/dev", true, false},
		{"wiki", "~/alice/ops", false, false},
		{"wiki", "~/carol/dev", false, false},
		{"none", "~/alice/dev", false, true},
		{"wiki", "~/bob/dev", false, true},
		{"away", "~/alice/dev", false, true},
		{"wiki", "dev", false, true},
		{"wiki", "~/alice", false, true},
	} {
		if there, err := PrivateSpaceFileThere(filepath.Join(top, c.wiki), c.key); there != c.there || (err != nil) != c.refused {
			t.Errorf("%s in %s: %v, %v; want %v, refused: %v", c.key, c.wiki, there, err, c.there, c.refused)
		}
	}
}
