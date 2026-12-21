package wiki

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// newerLayoutListing: every path in dir, with its mode and size.
func newerLayoutListing(t *testing.T, dir string) []string {
	t.Helper()
	var all []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		all = append(all, fmt.Sprintf("%s %v %d", p, fi.Mode(), fi.Size()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(all)
	return all
}

// Zonewiki's start (in a child process, as main makes it) refuses a
// folder in a newer Zonewiki's layout, its format file in .zone (a file
// or a symlink), in the newer format's words, and writes nothing there:
// no git init, no format file, no _assets.
func TestAStartRefusesANewerLayoutAndWritesNothing(t *testing.T) {
	for _, format := range []string{"file", "symlink", "file, no repository in main/"} {
		dir := t.TempDir()
		folders := []string{".zone", "main/.git", "dev/.git", "spaces"}
		if strings.HasSuffix(format, "main/") {
			folders = []string{".zone", "spaces"} // the format file alone refuses
		}
		for _, p := range folders {
			if err := os.MkdirAll(filepath.Join(dir, p), 0o777); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(dir, ".zone", "secret_key"), []byte("k"), 0o600); err != nil {
			t.Fatal(err)
		}
		var err error
		if strings.HasPrefix(format, "file") {
			err = os.WriteFile(filepath.Join(dir, ".zone", "format"), []byte("4\n"), 0o666)
		} else {
			err = os.Symlink(filepath.Join(dir, "nowhere"), filepath.Join(dir, ".zone", "format"))
		}
		if err != nil {
			t.Fatal(err)
		}
		before := newerLayoutListing(t, dir)
		out, err := startKindChildRun(dir)
		if err == nil || !strings.Contains(out, "which a newer Zonewiki wrote") {
			t.Errorf(".zone/format a %s: started (%v): %s", format, err, out)
		}
		if after := newerLayoutListing(t, dir); !slices.Equal(before, after) {
			t.Errorf(".zone/format a %s: the folder changed:\nbefore %q\nafter  %q", format, before, after)
		}
	}
}

// A folder .zone/format is this Zonewiki's own format stage, not a newer
// layout: a new wiki's folder holding one still starts.
func TestAStartGoesOnBesideAFormatStageFolder(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".zone", "format"), 0o777); err != nil {
		t.Fatal(err)
	}
	if out, err := startKindChildRun(dir); err != nil {
		t.Errorf("refused (%v): %s", err, out)
	}
}
