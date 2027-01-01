package access

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
)

// spaceFileReadDir: the spaces' folder made unreadable and unsearchable
// for the rest of the test (put back after, so the folder can go); the
// test is skipped where permissions aren't enforced (root).
func spaceFileReadDir(t *testing.T, ac *Access) {
	t.Helper()
	dir := ac.StatePath(people.SpaceFilesDir)
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("permissions aren't enforced here (root)")
	}
}

// The spaces' names, from the folder: the spaces' files, and apart from them
// a name at which no file lies (here a folder); none where
// the folder isn't there, an error where it can't be listed.
func TestSpaceFileReadNames(t *testing.T) {
	ac := spacesWiki(t)
	if err := os.RemoveAll(ac.StatePath(people.SpaceFilesDir)); err != nil {
		t.Fatal(err)
	}
	if names, noFile, err := ac.SpaceFileNames(); err != nil || names != nil || noFile != nil {
		t.Fatalf("no folder: %v, %v, %v", names, noFile, err)
	}
	writeSpace(t, ac, "garden", "members = alice\n")
	for _, other := range []string{".garden.lock", ".tmp-x"} {
		if err := os.WriteFile(ac.StatePath(people.SpaceFilesDir, other), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(ac.StatePath(people.SpaceFilesDir, "shed"), 0o700); err != nil {
		t.Fatal(err)
	}
	if names, noFile, err := ac.SpaceFileNames(); err != nil || !slices.Equal(names, []string{"garden"}) || !slices.Equal(noFile, []string{"shed"}) {
		t.Fatalf("names %v, no file %v, %v; want garden, and shed as no file", names, noFile, err)
	}
	spaceFileReadDir(t, ac)
	if _, _, err := ac.SpaceFileNames(); err == nil {
		t.Fatal("an unreadable folder listed no error")
	}
}

// Whether a space's file is there: one that can't be looked at is there,
// with the error, so a name stays taken and makePrivateAgain's move isn't
// taken as one into a free name.
func TestSpaceFileReadThereIsClosed(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "garden", "members = alice\n")
	if there, err := ac.SpaceFileThere("garden"); !there || err != nil {
		t.Fatalf("garden: %v, %v", there, err)
	}
	if there, err := ac.SpaceFileThere("~alice/journal"); there || err != nil {
		t.Fatalf("absent: %v, %v", there, err)
	}
	spaceFileReadDir(t, ac)
	if there, err := ac.SpaceFileThere("orchard"); !there || err == nil {
		t.Fatalf("unsearchable folder: there %v, %v, want there with an error", there, err)
	}
}

// A space's text: not there apart from unreadable.
func TestSpaceFileReadText(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "garden", "members = alice\n")
	if text, there, err := ac.ReadSpaceFile("garden"); text != "members = alice\n" || !there || err != nil {
		t.Fatalf("garden: %q, %v, %v", text, there, err)
	}
	if text, there, err := ac.ReadSpaceFile("orchard"); text != "" || there || err != nil {
		t.Fatalf("absent: %q, %v, %v", text, there, err)
	}
	spaceFileReadDir(t, ac)
	if _, _, err := ac.ReadSpaceFile("garden"); err == nil {
		t.Fatal("an unreadable file read without error")
	}
}

// The spaces' log, opened: its lines where it is, fs.ErrNotExist where
// it isn't; a link that leads nowhere is a log that can't be read, for a
// deletion's line too, and no line is written through it, which would begin
// a new log there; one that leads to a log takes the line.
func TestSpaceFileReadLog(t *testing.T) {
	ac := spacesWiki(t)
	_ = os.Remove(ac.StatePath(people.SpacesLogName))
	if _, err := ac.SpacesLog(); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("no log: %v, want fs.ErrNotExist", err)
	}
	if err := ac.appendSpaceLog(people.SpaceLogLine{By: "alice", Space: "garden"}); err != nil {
		t.Fatal(err)
	}
	f, err := ac.SpacesLog()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if b, _ := io.ReadAll(f); !strings.Contains(string(b), `"garden"`) {
		t.Fatal("the log read empty")
	}
	path := ac.StatePath(people.SpacesLogName)
	if err := errors.Join(os.Remove(path), os.Symlink(path+".away", path)); err != nil {
		t.Fatal(err)
	}
	if _, err := ac.SpacesLog(); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a link to nowhere: %v, want an error that isn't fs.ErrNotExist", err)
	}
	if err := ac.LogSpaceDeleted(nil, "alice", "garden"); err == nil {
		t.Error("a deletion is logged though whether the log has it can't be told")
	}
	line := people.SpaceLogLine{By: "alice", Space: "dev"}
	if err := ac.appendSpaceLog(line); err == nil || !strings.Contains(err.Error(), "leads nowhere") {
		t.Errorf("a line through a link to nowhere: %v, want refused", err)
	}
	if _, err := os.Lstat(path + ".away"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a new log is begun where the link leads: %v", err)
	}
	if err := os.WriteFile(path+".away", []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ac.appendSpaceLog(line); err != nil {
		t.Errorf("a line through a link to a log: %v", err)
	}
	if b, _ := os.ReadFile(path + ".away"); !strings.HasPrefix(string(b), "{}\n{") || !strings.Contains(string(b), `"dev"`) {
		t.Errorf("the log the link leads to: %q", b)
	}
}

