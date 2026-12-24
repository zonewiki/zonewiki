package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
)

// storesMadeWiki: a wiki on git of the admin dana and alice, that keeps its
// stores made as a server does.
func storesMadeWiki(t *testing.T) *spacesTestWiki {
	t.Helper()
	if storetest.KeptWhole() {
		t.Skip("a wiki kept whole makes no repositories")
	}
	password := "password = " + people.HashPassword("pw") + "\n"
	wk, _ := spacesConfig(t, "[user dana]\nrole = admin\n"+password+"[user alice]\n"+password)
	wk.KeepStoresMade()
	storesMadeThere(t, wk, "~/dana/home", "~/alice/home")
	return wk
}

// storesMadeThere: each of keys is a store of wk's with its repository.
func storesMadeThere(t *testing.T, wk *spacesTestWiki, keys ...string) {
	t.Helper()
	repos, err := wk.Repositories()
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		git, err := history.HasGitDir(filepath.Join(wk.Cfg.Data, filepath.FromSlash(key)))
		if !slices.ContainsFunc(repos, func(r store.Repository) bool { return string(r.Key) == key }) || !git || err != nil {
			t.Errorf("%s has no store (its repository there: %v, %v)", key, git, err)
		}
	}
}

// storesMadePut: the file of the space name written by hand, not taken up.
func storesMadePut(t *testing.T, wk *spacesTestWiki, name string) {
	t.Helper()
	p := wk.StatePath(people.SpaceFilesDir, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, []byte("title = X\nmembers = alice:owns\n"), 0o600)); err != nil {
		t.Error(err)
	}
}

// storesMadeUser: the user name in f, with a password and key = value.
func storesMadeUser(f *settingsfile.File, name, key, value string) {
	f.Set(name, "password", people.HashPassword("pw"))
	f.Set(name, key, value)
}

// Every door that makes a space or a user on a running server ends with the
// repository there, a viewer's and a disabled user's too; so does a hand
// edit of the files at the next look.
func TestEachDoorMakesTheSpacesRepository(t *testing.T) {
	wk := storesMadeWiki(t)
	alice := access.AsUser("alice")
	if _, err := wk.MakeSpaceOp(alice, "garden", "Garden", nil); err != nil {
		t.Fatal(err)
	}
	storesMadeThere(t, wk, "garden")
	wk.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
			t.Fatal(err)
		}
	})
	storesMadeThere(t, wk, "~/alice/journal")
	if err := wk.ChangeSettings("dana", func(f *settingsfile.File) error {
		storesMadeUser(f, "vera", "role", "viewer")
		storesMadeUser(f, "otto", "disabled", "yes")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	storesMadeThere(t, wk, "~/vera/home", "~/otto/home")
	storesMadePut(t, wk, "byhand")
	wk.TakeSpacesNow()
	storesMadeThere(t, wk, "byhand")
}

// storesMadeByAnother: do, a change written by an operation, taken up by
// another request's look, whose round is held once it makes a repository:
// do comes back only with key made.
func storesMadeByAnother(t *testing.T, wk *spacesTestWiki, key string, take func() *people.Settings, do func() error) {
	t.Helper()
	held, free := make(chan bool), make(chan bool)
	wk.Steps = func(at store.Step, _ store.Landing) error {
		if at == "make-store" {
			held <- true
			<-free
		}
		return nil
	}
	defer func() { wk.Steps = nil }()
	before := wk.Settings()
	wk.ReloadMu.Lock()
	done, other := make(chan error, 1), make(chan bool)
	go func() { done <- do() }()
	var s *people.Settings
	for end := time.Now().Add(20 * time.Second); s == nil && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		s = take() // once the operation has written it
	}
	if s == nil || wk.Settings() != before {
		wk.ReloadMu.Unlock()
		t.Fatal("the change was never written, or taken up meanwhile")
	}
	rest := wk.PutInEffect(s)
	wk.LastStat, _ = os.Stat(wk.ConfigPath())
	wk.ReloadMu.Unlock()
	go func() { defer close(other); rest() }()
	<-held
	select {
	case err := <-done:
		t.Errorf("%s: answered before its repository was there (%v)", key, err)
		done <- err
	case <-time.After(300 * time.Millisecond):
	}
	close(free)
	if err := <-done; err != nil {
		t.Errorf("%s: %v", key, err)
	}
	storesMadeThere(t, wk, key)
	<-other
}

