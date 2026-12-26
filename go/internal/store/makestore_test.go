package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// makerAll: what the settings of a makerStore list beside main.
var makerAll = []storage.StoreKey{"dev", "plans", "~/alice/home", "~/alice/journal", "~/carol/home"}

// makerStore: scannedStore with main's repository there and dirs made,
// none of the others.
func makerStore(t *testing.T, dirs ...string) *Store {
	t.Helper()
	return scannedStore(t, true, append([]string{"main/.git"}, dirs...)...)
}

// makerFile: the space name's file written with text, or removed ("").
func makerFile(t *testing.T, st *Store, name, text string) {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName(name)))
	err := os.Remove(p)
	if text != "" {
		err = os.WriteFile(p, []byte(text), 0o666)
	}
	if err != nil {
		t.Error(err)
	}
}

// makerTake: the spaces' files read again and in effect, as a request's
// look does it (TakeSpaces), its rest run.
func makerTake(st *Store) {
	st.ReloadMu.Lock()
	rest := st.PutInEffect(st.WithSpacesOf(st.Settings(), st.Settings()))
	st.ReloadMu.Unlock()
	rest()
}

// makerMade: the keys but main that are in st's table and can be opened,
// each checked to be whole: a folder with one commit, its line on the list
// naming it.
func makerMade(t *testing.T, st *Store) []storage.StoreKey {
	t.Helper()
	var made []storage.StoreKey
	list := reposListOf(t, st)
	for _, key := range takeFolderKeys(st) {
		if key == mainStore || st.unopenableErr(key) != nil {
			continue
		}
		made = append(made, key)
		if first := storeGit(t, st, string(key), "rev-list", "HEAD"); list[string(key)].Sha != first || first == "" {
			t.Errorf("%s: its commits %q, on the list %+v", key, first, list[string(key)])
		}
	}
	return made
}

// makerNothing: nothing but main is made: no key, no line, no folder at
// their places but there, no temp folder.
func makerNothing(t *testing.T, st *Store, there ...storage.StoreKey) {
	t.Helper()
	for _, key := range makerAll {
		if _, err := os.Lstat(keyDir(st.Cfg.Data, key)); !slices.Contains(there, key) && !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is there (%v)", key, err)
		}
	}
	tmpEmpty(t, st)
}

// The server makes what the settings list and the table lacks, closed and
// archived spaces too, and what a later change brings before that change's
// look returns. A process that isn't told to keep them made (a command)
// makes none, whatever takes effect.
func TestAServerMakesEachSpacesRepository(t *testing.T) {
	t.Parallel()
	st := makerStore(t)
	makerFile(t, st, "dev", "title = Dev\nended = yes\n")
	makerFile(t, st, "plans", "title = Plans\narchived = yes\n")
	makerTake(st)
	st.MakeStores()
	st.MakeStore("plans")
	makerNothing(t, st)

	st.KeepStoresMade()
	if made := makerMade(t, st); !slices.Equal(made, makerAll) {
		t.Errorf("made %q, want %q", made, makerAll)
	}
	makerFile(t, st, "ops", "title = Ops\n")
	makerTake(st)
	if made := makerMade(t, st); !slices.Contains(made, "ops") {
		t.Errorf("a space come later: made %q", made)
	}
	tmpEmpty(t, st)
}

// What tombstones, files that can't be read and open deletions name is
// never made, by a round or by itself; the others are.
func TestASpaceGoneOrUnreadIsNotMade(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		text string
		do   func(t *testing.T, st *Store)
	}{
		"deleted for good":        {text: "ended = erased\n"},
		"moved to a private one":  {text: "ended = private\n"},
		"a file that can't be it": {text: "ended = erased\nwhat is this\n"},
		"an empty file":           {text: "\n"},
		"an open deletion": {text: "title = Plans\nended = yes\n", do: func(t *testing.T, st *Store) {
			if _, err := st.WriteSpaceIntent(spaceEraseOf("plans")); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			st := makerStore(t)
			makerFile(t, st, "plans", c.text)
			if c.do != nil {
				c.do(t, st)
			}
			makerTake(st)
			if ok, err := storeToMake(st.Settings(), "plans"); ok || err != nil {
				t.Errorf("plans is to be made: %v, %v", ok, err)
			}
			st.KeepStoresMade()
			st.MakeStore("plans")
			if made := makerMade(t, st); slices.Contains(made, "plans") || len(made) != len(makerAll)-1 {
				t.Errorf("made %q, want all but plans", made)
			}
			if _, err := os.Lstat(keyDir(st.Cfg.Data, "plans")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("plans is there: %v", err)
			}
		})
	}
}

