package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/atomicfile"
)

// finishLogged: what st's finish of the cut-off first writes logs.
func finishLogged(t *testing.T, st *Store) string {
	t.Helper()
	return finishStderr(t, func() {
		if err := st.finishTemps(); err != nil {
			t.Errorf("the start's finish: %v", err)
		}
	})
}

// finishSays: log holds each of the words.
func finishSays(t *testing.T, what, log string, words ...string) {
	t.Helper()
	for _, w := range words {
		if !strings.Contains(log, w) {
			t.Errorf("%s: the log doesn't say %q: %s", what, w, log)
		}
	}
}

// A link on the way to a cut-off store's place, or at the place itself
// (to a repository elsewhere): nothing is put through it, the temp folder
// and the line stay, and once the link is gone the next start finishes it.
// main/'s stops the start.
func TestFinishTempsThroughNoLink(t *testing.T) {
	for _, c := range []struct{ key, link string }{{"~/alice/journal", "~/alice"}, {"plans", "plans"}, {"main", "main"}} {
		st := initFolderStore(t)
		st.Cfg.Init = false
		if c.key == "main" {
			finishTempsKilled(t, st, stepListStore, func() error { return st.StartFolder(st.Settings()) })
		} else {
			st = finishTempsStore(t, true)
			finishTempsCut(t, st, c.key, stepListStore)
		}
		want := reposListOf(t, st)[c.key]
		out := t.TempDir()
		if c.key == c.link {
			startFolderGitInit(t, out)
		}
		before, _ := os.ReadDir(out)
		link := filepath.Join(st.Cfg.Data, filepath.FromSlash(c.link))
		lostStoreMust(t, os.RemoveAll(link), os.MkdirAll(filepath.Dir(link), 0o777), os.Symlink(out, link))
		var err error
		log := finishStderr(t, func() { err = st.finishTemps() })
		if (err != nil) != (c.key == "main") {
			t.Errorf("%s: the start's finish: %v; want only main/ to stop it", c.key, err)
		} else if err != nil {
			log = err.Error()
		}
		finishSays(t, c.key, log, st.StatePath("tmp", storeTempPrefix), "is a link")
		if after, err := os.ReadDir(out); err != nil || len(after) != len(before) {
			t.Errorf("%s: outside the wiki %v (%v), want %v", c.key, after, err, before)
		}
		if got := reposListOf(t, st)[c.key]; got != want {
			t.Errorf("%s: listed %+v, want %+v kept", c.key, got, want)
		}
		lostStoreMust(t, os.Remove(link))
		finishLogged(t, st)
		firstWriteTmpEmpty(t, st)
		if _, err := os.Lstat(filepath.Join(keyDir(st.Cfg.Data, mainStore), "..", filepath.FromSlash(c.key), ".git")); err != nil {
			t.Errorf("%s: not put in place once the link is gone: %v", c.key, err)
		}
	}
}

// A link that comes on the way while a first write makes the store: the
// write is refused, nothing put outside the wiki, and nothing stays listed.
func TestFirstWriteThroughNoLink(t *testing.T) {
	st := finishTempsStore(t, true)
	out := t.TempDir()
	alice := filepath.Join(st.Cfg.Data, "~", "alice")
	st.Steps = func(step Step, _ Landing) error {
		if step != stepListStore {
			return nil
		}
		return errors.Join(os.RemoveAll(alice), os.MkdirAll(filepath.Dir(alice), 0o777), os.Symlink(out, alice))
	}
	if _, err := firstWriteLand(t, st, "~/alice/journal/p.md", "x\n"); err == nil || !strings.Contains(err.Error(), "is a link") {
		t.Errorf("%v, want refused for the link", err)
	}
	if es, err := os.ReadDir(out); err != nil || len(es) != 0 {
		t.Errorf("outside the wiki %v (%v), want nothing", es, err)
	}
	if m, listed := reposListOf(t, st)["~/alice/journal"]; listed {
		t.Errorf("listed %+v", m)
	}
	firstWriteTmpEmpty(t, st)
}

