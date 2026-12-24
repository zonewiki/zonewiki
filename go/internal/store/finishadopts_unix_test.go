//go:build unix

package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// finishAdoptsStage: the temp folder of an adopt of key into st's wiki,
// cut off with its repository whole and its line beside it; on the list
// too where listed.
func finishAdoptsStage(t *testing.T, st *Store, key string, listed bool) (tmp string, m RepoMade) {
	t.Helper()
	made, m, err := st.storeMadeIn(storage.StoreKey(key), RepoByAdopt, Landing{})
	if err != nil {
		t.Fatal(err)
	}
	tmp = st.StatePath("tmp", adoptTempPrefix+strings.TrimPrefix(filepath.Base(made), storeTempPrefix))
	lostStoreMust(t, os.Rename(made, tmp))
	if listed {
		lostStoreMust(t, ListRepos(st.Cfg.Data, false, m))
	}
	return tmp, m
}

// finishAdoptsThere: whether path is there.
func finishAdoptsThere(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// The start beside a running adopt (its lock held) leaves its stages,
// listed or not, and says so; once the lock is free the next start takes
// the one not listed away and puts the listed one in place, a space again.
func TestFinishAdoptsOnlyWithItsLock(t *testing.T) {
	st := finishTempsStore(t, true)
	unlisted, _ := finishAdoptsStage(t, st, "plans", false)
	listed, m := finishAdoptsStage(t, st, "~/alice/journal", true)
	unlock, err := LockFileNow(AdoptLockPath(st.Cfg.Data))
	if err != nil {
		t.Fatal(err)
	}
	_, log := finishTempsNext(t, st)
	unlock()
	finishSays(t, "beside an adopt", log, "left ", unlisted, listed, "is running")
	for _, tmp := range []string{unlisted, listed} {
		if !finishAdoptsThere(t, filepath.Join(tmp, storeTempRepo)) || !finishAdoptsThere(t, filepath.Join(tmp, storeTempLine)) {
			t.Fatalf("the start touched %s of a running adopt", tmp)
		}
	}
	next, _ := finishTempsNext(t, st)
	firstWriteTmpEmpty(t, next)
	if keys := takeFolderKeys(next); slices.Contains(keys, "plans") || !slices.Contains(keys, "~/alice/journal") {
		t.Errorf("keys %v, want ~/alice/journal and not plans", keys)
	}
	if got := reposListOf(t, next); got["~/alice/journal"] != m || got["plans"] != (RepoMade{}) {
		t.Errorf("listed %+v, want %+v and no plans", got, m)
	}
	if finishAdoptsThere(t, filepath.Join(next.Cfg.Data, "plans")) {
		t.Error("an adopt that was never listed is in place")
	}
}

// An adopt that lists its key just before it is killed, and one whose
// stage comes only then: the start, which had looked before, judges both
// by what is there once it holds the locks, and puts them in place.
func TestFinishAdoptsReadsUnderTheLocks(t *testing.T) {
	st := finishTempsStore(t, true)
	_, m := finishAdoptsStage(t, st, "plans", false)
	h, err := st.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- st.finishTemps() }()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(time.Millisecond) {
		unlock, err := LockFileNow(AdoptLockPath(st.Cfg.Data))
		if errors.Is(err, ErrLockTaken) {
			break // the start holds it, and waits for the settings lock
		}
		if err == nil {
			unlock()
		}
		if err != nil || time.Now().After(deadline) {
			h.Unlock()
			t.Fatalf("the start never took adopt's lock: %v, %v", err, <-done)
		}
	}
	time.Sleep(20 * time.Millisecond) // a start that reads before it waits has read
	lostStoreMust(t, ListRepos(st.Cfg.Data, false, m))
	finishAdoptsStage(t, st, "~/alice/journal", true)
	h.Unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	firstWriteTmpEmpty(t, st)
	for _, key := range []string{"plans", "~/alice/journal"} {
		if !finishAdoptsThere(t, filepath.Join(keyDir(st.Cfg.Data, storage.StoreKey(key)), ".git")) {
			t.Errorf("%s is listed and not in place", key)
		}
	}
}

// Where adopt's lock can't be had (a folder at its file's place), whether
// one runs can't be told: the stage stays, said in the log, and the start
// goes on.
func TestFinishAdoptsLockThatCantBeHad(t *testing.T) {
	st := finishTempsStore(t, true)
	tmp, _ := finishAdoptsStage(t, st, "plans", true)
	lostStoreMust(t, os.Mkdir(AdoptLockPath(st.Cfg.Data), 0o700))
	_, log := finishTempsNext(t, st)
	finishSays(t, "no lock", log, "left "+tmp, "can't be told")
	if !finishAdoptsThere(t, filepath.Join(tmp, storeTempRepo)) {
		t.Error("the stage is gone")
	}
}