// A deletion written while the settings in effect don't know of it yet is
// asked from the disk: nothing is made at its key.
func TestAnOpenDeletionNotInEffectIsAsked(t *testing.T) {
	t.Parallel()
	st := makerStore(t)
	if _, err := st.WriteSpaceIntent(spaceEraseOf("plans")); err != nil {
		t.Fatal(err)
	}
	if ok, err := storeToMake(st.Settings(), "plans"); !ok || err != nil {
		t.Fatalf("the settings know of the deletion already: %v, %v", ok, err)
	}
	st.KeepStoresMade()
	if made := makerMade(t, st); slices.Contains(made, "plans") || len(made) != len(makerAll)-1 {
		t.Errorf("made %q, want all but plans", made)
	}
}

// Where the list of the repositories, the spaces' files or the open
// deletions can't be told, or the list lacks even main's line, nothing is
// made; once mended the next change makes all.
func TestWhatCantBeToldIsNeverMakeIt(t *testing.T) {
	for name, c := range map[string]struct {
		broken func(st *Store) string // the file to put a folder at, or what is wrong
		text   string
	}{
		"the list":      {broken: func(st *Store) string { return reposListPath(st.Cfg.Data) }, text: "no line of the list\n"},
		"the list lost": {broken: func(st *Store) string { return reposListPath(st.Cfg.Data) }},
		"a deletion": {broken: func(st *Store) string {
			return filepath.Join(st.StatePath(sequencesFolder), "0123456789abcdef", "intent.json")
		}, text: "{"},
	} {
		t.Run(name, func(t *testing.T) {
			st := makerStore(t)
			at := c.broken(st)
			was, _ := os.ReadFile(at)
			lostStoreMust(t, os.MkdirAll(filepath.Dir(at), 0o777), os.RemoveAll(at))
			if c.text != "" {
				lostStoreMust(t, os.WriteFile(at, []byte(c.text), 0o666))
			}
			log := finishStderr(t, func() { st.KeepStoresMade(); st.MakeStore("plans") })
			makerNothing(t, st)
			if made := makerMadeKeys(st); len(made) > 0 || !strings.Contains(log, "isn't made") {
				t.Errorf("made %q, log %s", made, log)
			}
			if was == nil {
				lostStoreMust(t, os.RemoveAll(filepath.Dir(at)))
			} else {
				lostStoreMust(t, os.WriteFile(at, was, 0o666))
			}
			makerTake(st)
			if made := makerMade(t, st); !slices.Equal(made, makerAll) {
				t.Errorf("mended: made %q", made)
			}
		})
	}
	t.Run("the spaces' files", func(t *testing.T) {
		st := makerStore(t)
		dir := st.StatePath(people.SpaceFilesDir)
		lostStoreMust(t, os.Rename(dir, dir+".off"), os.WriteFile(dir, nil, 0o666))
		makerTake(st)
		st.KeepStoresMade()
		st.MakeStore("~/alice/home")
		makerNothing(t, st)
	})
}

// makerMadeKeys: the keys but main in st's table.
func makerMadeKeys(st *Store) []storage.StoreKey {
	return slices.DeleteFunc(slices.Clone(takeFolderKeys(st)), func(k storage.StoreKey) bool { return k == mainStore })
}