// The repository of the space itself that can't be judged (its HEAD
// broken) loses its line as another's does, and the log says that it
// couldn't be judged and how the line goes back.
func TestFinishTempsUnjudgedSaysHowTheLineGoesBack(t *testing.T) {
	st := finishTempsStore(t, true)
	tmp := finishTempsCut(t, st, "plans", stepListStore)
	m, plans := reposListOf(t, st)["plans"], filepath.Join(st.Cfg.Data, "plans")
	lostStoreMust(t, os.CopyFS(plans, os.DirFS(filepath.Join(tmp, storeTempRepo))),
		os.WriteFile(filepath.Join(plans, ".git", "HEAD"), []byte("broken\n"), 0o644))
	log := finishLogged(t, st)
	finishSays(t, "unjudged", log, plans+" is there already", "couldn't be judged the space's own", "put the line back", "plans write "+m.Sha)
	if _, listed := reposListOf(t, st)["plans"]; listed {
		t.Error("still listed")
	}
	firstWriteTmpEmpty(t, st)
}

// What Zonewiki 0.9.0 left, stopped between its rename and its listing: the
// log names the folder and says it may be moved away; with no repository
// there, no key in the temp folder, or a space on the list (stopped after
// the listing: its folder may hold pages), only that nothing was put in
// place.
func TestFinishTempsSaysWhatAnOlderZonewikiLeft(t *testing.T) {
	st := finishTempsStore(t, true)
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatal(err)
	}
	lostStoreMust(t, unlistRepo(st.Cfg.Data, reposListOf(t, st)["plans"]))
	for text, says := range map[string]string{"plans": filepath.Join(st.Cfg.Data, "plans") + " in place", "dev": "nothing was put in place", "main": "nothing was put in place", "": "nothing was put in place"} {
		tmp := st.StatePath("tmp", storeTempPrefix+"write-"+strings.Repeat("ab", 16)+"-1")
		lostStoreMust(t, os.MkdirAll(tmp, 0o700))
		if text != "" {
			lostStoreMust(t, os.WriteFile(filepath.Join(tmp, storeTempLine), []byte(text), 0o600))
		}
		log := finishLogged(t, st)
		finishSays(t, text, log, says)
		if named := strings.Contains(log, "an older Zonewiki"); named != (text == "plans") {
			t.Errorf("%q: the folder in place named %v: %s", text, named, log)
		}
		firstWriteTmpEmpty(t, st)
	}
}

// A folder in .zone/tmp that only begins like a temp folder of a first
// write or an adopt (someone's own) is left with what it holds; one named
// as Zonewiki names them goes, or as 0.9.0 named a first write's.
func TestFinishTempsLeavesOtherNames(t *testing.T) {
	st := finishTempsStore(t, true)
	digest := strings.Repeat("ab", 16)
	others := []string{"notes", "2026-notes", "2026-12-24", "", "write-" + digest, "write-" + digest + "-1a", "notes-" + digest + "-1", "write-2026-1"}
	for _, prefix := range []string{storeTempPrefix, adoptTempPrefix} {
		for _, rest := range others {
			firstWriteFile(t, st, ".zone/tmp/"+prefix+rest+"/p.md", "mine\n")
		}
		firstWriteFile(t, st, ".zone/tmp/"+prefix+"4021/p.md", "half made\n")
	}
	for _, how := range []string{"write", "start"} { // 0.9.0's; it had none of adopt's
		firstWriteFile(t, st, ".zone/tmp/"+storeTempPrefix+how+"-"+digest+"-77/p.md", "half made\n")
	}
	firstWriteFile(t, st, ".zone/tmp/"+adoptTempPrefix+"write-"+digest+"-77/p.md", "mine\n")
	log := finishLogged(t, st)
	for _, prefix := range []string{storeTempPrefix, adoptTempPrefix} {
		for _, rest := range others {
			if b, err := os.ReadFile(st.StatePath("tmp", prefix+rest, "p.md")); err != nil || string(b) != "mine\n" {
				t.Errorf("%s%s: %q, %v; want it left", prefix, rest, b, err)
			}
		}
		if _, err := os.Lstat(st.StatePath("tmp", prefix+"4021")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s4021: %v, want it taken away", prefix, err)
		}
	}
	for name, stays := range map[string]bool{storeTempPrefix + "write-": false, storeTempPrefix + "start-": false, adoptTempPrefix + "write-": true} {
		if _, err := os.Lstat(st.StatePath("tmp", name+digest+"-77")); (err == nil) != stays {
			t.Errorf("%s…: %v, want it left: %v", name, err, stays)
		}
	}
	if strings.Contains(log, "notes") {
		t.Errorf("a folder of someone's own is said to be Zonewiki's: %s", log)
	}
}