// An adopt's stage never stops the start: one that can't be renamed in
// has its line taken off and goes; where that fails too, or it can't be
// read, main/ missing or not, it is left and logged.
func TestFinishAdoptsNeverStopsTheStart(t *testing.T) {
	st := finishTempsStore(t, true)
	tmp, _ := finishAdoptsStage(t, st, "plans", true)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepListStore {
			finishTempsListAway(t, st)
			return errors.New("no rename")
		}
		return nil
	}
	finishSays(t, "its line stays", finishLogged(t, st), "left "+tmp)
	finishTempsListBack(t, st)
	line, main, away := filepath.Join(tmp, storeTempLine), filepath.Join(st.Cfg.Data, "main"), filepath.Join(t.TempDir(), "main")
	lostStoreMust(t, os.Rename(line, tmp+"-line"), os.Mkdir(line, 0o700), os.Rename(main, away))
	finishSays(t, "can't be read", finishLogged(t, st), "left "+tmp)
	if _, listed := reposListOf(t, st)["plans"]; !listed || !finishAdoptsThere(t, filepath.Join(tmp, storeTempRepo)) {
		t.Fatalf("listed %v, want its line and its stage kept", listed)
	}
	lostStoreMust(t, os.Remove(line), os.Rename(tmp+"-line", line), os.Rename(away, main))

	st.Steps = func(step Step, _ Landing) error {
		if step == stepListStore {
			return errors.New("no rename")
		}
		return nil
	}
	finishSays(t, "not renamed", finishLogged(t, st), "no rename", "run zonewiki space adopt again")
	firstWriteTmpEmpty(t, st)
	if m, listed := reposListOf(t, st)["plans"]; listed {
		t.Errorf("listed %+v after the failed rename", m)
	}
}

// FinishAdopts, which the command calls beside a running server, leaves
// the server's first writes, listed or not.
func TestFinishAdoptsLeavesFirstWrites(t *testing.T) {
	st := finishTempsStore(t, true)
	write := finishTempsCut(t, st, "plans", stepListStore)
	finishAdoptsStage(t, st, "~/alice/journal", true)
	lostStoreMust(t, st.FinishAdopts())
	if !finishAdoptsThere(t, filepath.Join(write, storeTempRepo)) || finishAdoptsThere(t, filepath.Join(st.Cfg.Data, "plans")) {
		t.Error("FinishAdopts touched a first write's temp folder")
	}
	if es, err := os.ReadDir(st.StatePath("tmp")); err != nil || len(es) != 1 {
		t.Errorf(".zone/tmp holds %v (%v), want the first write's folder alone", es, err)
	}
	if !finishAdoptsThere(t, filepath.Join(st.Cfg.Data, "~", "alice", "journal", ".git")) {
		t.Error("the listed adopt isn't in place")
	}
}

// A .zone/tmp that is a link: FinishAdopts takes nothing through it.
func TestFinishAdoptsThroughNoLink(t *testing.T) {
	st := finishTempsStore(t, true)
	tmp, _ := finishAdoptsStage(t, st, "plans", false)
	out := filepath.Join(t.TempDir(), "tmp")
	lostStoreMust(t, os.Rename(st.StatePath("tmp"), out), os.Symlink(out, st.StatePath("tmp")))
	if err := st.FinishAdopts(); err == nil {
		t.Error("a .zone/tmp that is a link: no error")
	}
	if !finishAdoptsThere(t, filepath.Join(out, filepath.Base(tmp), storeTempRepo)) {
		t.Error("a stage outside the wiki was removed")
	}
}

// TestAdoptTempIsPlacedOnce: what an adopt staged in its temp folder and
// marked ready lies at its key's place after Place, on the list by its own
// line, and nothing stays in .zone/tmp; a second one of the same key is
// refused and leaves the first as it is; one removed unplaced leaves nothing.
func TestAdoptTempIsPlacedOnce(t *testing.T) {
	st := finishTempsStore(t, true)
	stage := func() (*AdoptTemp, RepoMade) {
		t.Helper()
		tmp, err := st.NewAdoptTemp()
		lostStoreMust(t, err)
		if filepath.Dir(tmp.Repo()) != filepath.Dir(tmp.Skeleton()) || tmp.Repo() == tmp.Skeleton() {
			t.Fatalf("the repository at %s, the skeleton at %s: want two in one folder", tmp.Repo(), tmp.Skeleton())
		}
		made, m, err := st.storeMadeIn("dev", RepoByAdopt, Landing{})
		lostStoreMust(t, err)
		lostStoreMust(t, os.Rename(filepath.Join(made, storeTempRepo), tmp.Repo()))
		lostStoreMust(t, dropStoreTemp(made))
		lostStoreMust(t, tmp.Ready(m))
		return tmp, m
	}
	first, m := stage()
	lostStoreMust(t, first.Place(nil, m))
	firstWriteTmpEmpty(t, st)
	second, other := stage()
	other.Sha = strings.Repeat("ab", 20)
	if err := second.Place(nil, other); err == nil {
		t.Error("a second adopt was put in the first one's place")
	}
	third, _ := stage()
	lostStoreMust(t, third.Remove())
	firstWriteTmpEmpty(t, st)
	if got := reposListOf(t, st)["dev"]; got != m || !finishAdoptsThere(t, filepath.Join(st.Cfg.Data, "dev", ".git")) {
		t.Errorf("dev is listed as %+v, want %+v and its repository in place", got, m)
	}
}