// Something at a space's place is never made over, and isn't tried again
// at each change: another's repository, a file, a link, and a link on the
// way. The others are made.
func TestNothingIsMadeOverWhatIsThere(t *testing.T) {
	for name, put := range map[string]func(t *testing.T, st *Store, dir string){
		"another's repository": func(t *testing.T, _ *Store, dir string) {
			if _, err := MakeSpaceRepo(dir, "other", time.Now().Unix(), makeRepoRun(dir)); err != nil {
				t.Fatal(err)
			}
		},
		"a file": func(t *testing.T, _ *Store, dir string) { lostStoreMust(t, os.WriteFile(dir, []byte("mine\n"), 0o666)) },
		"a link": func(t *testing.T, _ *Store, dir string) { lostStoreMust(t, os.Symlink(t.TempDir(), dir)) },
	} {
		t.Run(name, func(t *testing.T) {
			st := makerStore(t)
			dir := keyDir(st.Cfg.Data, "plans")
			put(t, st, dir)
			before := makerTree(t, dir)
			made := map[string]int{}
			var mu sync.Mutex
			st.Steps = func(step Step, _ Landing) error {
				if step == stepMakeStore {
					mu.Lock()
					made["temp"]++
					mu.Unlock()
				}
				return nil
			}
			st.KeepStoresMade()
			for range 3 {
				if log := finishStderr(t, st.MakeStores); log != "" {
					t.Errorf("tried again: %s", log)
				}
			}
			st.MakeStore("plans")
			if got := makerMade(t, st); slices.Contains(got, "plans") || len(got) != len(makerAll)-1 || made["temp"] != len(got) {
				t.Errorf("made %q in %d temp folders, want all but plans, each once", got, made["temp"])
			}
			if after := makerTree(t, dir); after != before {
				t.Errorf("what was there changed: %s\nbefore: %s", after, before)
			}
			if _, listed := reposListOf(t, st)["plans"]; listed {
				t.Error("plans is on the list of the repositories Zonewiki made")
			}
			tmpEmpty(t, st)
		})
	}
}