// The start's finish says a rename that failed apart from a sync that
// failed after it: the first is off the list, the second in place.
func TestFinishTempsSaysWhichStepFailed(t *testing.T) {
	for step, says := range map[Step]string{stepListStore: "it couldn't be put in place (no disk)", stepSyncStore: "but the sync to disk failed (no disk)"} {
		st := finishTempsStore(t, true)
		finishTempsCut(t, st, "plans", stepListStore)
		st.Steps = func(at Step, _ Landing) error {
			if at == step {
				return errors.New("no disk")
			}
			return nil
		}
		finishSays(t, string(step), finishLogged(t, st), says)
		if _, listed := reposListOf(t, st)["plans"]; listed != (step == stepSyncStore) {
			t.Errorf("%s: listed %v", step, listed)
		}
	}
}

// A new wiki's main/ cut off, its temp folder's line unreadable: the start
// stops and names that folder, not a backup, and once it can be read the
// next start finishes it.
func TestFinishTempsUnreadableWithoutMainStops(t *testing.T) {
	st := initFolderStore(t)
	st.Cfg.Init = false
	finishTempsKilled(t, st, stepListStore, func() error { return st.StartFolder(st.Settings()) })
	lines, err := filepath.Glob(st.StatePath("tmp", storeTempPrefix+"*", storeTempLine))
	if err != nil || len(lines) != 1 {
		t.Fatalf("lines %v, %v", lines, err)
	}
	lostStoreMust(t, os.Rename(lines[0], lines[0]+"-away"), os.Mkdir(lines[0], 0o700))
	_, err = startUnnamedNext(t, st, false, true)
	if err == nil || !strings.Contains(err.Error(), filepath.Dir(lines[0])+" can't be read") || strings.Contains(err.Error(), "backup") {
		t.Errorf("%v, want the start to stop and name the temp folder", err)
	}
	lostStoreMust(t, os.Remove(lines[0]), os.Rename(lines[0]+"-away", lines[0]))
	if _, err := startUnnamedNext(t, st, false, true); err != nil {
		t.Errorf("once it can be read: %v", err)
	}
	firstWriteTmpEmpty(t, st)
}

// A write of the list that fails with the line on it already: the line is
// taken off again before the temp folder goes, so that the next write makes
// the store.
func TestPutInPlaceListWriteFailedAfterItsRename(t *testing.T) {
	st := finishTempsStore(t, true)
	failed := false
	set(t, &writeReposList, func(path, text string, mode fs.FileMode) error {
		err := atomicfile.WriteDurable(path, text, mode)
		if !failed {
			failed, err = true, errors.Join(err, errors.New("no list"))
		}
		return err
	})
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil || !strings.Contains(err.Error(), "no list") {
		t.Errorf("%v, want the list's error", err)
	}
	if m, listed := reposListOf(t, st)["plans"]; listed {
		t.Errorf("listed %+v, nothing in place", m)
	}
	firstWriteTmpEmpty(t, st)
	if _, err := firstWriteLand(t, st, "plans/q.md", "y\n"); err != nil {
		t.Errorf("the next write: %v", err)
	}
}

// A key listed since the last scan, its folder away: a first write is
// refused in the words of a space whose disk is gone, before it makes a
// repository.
func TestFirstWriteOfAListedKeySaysItsFolderIsGone(t *testing.T) {
	st := finishTempsStore(t, true)
	lostStoreMust(t, ListRepos(st.Cfg.Data, false, RepoMade{Key: "plans", How: repoByWrite, Sha: strings.Repeat("a", 40)}))
	st.Steps = func(step Step, _ Landing) error {
		if step != stepScanRead { // the scan that judges it
			t.Errorf("made up to %s", step)
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil || !strings.Contains(err.Error(), "mount it again") {
		t.Errorf("%v, want the lost space's words", err)
	}
}
