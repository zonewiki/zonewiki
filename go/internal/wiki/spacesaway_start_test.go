package wiki_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
)

// spacesAwaySQLiteOpen: the SQLite store's opener, set in the build with
// the tag sqlitestore alone (spacesaway_sqlite_test.go); nil: the test on
// it is skipped.
var spacesAwaySQLiteOpen func(db string, rules storage.NameRules, sync bool) (storage.Store, error)

// spacesAwayChild: set in the environment of the child process that starts
// the wiki of ZONE_DATA (TestSpacesAwayChild): the store it is on.
const spacesAwayChild = "ZONE_TEST_SPACES_AWAY_CHILD"

// spacesAwayOn: the store called on ("git", "SQLite") the one in use for
// the test, which is skipped where there is none.
func spacesAwayOn(t *testing.T, on string) {
	t.Helper()
	before := storetest.OpenerInUse()
	t.Cleanup(func() { storetest.UseStore(before) })
	if on == "SQLite" {
		if spacesAwaySQLiteOpen == nil {
			t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
		}
		storetest.UseStore(&store.Opener{Caps: storage.Caps{History: true}, Open: spacesAwaySQLiteOpen})
		return
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	storetest.UseStore(nil)
}

// TestSpacesAwayChild: Zonewiki's start as main makes it, on the store
// named in the environment, only in the child process of spacesAwayStart.
func TestSpacesAwayChild(t *testing.T) {
	on := os.Getenv(spacesAwayChild)
	if on == "" {
		return
	}
	spacesAwayOn(t, on)
	wk := wiki.NewWiki()
	wk.MakeReady(wk.StartFromSettings(wk.OpenFolder(false)))
	wk.Settle()
}

// spacesAwayStart: the start of the wiki in dir on the store on, in a
// child process, as a refusal ends it: its output and error.
func spacesAwayStart(dir, on string) (string, error) {
	cmd := exec.Command(os.Args[0], "-test.run=^TestSpacesAwayChild$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), spacesAwayChild+"="+on, "ZONE_DATA="+dir)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// spacesAwayFiles: the files and links of the wiki in dir by their path,
// with their text or target, but what is in .zone/spaces.
func spacesAwayFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case p == filepath.Join(dir, people.StateDirName, people.SpaceFilesDir) && d.IsDir():
			return fs.SkipDir
		case err != nil:
			return err
		case d.IsDir():
			files[p] = "a folder"
		case d.Type()&fs.ModeSymlink != 0:
			files[p], err = os.Readlink(p)
		default:
			var b []byte
			b, err = os.ReadFile(p)
			files[p] = string(b)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// spacesAwayStarts: a start on the store on of a wiki whose spaces' files
// can't be listed, their folder a link that leads nowhere (a disk not
// mounted) or one without permission: both say so, never taking the wiki
// for one without spaces, and write or remove no file. On git, whose
// stores the files name, the start stops; on SQLite it goes on, every
// made space no one's. With the disk back it starts, saying nothing.
func spacesAwayStarts(t *testing.T, on string) {
	spacesAwayOn(t, on)
	dir := t.TempDir()
	for name, text := range map[string]string{
		people.ConfigName():         "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\nrole = admin\n",
		people.SpaceFileName("dev"): "title = Dev\nmembers = alice:owns\n",
	} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := spacesAwayStart(dir, on); err != nil {
		t.Fatalf("the first start: %v\n%s", err, out)
	}
	spaces, disk := filepath.Join(dir, people.StateDirName, people.SpaceFilesDir), filepath.Join(t.TempDir(), "disk")
	const unread = "every made space is no one's until it can"
	starts := func(why string) {
		t.Helper()
		before := spacesAwayFiles(t, dir)
		out, err := spacesAwayStart(dir, on)
		stopped := err != nil && strings.Contains(out, ".zone/spaces can't be listed")
		if !strings.Contains(out, unread) || on == "git" && !stopped || on == "SQLite" && err != nil {
			t.Errorf("%s: the start: %v\n%s", why, err, out)
		}
		after := spacesAwayFiles(t, dir)
		for p, text := range after {
			if was, there := before[p]; !there || was != text {
				t.Errorf("%s: the start wrote %s", why, p)
			}
		}
		if len(after) < len(before) {
			t.Errorf("%s: the start removed files: %d, were %d", why, len(after), len(before))
		}
	}
	if modetest.FolderModeHolds(t) {
		if err := os.Chmod(spaces, 0); err != nil {
			t.Fatal(err)
		}
		starts("no permission")
		if err := os.Chmod(spaces, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(spaces, disk+".off"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(disk, spaces); err != nil {
		t.Fatal(err)
	}
	starts("the disk not mounted")
	if err := os.Rename(disk+".off", disk); err != nil {
		t.Fatal(err)
	}
	if out, err := spacesAwayStart(dir, on); err != nil || strings.Contains(out, unread) {
		t.Errorf("the disk mounted: %v\n%s", err, out)
	}
}

func TestAStartStopsWhereTheSpacesFilesAreAway(t *testing.T) { spacesAwayStarts(t, "git") }

func TestSQLiteAStartSaysTheSpacesFilesAreAway(t *testing.T) { spacesAwayStarts(t, "SQLite") }