// makerTree: what is at dir, each entry's name, mode and size.
func makerTree(t *testing.T, dir string) string {
	t.Helper()
	var out strings.Builder
	err := filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := os.Lstat(p)
		if err == nil {
			fmt.Fprintf(&out, "%s %s %d %s\n", p, fi.Mode(), fi.Size(), fi.ModTime())
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// Rounds and single makes at once make each repository once.
func TestManyMakersMakeOne(t *testing.T) {
	t.Parallel()
	st := makerStore(t)
	st.makes.Store(true)
	var temps atomic.Int64
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore {
			temps.Add(1)
		}
		return nil
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(st.MakeStores)
		wg.Go(func() {
			st.MakeStore("plans")
			if !slices.Contains(takeFolderKeys(st), "plans") {
				t.Error("MakeStore returned before plans was made")
			}
		})
	}
	wg.Wait()
	if made := makerMade(t, st); !slices.Equal(made, makerAll) || int(temps.Load()) != len(makerAll) {
		t.Errorf("made %q in %d temp folders", made, temps.Load())
	}
}

// Scans that run beside a round of twenty never give up, and end with the
// table whole.
func TestScansBesideARoundDontGiveUp(t *testing.T) {
	t.Parallel()
	st := makerStore(t)
	for i := range 20 {
		makerFile(t, st, fmt.Sprintf("s%02d", i), "title = S\n")
	}
	makerTake(st)
	st.makes.Store(true)
	done := make(chan bool)
	go func() { defer close(done); st.MakeStores() }()
	for running := true; running; {
		select {
		case <-done:
			running = false
		default:
		}
		if _, err := st.scanStores(); err != nil {
			t.Errorf("a scan: %v", err)
		}
	}
	if made := makerMade(t, st); len(made) != len(makerAll)+20 {
		t.Errorf("made %d: %q", len(made), made)
	}
}

// A scan asked for while a store is on the list and not in place yet, or
// in place and not in the table, waits for the table: it says neither that
// the store is gone nor that it found one, with git and without. Where the
// rename fails, the scan leaves no key that can't be opened, and the next
// round makes the store.
func TestAScanBesideAMakingSaysNeitherGoneNorFound(t *testing.T) {
	for _, c := range []struct {
		at    Step
		git   bool
		fails bool
	}{
		{stepListStore, true, false}, {stepListStore, false, false}, {stepSyncStore, true, false},
		{stepListStore, true, true}, {stepListStore, false, true},
	} {
		t.Run(fmt.Sprintf("%s git %v fails %v", c.at, c.git, c.fails), func(t *testing.T) {
			st := finishTempsStore(t, c.git)
			st.makes.Store(true)
			scanned := make(chan error, 1)
			st.Steps = func(step Step, _ Landing) error {
				if step != c.at {
					return nil
				}
				done := make(chan bool)
				go func() {
					defer close(done)
					_, err := st.scanStores()
					scanned <- err
				}()
				select {
				case <-done:
				case <-time.After(100 * time.Millisecond):
				}
				if c.fails {
					return errors.New("no rename")
				}
				return nil
			}
			log := finishStderr(t, func() {
				st.MakeStore("plans")
				if err := <-scanned; err != nil {
					t.Errorf("the scan: %v", err)
				}
			})
			st.Steps = nil
			if strings.Contains(log, "empty or gone") || strings.Contains(log, "found a git repository in "+keyDir(st.Cfg.Data, "plans")) {
				t.Errorf("the scan says of a store being made:\n%s", log)
			}
			if c.fails {
				if slices.Contains(takeFolderKeys(st), "plans") {
					t.Errorf("plans is a key after its rename failed: %v", st.unopenableErr("plans"))
				}
				st.MakeStores()
			}
			if why := st.unopenableErr("plans"); why != nil || !slices.Contains(takeFolderKeys(st), "plans") {
				t.Errorf("plans isn't open in the table %q: %v", takeFolderKeys(st), why)
			}
		})
	}
}

// A home that can't be made at any round, the first in order, holds no
// other back: all of them are there after one round, which tries it once;
// a round after it can be made makes it.
func TestAHomeThatFailsHoldsNoOtherBack(t *testing.T) {
	st := makerStore(t)
	withUsers(t, st, "alice") // one user, no made space: the home comes first (storesToMake)
	makerFile(t, st, "dev", "")
	makerFile(t, st, "plans", "")
	for i := range 20 {
		makerFile(t, st, fmt.Sprintf("~alice/s%02d", i), "title = S\n")
	}
	makerTake(st)
	if keys := storesToMake(st.Settings()); len(keys) != 22 || keys[0] != "~/alice/home" {
		t.Fatalf("to be made: %q, want 22, the home first", keys)
	}
	write := writeReposList
	var tries atomic.Int64
	var full atomic.Bool
	full.Store(true)
	setAlone(t, &writeReposList, func(path, text string, mode fs.FileMode) error {
		if full.Load() && strings.Contains(text, "~/alice/home\t") {
			tries.Add(1)
			return errors.New("no home")
		}
		return write(path, text, mode)
	})
	log := finishStderr(t, st.KeepStoresMade)
	if made := makerMade(t, st); len(made) != 21 || slices.Contains(made, "~/alice/home") {
		t.Errorf("made %d in one round: %q, want 21, all but the home", len(made), made)
	}
	if n := tries.Load(); n != 1 || strings.Count(log, "isn't made") != 1 || !strings.Contains(log, "no home") {
		t.Errorf("tried the home %d times, log %s", n, log)
	}
	full.Store(false)
	st.MakeStores()
	if made := makerMade(t, st); len(made) != 22 {
		t.Errorf("made %q once the home can be", made)
	}
	tmpEmpty(t, st)
}

// makerMany: a makerStore with n more spaces, in effect, none made.
func makerMany(t *testing.T, n int) *Store {
	t.Helper()
	st := makerStore(t)
	for i := range n {
		makerFile(t, st, fmt.Sprintf("s%03d", i), "title = S\n")
	}
	makerTake(st)
	return st
}

// A round in which nothing can be made ends after makeFailures (each of the
// others side by side may fail once more), one line of the log saying how
// many it left; the next one makes all once they can be. Failures with a
// store made between them, more than makeFailures in all, end none.
func TestARoundThatMakesNothingEnds(t *testing.T) {
	st := makerMany(t, 30)
	var tries atomic.Int64
	fails := func(int64) bool { return true }
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore && fails(tries.Add(1)) {
			return errors.New("no disk")
		}
		return nil
	}
	log := finishStderr(t, st.KeepStoresMade)
	n, all := int(tries.Load()), len(makerAll)+30
	if n < makeFailures || n >= makeFailures+makeSideBySide || strings.Count(log, "no disk") != n {
		t.Errorf("tried %d, want %d or up to %d more; log %s", n, makeFailures, makeSideBySide-1, log)
	}
	if !strings.Contains(log, fmt.Sprintf("so %d more aren't tried now", all-n)) || strings.Count(log, "aren't tried now") != 1 {
		t.Errorf("tried %d of %d, log %s", n, all, log)
	}
	tries.Store(0)
	fails = func(try int64) bool { return try%2 == 0 }
	log = finishStderr(t, st.MakeStores)
	if n := strings.Count(log, "no disk"); int(tries.Load()) != all || n != all/2 || strings.Contains(log, "aren't tried now") {
		t.Errorf("every other one fails: tried %d of %d, %d failed; log %s", tries.Load(), all, n, log)
	}
	st.Steps = nil
	st.MakeStores()
	if keys := makerMadeKeys(st); len(keys) != all {
		t.Errorf("made %d of %d in the end", len(keys), all)
	}
}