// Who makes a space or a user is answered once its repository is there,
// also where another request's look took the change up and makes it.
func TestAnAnswerWaitsForTheRepositoryAnotherMakes(t *testing.T) {
	wk := storesMadeWiki(t)
	alice := access.AsUser("alice")
	spaces := func(key string) func() *people.Settings {
		return func() *people.Settings {
			s := wk.WithSpacesOf(wk.Settings(), wk.Settings())
			if p, _ := place.SpaceAt(key); p.Kind == place.OfSpace && s.Spaces().Space(p.Name) == nil ||
				p.Kind == place.OfUser && s.Spaces().PrivateKept(p.Name, p.Space) == nil {
				return nil
			}
			return s
		}
	}
	storesMadeByAnother(t, wk, "garden", spaces("garden"), func() error {
		_, err := wk.MakeSpaceOp(alice, "garden", "", nil)
		return err
	})
	storesMadeByAnother(t, wk, "~/alice/journal", spaces("~/alice/journal"), func() (err error) {
		wk.WithPagesLocked(func(ph shared.PagesHeld) { _, err = wk.MakePrivateSpaceOp(ph, alice, "journal", "") })
		return err
	})
	storesMadeByAnother(t, wk, "~/vera/home", func() *people.Settings {
		f, err := people.ReadConfigFile(wk.ConfigPath())
		if err != nil || !strings.Contains(f.Text(), "vera") {
			return nil
		}
		s, err := people.LoadSettings(f)
		if err != nil {
			t.Error(err)
			return nil
		}
		return wk.WithSpaceFiles(s)
	}, func() error {
		return wk.ChangeSettings("dana", func(f *settingsfile.File) error {
			storesMadeUser(f, "vera", "role", "viewer")
			return nil
		})
	})
}

// A space added by hand while another is deleted for good is taken up under
// the deletion's locks, and made once they are let go: where the deletion
// stops at a step, and at its end.
func TestADeletionMakesWhatItTookUp(t *testing.T) {
	for _, c := range []struct {
		put, stop store.Step
	}{{put: "erase-intent", stop: stepEraseTaken}, {put: "erase-intent"}, {put: "erase-bytes"}} {
		t.Run(string(c.put+", stopped at "+c.stop), func(t *testing.T) {
			wk := storesMadeWiki(t)
			if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "shed", "The shed", nil); err != nil {
				t.Fatal(err)
			}
			spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\nended = yes\n")
			wk.Steps = func(at store.Step, _ store.Landing) error {
				if at == c.put {
					storesMadePut(t, wk, "added")
				}
				if at == c.stop {
					return errDeleteStop
				}
				return nil
			}
			_, err := deleteYes(t, wk, "alice", "shed", "shed")
			if (err != nil) != (c.stop != "") {
				t.Errorf("answers %v", err)
			}
			storesMadeThere(t, wk, "added")
			if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, "shed")); !os.IsNotExist(err) {
				t.Errorf("shed came back: %v", err)
			}
			if repos, _ := wk.Repositories(); slices.ContainsFunc(repos, func(r store.Repository) bool { return r.Key == storage.StoreKey("shed") }) {
				t.Error("shed is a store")
			}
		})
	}
}

// storesMadeTabs: My tasks of user has its tabs, in their home on disk.
func storesMadeTabs(t *testing.T, wk *spacesTestWiki, user string) bool {
	t.Helper()
	b, err := os.ReadFile(wk.TaskFiles.ListsPath(taskmodel.UserOwner(user)))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Error(err)
	}
	return strings.Contains(string(b), `"mine_tabs"`)
}

// storesMadeAdd: the editor name added on the Users tab.
func storesMadeAdd(wk *spacesTestWiki, name string) error {
	return wk.ChangeSettings("dana", func(f *settingsfile.File) error {
		storesMadeUser(f, name, "role", "editor")
		return nil
	})
}

// A user added while the server runs has My tasks' tabs, written in their
// home, once the change is answered: the homes are made before what else a
// change does (PutInEffect), as no write makes one.
func TestAUserAddedHasTheirTabs(t *testing.T) {
	wk := storesMadeWiki(t)
	if err := storesMadeAdd(wk, "vera"); err != nil {
		t.Fatal(err)
	}
	if !storesMadeTabs(t, wk, "vera") {
		t.Error("vera has no tabs")
	}
}