// The settings with the spaces' files: a file written past Zonewiki is
// in the book they carry.
func TestSpaceFileReadWithSpaceFiles(t *testing.T) {
	ac := spacesWiki(t)
	p := ac.StatePath(people.SpaceFilesDir, "garden")
	if err := os.WriteFile(p, []byte("members = alice\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(ac.Settings().Spaces().Names(), "garden") {
		t.Fatal("garden taken up before WithSpaceFiles")
	}
	if !slices.Contains(ac.WithSpaceFiles(ac.Settings()).Spaces().Names(), "garden") {
		t.Fatal("WithSpaceFiles left garden out")
	}
}

// Released Zonewiki (0.8.0) reads .zone/spaces/ flat and skips every entry
// whose name is no space's: ~alice is none, so its files are no made
// space's, in the book or in what the commands list.
func TestAPrivateSpacesFileIsNoMadeSpaces(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	names, _, err := ac.SpaceFileNames()
	if err != nil || slices.ContainsFunc(names, func(n string) bool { return strings.Contains(n, "~") || n == "journal" }) {
		t.Errorf("%v %v", names, err)
	}
	if slices.Contains(ac.SpaceNames(), "journal") || ac.Settings().Spaces().Space("~alice") != nil {
		t.Error("a made space")
	}
}

// A space's file read as a space: what it says, Broken where it can't be
// read or is empty.
func TestSpaceFileReadSpace(t *testing.T) {
	ac := spacesWiki(t)
	writeSpace(t, ac, "garden", "title = Garden\nmembers = alice\n")
	writeSpace(t, ac, "shed", "")
	if sp := ac.ReadSpace("garden"); sp.Broken != "" || sp.Title != "Garden" {
		t.Fatalf("garden: %+v", sp)
	}
	if sp := ac.ReadSpace("shed"); sp.Broken == "" {
		t.Fatal("an empty file read as a space")
	}
	if sp := ac.ReadSpace("orchard"); sp.Broken == "" {
		t.Fatal("an absent file read as a space")
	}
}

// The folder of a user's private spaces' files is found in any case,
// whether or not it can be read; where the spaces' files can't be listed,
// the error.
func TestHasPrivateSpaceFilesInAnyCaseAndUnread(t *testing.T) {
	ac := spacesWiki(t)
	dir := ac.StatePath(people.SpaceFilesDir)
	has := func(name string, want, fails bool) {
		t.Helper()
		if got, err := ac.HasPrivateSpaceFiles(name); got != want || (err != nil) != fails {
			t.Errorf("%s: %v, %v; want %v, failing %v", name, got, err, want, fails)
		}
	}
	has("fay", false, false)
	writeSpaceFile(t, ac, "~fay/journal", "title = Secret\n")
	writeSpaceFile(t, ac, "~Gus/journal", "title = Secret\n")
	mustDo(t, os.Chmod(filepath.Join(dir, "~fay"), 0))
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "~fay"), 0o700) })
	has("fay", true, false)
	has("gus", true, false)
	has("fa", false, false)
	if modetest.FolderModeHolds(t) {
		mustDo(t, os.Chmod(dir, 0o300))
		has("fa", false, true)
		mustDo(t, os.Chmod(dir, 0o700))
	}
}

// The spaces' files' folder a link that leads nowhere (a disk not
// mounted) is an error, never "no file", which would hand a private space
// to whoever takes the name; no folder at all is none.
func TestHasPrivateSpaceFilesPastADanglingLink(t *testing.T) {
	ac := spacesWiki(t)
	writeSpaceFile(t, ac, "~fay/journal", "title = Secret\n")
	dir := ac.StatePath(people.SpaceFilesDir)
	away := filepath.Join(t.TempDir(), "disk")
	mustDo(t, os.Rename(dir, away))
	if has, err := ac.HasPrivateSpaceFiles("fay"); has || err != nil {
		t.Errorf("no folder: %v, %v; want none", has, err)
	}
	mustDo(t, os.Symlink(away, dir))
	if has, err := ac.HasPrivateSpaceFiles("fay"); !has || err != nil {
		t.Errorf("the disk mounted: %v, %v; want the file there", has, err)
	}
	mustDo(t, os.Rename(away, away+".off"))
	if has, err := ac.HasPrivateSpaceFiles("fay"); err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the link leads nowhere: %v, %v; want an error, not not there", has, err)
	}
}

// LogSpaceNamed leaves one line of the space in the log, whoever's, and
// writes none where the log can't be read, which is an error.
func TestLogSpaceNamedOnce(t *testing.T) {
	ac := spacesWiki(t)
	path := ac.StatePath(people.SpacesLogName)
	line := func(by, space string) string {
		return `{"at":"2027-01-01T08:00:00Z","by":"` + by + `","space":"` + space + `"}` + "\n"
	}
	ac.Clock = func() time.Time { return time.Date(2027, 1, 1, 8, 0, 0, 0, time.UTC) }
	for _, c := range []struct{ log, want string }{
		{"", line("alice", "main")},
		{line("bob", "dev"), line("bob", "dev") + line("alice", "main")},
		{line("bob", "main"), line("bob", "main")},
	} {
		if err := os.WriteFile(path, []byte(c.log), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := ac.LogSpaceNamed(nil, "alice", "main"); err != nil {
			t.Error(err)
		}
		if b, err := os.ReadFile(path); string(b) != c.want {
			t.Errorf("the log %q became %q, %v, want %q", c.log, b, err, c.want)
		}
	}
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
		t.Fatal(err)
	}
	if err := ac.LogSpaceNamed(nil, "alice", "main"); err == nil {
		t.Error("a log that can't be read: no error")
	}
}