// A change of the settings file, which wants their lock alone, has its turn
// while a round goes on: the holds of the stores placed don't overlap.
func TestAChangeOfTheSettingsHasItsTurnInARound(t *testing.T) {
	st := makerMany(t, 120)
	placing := make(chan bool)
	var once sync.Once
	var placed atomic.Int64
	st.Steps = func(step Step, _ Landing) error {
		if step == stepListStore { // under the settings lock
			once.Do(func() { close(placing) })
			placed.Add(1)
			time.Sleep(2 * time.Millisecond) // the other makers have theirs ready meanwhile
		}
		return nil
	}
	round := make(chan bool)
	go func() { defer close(round); st.KeepStoresMade() }()
	<-placing
	h, err := st.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	at := placed.Load()
	h.Unlock()
	<-round
	if all := int64(len(makerAll) + 120); at >= all || placed.Load() != all {
		t.Errorf("the settings lock had after %d of %d stores placed", at, placed.Load())
	}
}

// Nobody waits for the round of others: while one round is held, a second
// change's makes the space it brings and returns, and who asks for one key
// has that one.
func TestAChangeDoesntWaitForAnothersRound(t *testing.T) {
	st := makerStore(t)
	st.makes.Store(true)
	held, free := make(chan bool, len(makerAll)), make(chan bool)
	var first atomic.Bool
	first.Store(true)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore && first.Load() {
			held <- true
			<-free
		}
		return nil
	}
	round := make(chan bool)
	go func() { defer close(round); st.MakeStores() }()
	for range makeSideBySide {
		<-held
	}
	first.Store(false)
	makerFile(t, st, "ops", "title = Ops\n")
	other := make(chan bool)
	go func() {
		defer close(other)
		makerTake(st)
		st.MakeStore("ops")
	}()
	select {
	case <-other:
		if keys := makerMadeKeys(st); !slices.Equal(keys, []storage.StoreKey{"ops"}) {
			t.Errorf("made beside the round: %q, want ops alone", keys)
		}
	case <-time.After(20 * time.Second):
		t.Error("a change waits for the round of others")
	}
	close(free)
	<-round
	<-other
	if made := makerMade(t, st); len(made) != len(makerAll)+1 {
		t.Errorf("made %q", made)
	}
}

// makerErase: plans deleted for good as eraseHeld does it, under the
// settings lock held alone: the intent, the store's steps, its file a
// tombstone, in effect.
func makerErase(t *testing.T, st *Store) {
	h, err := st.LockSettings()
	if err != nil {
		t.Error(err)
		return
	}
	defer h.Unlock()
	st.ReloadMu.Lock()
	defer st.ReloadMu.Unlock()
	si, err := st.WriteSpaceIntent(spaceEraseOf("plans"))
	if err != nil {
		t.Errorf("the deletion's intent: %v", err)
		return
	}
	st.SwapGoingNow()
	if err := errors.Join(st.EraseSpaceStore(si.ID), st.DropSpaceRepo(si.ID)); err != nil {
		t.Errorf("the deletion: %v", err)
	}
	makerFile(t, st, "plans", "ended = erased\n")
	if err := errors.Join(st.SwapSpacesNow(), st.StageSpaceIntent(si.ID, SpaceStageGone),
		st.StageSpaceIntent(si.ID, SpaceStageClean), st.EraseSpaceBytes(si.ID), st.RemoveSpaceIntent(si.ID)); err != nil {
		t.Errorf("the deletion's end: %v", err)
	}
	st.SwapGoingNow()
}