// So too where a second change comes while the first one's round still makes
// a home: the second doesn't wait for it, gives its own user their tabs and
// leaves nothing at the place of the home still being made; that user has
// theirs once the first is answered.
func TestAUserAddedBesideAnothersRoundHasTheirTabs(t *testing.T) {
	wk := storesMadeWiki(t)
	held, free := make(chan bool), make(chan bool)
	var first atomic.Bool
	wk.Steps = func(at store.Step, _ store.Landing) error {
		if at == "make-store" && first.CompareAndSwap(false, true) {
			held <- true
			<-free
		}
		return nil
	}
	defer func() { wk.Steps = nil }()
	done := make(chan error, 1)
	go func() { done <- storesMadeAdd(wk, "vera") }()
	select {
	case <-held:
	case err := <-done:
		t.Fatalf("vera's home isn't made by her change (%v)", err)
	}
	err := storesMadeAdd(wk, "otto")
	if err != nil || !storesMadeTabs(t, wk, "otto") {
		t.Errorf("otto, added while vera's home is made: %v, tabs %v", err, storesMadeTabs(t, wk, "otto"))
	}
	if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, "~", "vera")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("vera's folder is there before her home is (%v)", err)
	}
	close(free)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	storesMadeThere(t, wk, "~/vera/home", "~/otto/home")
	if !storesMadeTabs(t, wk, "vera") {
		t.Error("vera has no tabs")
	}
}

// Whoever's round makes a home, its user has their tabs: a user's change in
// effect whose round hasn't begun, while a round for a space added by hand
// takes on the user's home too, and gives no tabs for its own change.
func TestAHomeMadeByASpacesRoundHasItsTabs(t *testing.T) {
	wk := storesMadeWiki(t)
	held, free := make(chan bool, 10), make(chan bool)
	wk.Steps = func(at store.Step, _ store.Landing) error {
		if at == "make-store" {
			held <- true
			<-free
		}
		return nil
	}
	defer func() { wk.Steps = nil }()
	rest := storesMadeTaken(t, wk, "vera")
	storesMadePut(t, wk, "byhand")
	other := make(chan bool)
	go func() { defer close(other); wk.TakeSpacesNow() }()
	<-held
	<-held
	rest() // passes over vera's home: the other round's
	if storesMadeTabs(t, wk, "vera") {
		t.Error("vera has tabs before her home is made")
	}
	close(free)
	<-other
	storesMadeThere(t, wk, "~/vera/home", "byhand")
	if !storesMadeTabs(t, wk, "vera") {
		t.Error("vera has no tabs")
	}
}

// storesMadeTaken: the editor name added to the settings file by hand and
// taken up by a request's look, its rest handed back, not yet run.
func storesMadeTaken(t *testing.T, wk *spacesTestWiki, name string) (rest func()) {
	t.Helper()
	f, err := people.ReadConfigFile(wk.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	storesMadeUser(f, name, "role", "editor")
	if err := os.WriteFile(wk.ConfigPath(), []byte(f.Text()), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.ReloadMu.Lock()
	defer wk.ReloadMu.Unlock()
	wk.LastLook = time.Time{}
	if rest, err = wk.lookAtSettings(); err != nil || wk.Settings().Users[name] == nil {
		t.Fatalf("%s isn't in effect: %v", name, err)
	}
	return rest
}

// So too where the home fails in the change's own round and is made by its
// second try (makeHomesOfNew), after the tabs were refused.
func TestAHomeMadeByTheSecondTryHasItsTabs(t *testing.T) {
	wk := storesMadeWiki(t)
	var first atomic.Bool
	wk.Steps = func(at store.Step, _ store.Landing) error {
		if at == "make-store" && first.CompareAndSwap(false, true) {
			return os.ErrPermission
		}
		return nil
	}
	defer func() { wk.Steps = nil }()
	if err := storesMadeAdd(wk, "vera"); err != nil {
		t.Fatal(err)
	}
	storesMadeThere(t, wk, "~/vera/home")
	if !first.Load() || !storesMadeTabs(t, wk, "vera") {
		t.Error("vera has no tabs")
	}
}

// So too where a deletion for good makes the home, under the page lock its
// caller holds: the user came into effect while it ran, their own change's
// round not begun.
func TestAHomeMadeByADeletionHasItsTabs(t *testing.T) {
	wk := storesMadeWiki(t)
	if _, err := wk.MakeSpaceOp(access.AsUser("alice"), "shed", "The shed", nil); err != nil {
		t.Fatal(err)
	}
	spacesWriteSpace(t, wk, "shed", "title = The shed\nmembers = alice:owns\nended = yes\n")
	storesMadeTaken(t, wk, "vera") // its rest never run, as if its request hung
	if _, err := deleteYes(t, wk, "alice", "shed", "shed"); err != nil {
		t.Fatal(err)
	}
	storesMadeThere(t, wk, "~/vera/home")
	if !storesMadeTabs(t, wk, "vera") {
		t.Error("vera has no tabs")
	}
}
