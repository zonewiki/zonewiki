// The title a user gives their personal space (PrivateSpaceTitleOp of home),
// in the one file that space has.

package spaces

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// homeTitleFile: the path of alice's home's file, its folder made.
func homeTitleFile(t *testing.T, wk *spacesTestWiki) string {
	t.Helper()
	path := wk.StatePath(people.SpaceFilesDir, "~alice", "home")
	mustDo(t, os.MkdirAll(filepath.Dir(path), 0o700))
	return path
}

// The first title makes the file and a later one changes it, what else a hand
// wrote there kept; an empty title is Private again. A title that is none is
// refused, and so is any over a file that can't be read, which stays as it
// lies. Neither the refusal nor the log says a title.
func TestAHomesTitleIsWrittenOverWhatCanBeRead(t *testing.T) {
	for name, c := range map[string]struct {
		was         string // "-": no file; "link", "folder": that
		title, file string // file "": as it was
		called      string
	}{
		"no file":         {"-", " Diary ", "title = Diary\n", "Diary"},
		"an empty file":   {"", "Diary", "title = Diary\n", "Diary"},
		"another title":   {"title = Quillwort\n", "Diary", "title = Diary\n", "Diary"},
		"a hand's ended":  {"title = Quillwort\nended = yes\n", "Diary", "title = Diary\nended = yes\n", "Diary"},
		"no title given":  {"title = Quillwort\n", " ", "title = Private\n", "Private"},
		"none, first":     {"-", "", "title = Private\n", "Private"},
		"two lines given": {"title = Quillwort\n", "a\nb", "", "Quillwort"},
		"an unknown key":  {"titel = Quillwort\n", "Diary", "", "Private"},
		"no setting":      {"Quillwort\n", "Diary", "", "Private"},
		"link":            {"link", "Diary", "", "Private"},
		"folder":          {"folder", "Diary", "", "Private"},
	} {
		t.Run(name, func(t *testing.T) {
			wk := spacesSpacesWiki(t)
			path := homeTitleFile(t, wk)
			switch c.was {
			case "-":
			case "link":
				mustDo(t, os.Symlink("nowhere", path))
			case "folder":
				mustDo(t, os.Mkdir(path, 0o700))
			default:
				mustDo(t, os.WriteFile(path, []byte(c.was), 0o600))
			}
			wk.TakeSpacesNow()
			was, _ := os.Lstat(path)
			var err error
			said := plaintest.StderrOf(t, func() { err = wk.PrivateSpaceTitleOp(access.AsUser("alice"), "home", c.title) })
			_, refused := refusal.RefusalOf(err)
			if refused != (c.file == "") || err != nil && !refused || strings.Contains(fmt.Sprint(said, err), "Quillwort") {
				t.Errorf("%v; the log: %q", err, said)
			}
			if got := wk.PrivateSpaceTitle(access.AsUser("alice"), "home"); got != c.called {
				t.Errorf("it is called %q, not %q", got, c.called)
			}
			if now, _ := os.Lstat(path); refused && now.Mode() != was.Mode() {
				t.Errorf("refused, what lay there is %v, was %v", now.Mode(), was.Mode())
			}
			if c.was == "link" || c.was == "folder" {
				return
			}
			want := c.file
			if refused {
				want = c.was
			}
			if b, err := os.ReadFile(path); err != nil || string(b) != want {
				t.Errorf("its file is %q, %v, not %q", b, err, want)
			}
		})
	}
}