// makerGone: plans is deleted for good and nothing of it came back.
func makerGone(t *testing.T, st *Store) {
	t.Helper()
	if slices.Contains(takeFolderKeys(st), "plans") {
		t.Error("plans is a key")
	}
	if _, err := os.Lstat(keyDir(st.Cfg.Data, "plans")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("plans is there: %v", err)
	}
	if _, listed := reposListOf(t, st)["plans"]; listed {
		t.Error("plans is on the list")
	}
	tmpEmpty(t, st)
}

// A space deleted for good while its repository is being made, after the
// round took it on and before it is placed, stays gone; the round goes on
// with the others.
func TestASpaceErasedBeforeItIsPlacedStaysGone(t *testing.T) {
	t.Parallel()
	st := makerStore(t)
	var once sync.Once
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore {
			once.Do(func() { makerErase(t, st) })
		}
		return nil
	}
	st.KeepStoresMade()
	st.MakeStore("plans")
	makerGone(t, st)
	if got := makerMade(t, st); len(got) != len(makerAll)-1 {
		t.Errorf("made %q, want all but plans", got)
	}
}

// A deletion for good that comes once the repository is placed waits until
// its key is in the table (one hold of the settings lock from the last
// question to the table), so it takes the store along.
func TestADeletionWaitsUntilAPlacedStoreIsInTheTable(t *testing.T) {
	st := makerStore(t)
	erased := make(chan bool)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepSyncStore {
			st.Steps = nil
			go func() {
				defer close(erased)
				h, err := st.LockSettings()
				if err != nil {
					t.Error(err)
					return
				}
				in := slices.Contains(takeFolderKeys(st), "plans")
				h.Unlock()
				if !in {
					t.Error("the settings lock is had between the placing and the table")
				}
				makerErase(t, st)
			}()
			select {
			case <-erased:
				t.Error("the deletion didn't wait")
			case <-time.After(300 * time.Millisecond):
			}
		}
		return nil
	}
	st.makes.Store(true)
	st.MakeStore("plans")
	<-erased
	makerGone(t, st)
	st.MakeStores()
	makerGone(t, st)
}

// A store whose making fails or is cut off at any step is whole after the
// next start; the round it was in tries each once.
func TestAMakingCutOffIsWholeAfterTheNextStart(t *testing.T) {
	for _, at := range []Step{stepMakeStore, stepListStore, stepSyncStore} {
		t.Run(string(at), func(t *testing.T) {
			st := makerStore(t)
			var tries atomic.Int64
			st.Steps = func(step Step, _ Landing) error {
				if step == at {
					tries.Add(1)
					return errors.New("no disk")
				}
				return nil
			}
			log := finishStderr(t, st.KeepStoresMade)
			if n := tries.Load(); int(n) != len(makerAll) || strings.Count(log, "no disk") != len(makerAll) {
				t.Errorf("tried %d, want each of %d once, log %s", n, len(makerAll), log)
			}
			if keys := makerMadeKeys(st); len(keys) > 0 {
				t.Errorf("cut off, and in the table: %q", keys)
			}
			st.Steps = nil
			lostStoreMust(t, st.finishTemps()) // the start's, before it reads the stores
			st = storeLostRestart(t, st)
			st.KeepStoresMade()
			if made := makerMade(t, st); !slices.Equal(made, makerAll) {
				t.Errorf("made %q", made)
			}
			tmpEmpty(t, st)
		})
	}
}

// A store lost while Zonewiki runs isn't made anew by the maker: it is a
// key that can't be opened, by a round or by itself.
func TestAStoreLostIsNotMadeAnewByTheMaker(t *testing.T) {
	t.Parallel()
	st := makerStore(t)
	st.KeepStoresMade()
	away := filepath.Join(t.TempDir(), "plans")
	lostStoreMust(t, os.Rename(keyDir(st.Cfg.Data, "plans"), away))
	makerTake(st)
	st.MakeStore("plans")
	if err := st.unopenableErr("plans"); err == nil || !strings.Contains(err.Error(), "the next start then makes it an empty one") {
		t.Errorf("plans lost: %v", err)
	}
	if there, err := history.HasGitDir(keyDir(st.Cfg.Data, "plans")); there || err != nil {
		t.Errorf("plans has a repository again (%v)", err)
	}
}

// HomesMade is called once after a round, or a single making, that brought a
// user's home, and for no other: not at the start, which does what follows
// itself, for a space, for a home that is there, nor by a command. None of
// the maker's locks is held then: another round takes on the same homes.
func TestHomesMadeFollowsAMadeHome(t *testing.T) {
	st := makerStore(t)
	called := 0
	st.HomesMade = func() {
		called++
		for name, mu := range map[string]*sync.Mutex{"scanMu": &st.scanMu, "placing": &st.placing, "ReloadMu": &st.ReloadMu, "CommitMu": &st.CommitMu, "making": &st.repoOf("~/carol/home").making} {
			if !mu.TryLock() {
				t.Errorf("%s is held", name)
				continue
			}
			mu.Unlock()
		}
		st.round.Lock()
		defer st.round.Unlock()
		if len(st.round.keys) > 0 {
			t.Errorf("the round still notes %v", st.round.keys)
		}
	}
	says := func(what string, want int, do func()) {
		t.Helper()
		called = 0
		if do(); called != want {
			t.Errorf("%s: called %d times, want %d", what, called, want)
		}
	}
	gone := func(keys ...string) {
		t.Helper()
		for _, key := range keys {
			if err := os.RemoveAll(keyDir(st.Cfg.Data, storage.StoreKey(key))); err != nil {
				t.Fatal(err)
			}
			makerUnlisted(t, st, key)
		}
		if _, err := st.scanStores(); err != nil {
			t.Fatal(err)
		}
	}
	says("a command", 0, func() { st.MakeStores(); st.MakeStore("~/carol/home") })
	says("the start", 0, st.KeepStoresMade)
	says("nothing to make", 0, func() { st.MakeStores(); st.MakeStore("~/carol/home") })
	gone("plans", "~/alice/journal")
	says("a space and a private one", 0, func() { st.MakeStore("plans"); st.MakeStores() })
	gone("~/alice/home", "~/carol/home", "plans")
	says("a round of two homes", 1, st.MakeStores)
	gone("~/alice/home", "~/carol/home")
	var made atomic.Bool
	st.Steps = func(at Step, _ Landing) error {
		if at == stepMakeStore && !made.CompareAndSwap(false, true) {
			return errors.New("full")
		}
		return nil
	}
	says("a round that made one home and failed at the other", 1, func() { finishStderr(t, st.MakeStores) })
	st.Steps = nil
	st.MakeStores()
	gone("~/carol/home")
	says("a home alone", 1, func() { st.MakeStore("~/carol/home") })
	gone("~/carol/home")
	st.Steps = func(at Step, _ Landing) error {
		if at == stepMakeStore {
			return errors.New("full")
		}
		return nil
	}
	says("a home that can't be made", 0, func() { finishStderr(t, func() { st.MakeStores(); st.MakeStore("~/carol/home") }) })
}

// makerUnlisted: key's line off the list of the repositories made.
func makerUnlisted(t *testing.T, st *Store, key string) {
	t.Helper()
	list := st.StatePath(ReposListName)
	b, err := os.ReadFile(list)
	if err != nil {
		t.Fatal(err)
	}
	lines := slices.DeleteFunc(strings.SplitAfter(string(b), "\n"), func(l string) bool { return strings.HasPrefix(l, key+"\t") })
	if err := os.WriteFile(list, []byte(strings.Join(lines, "")), 0o600); err != nil {
		t.Fatal(err)
	}
}