// Who may title it is asked again under the file's lock: a title that waited
// there while its user went, was made a viewer, or their home's deletion
// became certain writes nothing, which the next user of the name would read;
// nor does one whose user's files can't be listed any more, as it wouldn't be
// in effect.
func TestAHomesTitleThatWaitedIsAskedAgain(t *testing.T) {
	const unlisted = "files that can't be listed"
	for what, change := range map[string]func(wk *spacesTestWiki) error{
		"removed": func(wk *spacesTestWiki) error {
			wk.Current.Store(wk.Settings().WithUsers(map[string]*people.User{"dana": {Name: "dana"}}))
			return nil
		},
		"a viewer": func(wk *spacesTestWiki) error {
			wk.Current.Store(wk.Settings().WithUsers(map[string]*people.User{"alice": {Name: "alice", Role: people.RoleViewer}}))
			return nil
		},
		"a deletion open": func(wk *spacesTestWiki) error {
			_, err := wk.WriteSpaceIntent(store.SpaceIntent{User: "dana", Key: "~/alice/home", Direction: store.SpaceErase, Erase: &store.SpaceErased{Owner: "alice"}})
			wk.ReloadMu.Lock() // as eraseHeld has it, the settings lock held too
			defer wk.ReloadMu.Unlock()
			wk.SwapGoingNow()
			return err
		},
		unlisted: func(wk *spacesTestWiki) error {
			err := os.Chmod(wk.StatePath(people.SpaceFilesDir, "~alice"), 0o300)
			wk.ReloadMu.Lock() // TakeSpacesNow but for its rest, which may wait for the settings lock
			defer wk.ReloadMu.Unlock()
			wk.TakeSpaces()
			return err
		},
	} {
		t.Run(what, func(t *testing.T) {
			want := refusal.ErrNotFound.Error()
			if what == unlisted {
				if !modetest.FolderModeHolds(t) {
					t.Skip("a folder's mode keeps nobody out here")
				}
				want = msgEntriesNotNow.With().String()
			}
			wk := spacesSpacesWiki(t)
			path := homeTitleFile(t, wk)
			t.Cleanup(func() { _ = os.Chmod(filepath.Dir(path), 0o700) })
			h, err := wk.LockSettings()
			mustDo(t, err)
			done := make(chan error, 1)
			go func() { done <- wk.PrivateSpaceTitleOp(access.AsUser("alice"), "home", "Diary") }()
			waits := adoptRaceWaiting(done, "TestAHomesTitleThatWaitedIsAskedAgain")
			err = change(wk)
			h.Unlock()
			if !waits || err != nil {
				t.Fatalf("waits for the lock %v, %v", waits, err)
			}
			if err := <-done; err == nil || err.Error() != want {
				t.Errorf("answered %v", err)
			}
			if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("its file is there: %v", err)
			}
		})
	}
}

// While the files of alice's spaces can't be listed no title is given, as it
// wouldn't be in effect; and where the disk takes no write the one before
// stays, in the file and in effect.
func TestAHomesTitleThatCantBeKeptChangesNothing(t *testing.T) {
	for _, c := range []struct {
		mode os.FileMode
		said string // "": the disk's own error
	}{{0o300, msgEntriesNotNow.With().String()}, {0o500, ""}} {
		wk := spacesSpacesWiki(t)
		path, alice := homeTitleFile(t, wk), access.AsUser("alice")
		mustDo(t, wk.PrivateSpaceTitleOp(alice, "home", "Quillwort"))
		dir := filepath.Dir(path)
		if !modetest.FolderModeHolds(t) {
			t.Skip("a folder's mode keeps nobody out here")
		}
		mustDo(t, os.Chmod(dir, c.mode))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		wk.TakeSpacesNow()
		err := wk.PrivateSpaceTitleOp(alice, "home", "Diary")
		mustDo(t, os.Chmod(dir, 0o700))
		if err == nil || c.said != "" && err.Error() != c.said {
			t.Errorf("%o: %v", c.mode, err)
		}
		wk.TakeSpacesNow()
		b, rerr := os.ReadFile(path)
		if got := wk.PrivateSpaceTitle(alice, "home"); got != "Quillwort" || rerr != nil || string(b) != "title = Quillwort\n" {
			t.Errorf("%o: it is called %q, its file %q, %v", c.mode, got, b, rerr)
		}
	}
}

// Titles given at once, to alice's home and to bob's: each home ends with one
// of its own user's, whole, and no title is answered as failed.
func TestHomesTitledAtOnceEachKeepOneWholeTitle(t *testing.T) {
	wk := spacesSpacesWiki(t)
	var all sync.WaitGroup
	given := map[string][]string{}
	for i := range 8 {
		for _, user := range []string{"alice", "bob"} {
			title := user + "'s " + strings.Repeat("long ", i) + "days"
			given[user] = append(given[user], title)
			all.Go(func() {
				if err := wk.PrivateSpaceTitleOp(access.AsUser(user), "home", title); err != nil {
					t.Errorf("%s: %v", title, err)
				}
			})
		}
	}
	all.Wait()
	for user, titles := range given {
		got := wk.PrivateSpaceTitle(access.AsUser(user), "home")
		b, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, "~"+user, "home"))
		if !slices.Contains(titles, got) || err != nil || string(b) != "title = "+got+"\n" {
			t.Errorf("%s's is called %q, its file %q, %v", user, got, b, err)
		}
	}
}
