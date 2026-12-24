package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// finishTempsStore: firstWriteStore's wiki as a start wants it, main/ made
// and on the list, git on where git.
func finishTempsStore(t *testing.T, git bool) *Store {
	t.Helper()
	st := firstWriteStore(t, git)
	main := filepath.Join(st.Cfg.Data, "main")
	if git {
		startFolderGitInit(t, main)
	} else if err := os.MkdirAll(main, 0o777); err != nil {
		t.Fatal(err)
	}
	reposListedIn(t, st.Cfg.Data, "main")
	return st
}

// finishTempsKilled: f of st killed at step: nothing after it runs, no
// cleanup either (a panic there, caught here), and what is on disk stays.
func finishTempsKilled(t *testing.T, st *Store, step Step, f func() error) {
	t.Helper()
	killed := errors.New("killed")
	st.Steps = func(at Step, _ Landing) error {
		if at == step {
			panic(killed)
		}
		return nil
	}
	defer func() {
		st.Steps = nil
		if got := recover(); got != killed {
			t.Fatalf("not killed at %s: %v", step, got)
		}
	}()
	err := f()
	t.Errorf("went past %s: %v", step, err)
}

// finishTempsCut: the first write of key's store killed at step; the temp
// folder it left.
func finishTempsCut(t *testing.T, st *Store, key string, step Step) string {
	t.Helper()
	finishTempsKilled(t, st, step, func() error {
		_, err := firstWriteLand(t, st, key+"/p.md", "x\n")
		return err
	})
	es, err := os.ReadDir(st.StatePath("tmp"))
	if err != nil || len(es) != 1 {
		t.Fatalf(".zone/tmp holds %v (%v), want one temp folder", es, err)
	}
	return filepath.Join(st.StatePath("tmp"), es[0].Name())
}

// finishTempsListAway: st's list out of the way, a folder in its place, so
// that no read or write of it goes through; finishTempsListBack mends it.
func finishTempsListAway(t *testing.T, st *Store) {
	t.Helper()
	list := reposListPath(st.Cfg.Data)
	if err := os.Rename(list, list+"-away"); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Mkdir(list, 0o700); err != nil {
		t.Fatal(err)
	}
}

func finishTempsListBack(t *testing.T, st *Store) {
	t.Helper()
	list := reposListPath(st.Cfg.Data)
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(list+"-away", list); err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
}

// finishTempsNext: the next start of st's wiki, by another process, its
// pages open, and what it logged.
func finishTempsNext(t *testing.T, st *Store) (*Store, string) {
	t.Helper()
	var next *Store
	log := finishStderr(t, func() {
		var err error
		if next, err = startUnnamedNext(t, st, false, true); err != nil {
			t.Fatalf("the next start: %v", err)
		}
	})
	next.OpenPages(rescanRules)
	return next, log
}

// A first write killed after each of its steps, for a made space and a
// private one, with git and without: the next start leaves no temp folder,
// and the store in place and listed or neither, so that the next write
// lands. Without git, one listed and not in place stays closed, its line
// kept: nothing tells it from an older space whose disk is away.
func TestFinishTempsEachStop(t *testing.T) {
	for _, c := range []struct {
		name          string
		step          Step
		noLine, there bool
	}{
		{"made, no line yet", stepMakeStore, true, false},
		{"its line written", stepMakeStore, false, false},
		{"listed", stepListStore, false, true},
		{"in place", stepSyncStore, false, true},
	} {
		for _, key := range []string{"plans", "~/alice/journal"} {
			for _, git := range []bool{true, false} {
				what := c.name + ", " + key
				if !git {
					what += ", without git"
				}
				t.Run(what, func(t *testing.T) {
					st := finishTempsStore(t, git)
					tmp := finishTempsCut(t, st, key, c.step)
					if c.noLine {
						if err := os.Remove(filepath.Join(tmp, storeTempLine)); err != nil {
							t.Fatal(err)
						}
					}
					closed := !git && c.step == stepListStore
					next, _ := finishTempsNext(t, st)
					firstWriteTmpEmpty(t, next)
					if m, listed := reposListOf(t, next)[key]; listed != c.there || (m.Sha != "") != (git && c.there) {
						t.Errorf("listed %v %+v, want %v", listed, m, c.there)
					}
					_, err := os.Lstat(keyDir(next.Cfg.Data, storage.StoreKey(key)))
					if there := err == nil; there != (c.there && !closed) {
						t.Errorf("in place %v, want %v", there, c.there && !closed)
					}
					if _, err := firstWriteLand(t, next, key+"/q.md", "y\n"); (err != nil) != closed {
						t.Errorf("the next write: %v, want refused %v", err, closed)
					}
				})
			}
		}
	}
}

// What came to the place after a stop between the listing and the rename
// is never opened by the line the stop left, nor renamed over: the line
// goes, and the scan judges the folder as any other, a .git as someone
// else's, in which no git of Zonewiki's lets anything run.
func TestFinishTempsForeignAtThePlace(t *testing.T) {
	for _, key := range []string{"plans", "~/alice/journal"} {
		st := finishTempsStore(t, true)
		finishTempsCut(t, st, key, stepListStore)
		mark := reposForeignRepo(t, st, key)
		next, log := finishTempsNext(t, st)
		firstWriteTmpEmpty(t, next)
		if m, listed := reposListOf(t, next)[key]; listed {
			t.Errorf("%s: a foreign repository's place stays listed: %+v", key, m)
		}
		if slices.Contains(takeFolderKeys(next), storage.StoreKey(key)) || !strings.Contains(log, "zonewiki space adopt THAT-FOLDER "+key) {
			t.Errorf("%s: keys %v, want it no key and how to adopt it said: %s", key, takeFolderKeys(next), log)
		}
		finishSays(t, key, log, "lacks the space's first commit", "couldn't be judged the space's own")
		if _, err := firstWriteLand(t, next, key+"/p.md", "x\n"); err == nil {
			t.Errorf("%s: a write landed in a foreign repository", key)
		}
		if _, err := os.Stat(mark); err == nil {
			t.Errorf("%s: the foreign repository's own programs ran", key)
		}
	}
}

// How a line that went is put back is said although the temp folder can't
// be removed: the next start finds no line to say it of.
func TestFinishTempsSaysHowTheLineGoesBack(t *testing.T) {
	st := finishTempsStore(t, true)
	tmp := finishTempsCut(t, st, "plans", stepListStore)
	reposForeignRepo(t, st, "plans")
	line := reposListOf(t, st)["plans"]
	if err := os.Chmod(tmp, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(tmp, 0o700) })
	_, log := finishTempsNext(t, st)
	finishSays(t, "plans", log, "left "+tmp, "put the line back", line.Sha)
}

// The same with a plain folder, its files kept; without git the line stays
// (finishListed), and the folder too.
func TestFinishTempsFolderAtThePlace(t *testing.T) {
	for _, key := range []string{"plans", "~/alice/journal"} {
		for _, git := range []bool{true, false} {
			st := finishTempsStore(t, git)
			finishTempsCut(t, st, key, stepListStore)
			mine := firstWriteFile(t, st, key+"/mine.md", "mine\n")
			next, _ := finishTempsNext(t, st)
			firstWriteTmpEmpty(t, next)
			if _, listed := reposListOf(t, next)[key]; listed != !git {
				t.Errorf("%s, git %v: listed %v", key, git, listed)
			}
			if b, err := os.ReadFile(mine); err != nil || string(b) != "mine\n" {
				t.Errorf("%s, git %v: the file there %q, %v", key, git, b, err)
			}
		}
	}
}

// The same for main/: someone's history there is refused and off the list,
// a folder of files waits for --init; without git the line stays, and
// main/ with what it holds.
func TestFinishTempsMainCameMeanwhile(t *testing.T) {
	for _, c := range []struct {
		git, foreign bool
		says         string
	}{{true, true, "isn't on .zone/repos"}, {true, false, "--init"}, {false, false, ""}} {
		st := initFolderStore(t)
		st.Cfg.Init, st.Cfg.Caps.History = false, c.git
		finishTempsKilled(t, st, stepListStore, func() error { return st.StartFolder(st.Settings()) })
		mine := firstWriteFile(t, st, "main/mine.md", "mine\n")
		if c.foreign {
			startFolderGitInit(t, filepath.Dir(mine))
		}
		_, err := startUnnamedNext(t, st, false, true)
		if (err == nil) != (c.says == "") || err != nil && !strings.Contains(err.Error(), c.says) {
			t.Errorf("git %v, foreign %v: %v; want it to say %q", c.git, c.foreign, err, c.says)
		}
		if _, listed := reposListOf(t, st)["main"]; listed == c.git {
			t.Errorf("git %v, foreign %v: main listed %v", c.git, c.foreign, listed)
		}
		if b, err := os.ReadFile(mine); err != nil || string(b) != "mine\n" {
			t.Errorf("git %v, foreign %v: the file there %q, %v", c.git, c.foreign, b, err)
		}
		firstWriteTmpEmpty(t, st)
	}
}

// The store's own repository at the place, its temp folder whole beside it
// (a copy of the wiki made between the two), keeps its line.
func TestFinishTempsOwnRepositoryKeepsItsLine(t *testing.T) {
	st := finishTempsStore(t, true)
	tmp := finishTempsCut(t, st, "plans", stepListStore)
	want := reposListOf(t, st)["plans"]
	if err := os.CopyFS(filepath.Join(st.Cfg.Data, "plans"), os.DirFS(filepath.Join(tmp, storeTempRepo))); err != nil {
		t.Fatal(err)
	}
	next, _ := finishTempsNext(t, st)
	firstWriteTmpEmpty(t, next)
	if got := reposListOf(t, next)["plans"]; got != want || got.Sha == "" {
		t.Errorf("listed %+v, want %+v kept", got, want)
	}
	if _, err := firstWriteLand(t, next, "plans/p.md", "x\n"); err != nil {
		t.Errorf("the next write: %v", err)
	}
}

// A temp folder whose line isn't the list's, by its first commit alone,
// never fills the place of the older space listed there whose disk is
// away, nor takes its line off.
func TestFinishTempsNeverFillsAnOlderSpace(t *testing.T) {
	for _, git := range []bool{true, false} {
		st := finishTempsStore(t, git)
		finishTempsCut(t, st, "plans", stepListStore)
		older := RepoMade{Key: "plans", How: repoByWrite, Sha: strings.Repeat("a", 40)}
		if !git { // nothing tells the two apart
			older.Sha = ""
		}
		if err := ListRepos(st.Cfg.Data, false, older); err != nil {
			t.Fatal(err)
		}
		next, _ := finishTempsNext(t, st)
		firstWriteTmpEmpty(t, next)
		if got := reposListOf(t, next)["plans"]; got != older {
			t.Errorf("git %v: listed %+v, want the older space's line %+v", git, got, older)
		}
		if _, err := os.Lstat(filepath.Join(next.Cfg.Data, "plans")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("git %v: an empty repository in the older space's place: %v", git, err)
		}
	}
}

// Beside the older space itself, without git, the line stays too: it is
// the space's own.
func TestFinishTempsKeepsAnOlderSpacesLine(t *testing.T) {
	st := finishTempsStore(t, false)
	finishTempsCut(t, st, "plans", stepListStore)
	firstWriteFile(t, st, "plans/old.md", "old\n")
	next, _ := finishTempsNext(t, st)
	if _, listed := reposListOf(t, next)["plans"]; !listed || !slices.Contains(takeFolderKeys(next), "plans") {
		t.Errorf("listed %v, keys %v; want the space kept", listed, takeFolderKeys(next))
	}
}

// Two makers of one key: the one that lists second is refused, the first's
// line and the empty place as they were, its own temp folder gone; taking
// a line off never takes another's.
func TestPutInPlaceRefusesAListedKey(t *testing.T) {
	st := finishTempsStore(t, true)
	first := RepoMade{Key: "plans", How: RepoByAdopt, Sha: strings.Repeat("b", 40)}
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore {
			return ListRepos(st.Cfg.Data, false, first)
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil || !strings.Contains(err.Error(), "is on .zone/repos already") {
		t.Errorf("%v, want refused as listed already", err)
	}
	if got := reposListOf(t, st)["plans"]; got != first {
		t.Errorf("listed %+v, want the first maker's %+v", got, first)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("plans put in place: %v", err)
	}
	firstWriteTmpEmpty(t, st)
	for _, other := range []RepoMade{{"plans", RepoByAdopt, strings.Repeat("c", 40)}, {"plans", repoByWrite, first.Sha}, {Key: "plans"}} {
		if err := unlistRepo(st.Cfg.Data, other); err != nil || reposListOf(t, st)["plans"] != first {
			t.Errorf("%+v taken off: %v, listed %+v; want the other's line kept", other, err, reposListOf(t, st)["plans"])
		}
	}
	if err := unlistRepo(st.Cfg.Data, first); err != nil || reposListOf(t, st)["plans"] != (RepoMade{}) {
		t.Errorf("its own line: %v, still listed", err)
	}
}

// A folder that comes to the place before the listing is never listed, not
// even for a moment.
func TestPutInPlaceListsNothingBesideAFolder(t *testing.T) {
	st := finishTempsStore(t, true)
	st.Steps = func(step Step, _ Landing) error {
		switch step {
		case stepMakeStore:
			reposForeignRepo(t, st, "plans")
		case stepListStore:
			t.Error("plans listed with a foreign repository at its place")
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil {
		t.Error("landed beside a foreign repository")
	}
}

// A rename that fails, in the first write or in the start that finishes a
// cut-off one, leaves no line and no temp folder, and the next write
// makes the store anew.
func TestFinishTempsFailedRenameLeavesNoLine(t *testing.T) {
	fails := func(step Step, _ Landing) error {
		if step == stepListStore {
			return errors.New("no rename")
		}
		return nil
	}
	for _, by := range []string{"write", "start"} {
		st := finishTempsStore(t, true)
		if by == "write" {
			st.Steps = fails
			if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil {
				t.Fatal("landed with its rename failed")
			}
		} else {
			finishTempsCut(t, st, "plans", stepListStore)
			st.Steps = fails
			if err := st.StartFolder(st.Settings()); err != nil {
				t.Fatalf("a space that can't be put in place stops the start: %v", err)
			}
		}
		st.Steps = nil
		if m, listed := reposListOf(t, st)["plans"]; listed {
			t.Errorf("%s: listed %+v after the failed rename", by, m)
		}
		firstWriteTmpEmpty(t, st)
		if _, err := firstWriteLand(t, st, "plans/q.md", "y\n"); err != nil {
			t.Errorf("%s: the next write: %v", by, err)
		}
	}
}

// Where the line can't be taken off either, the temp folder stays, for the
// next start to finish: in the first write, and in a start, which only
// main/'s stops.
func TestFinishTempsKeptWhileItsLineStays(t *testing.T) {
	for _, key := range []string{"plans", "main"} {
		st := initFolderStore(t)
		st.Cfg.Init = false
		cut := func() error { return st.StartFolder(st.Settings()) }
		if key != "main" {
			st = finishTempsStore(t, true)
			cut = func() error { _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); return err }
		}
		stuck := func(step Step, _ Landing) error {
			if step == stepListStore {
				finishTempsListAway(t, st)
				return errors.New("no rename")
			}
			return nil
		}
		for _, by := range []func() error{cut, st.finishTemps} {
			st.Steps = stuck
			err := by()
			st.Steps = nil
			finishTempsListBack(t, st)
			es, rerr := os.ReadDir(st.StatePath("tmp"))
			if rerr != nil || len(es) != 1 {
				t.Fatalf("%s: .zone/tmp holds %v (%v) after %v, want the temp folder kept", key, es, rerr, err)
			}
			if _, listed := reposListOf(t, st)[key]; !listed {
				t.Fatalf("%s: not listed", key)
			}
		}
		st.Steps = stuck
		if err := st.finishTemps(); (err != nil) != (key == "main") {
			t.Errorf("%s: the start's finish: %v; want only main/ to stop it", key, err)
		}
		st.Steps = nil
		finishTempsListBack(t, st)
		if err := st.finishTemps(); err != nil {
			t.Fatal(err)
		}
		firstWriteTmpEmpty(t, st)
		if there, err := history.HasGitDir(filepath.Join(st.Cfg.Data, key)); !there || err != nil {
			t.Errorf("%s: not put in place once it can be: %v", key, err)
		}
	}
}

// A scan between the listing and the rename finds the key gone; the write
// that made the store opens it again and lands, without git too, where no
// look at its repository would (repoBack).
func TestFirstWriteAfterAScanInTheWindow(t *testing.T) {
	for _, git := range []bool{true, false} {
		st := finishTempsStore(t, git)
		st.Steps = func(step Step, _ Landing) error {
			if step == stepListStore {
				st.rescanStores()
				if st.unopenableErr("plans") == nil {
					t.Errorf("git %v: plans open before it is in place", git)
				}
			}
			return nil
		}
		if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
			t.Errorf("git %v: %v", git, err)
		}
		if why := st.unopenableErr("plans"); why != nil {
			t.Errorf("git %v: plans still closed: %v", git, why)
		}
	}
}

// A temp folder that can't be read is left, said in the log, and the start
// goes on; once readable the next start finishes it.
func TestFinishTempsKeepsOneItCantRead(t *testing.T) {
	st := finishTempsStore(t, true)
	tmp := finishTempsCut(t, st, "plans", stepListStore)
	line := filepath.Join(tmp, storeTempLine)
	if err := errors.Join(os.Rename(line, tmp+"-line"), os.Mkdir(line, 0o700)); err != nil {
		t.Fatal(err)
	}
	if _, log := finishTempsNext(t, st); !strings.Contains(log, "left "+tmp) {
		t.Errorf("not said in the log: %s", log)
	}
	if _, err := os.Lstat(filepath.Join(tmp, storeTempRepo)); err != nil {
		t.Fatalf("the start took it away unread: %v", err)
	}
	if err := errors.Join(os.Remove(line), os.Rename(tmp+"-line", line)); err != nil {
		t.Fatal(err)
	}
	next, _ := finishTempsNext(t, st)
	firstWriteTmpEmpty(t, next)
	if !slices.Contains(takeFolderKeys(next), "plans") {
		t.Errorf("keys %v, want plans", takeFolderKeys(next))
	}
}

// A new wiki's first start stopped once main/ was in place, its temp folder
// one that can't be removed: left, said in the log, and the start goes on.
func TestFinishTempsMainInPlaceItsLeftoverStays(t *testing.T) {
	st := initFolderStore(t)
	st.Cfg.Init = false
	finishTempsKilled(t, st, stepSyncStore, func() error { return st.StartFolder(st.Settings()) })
	es, err := os.ReadDir(st.StatePath("tmp"))
	if err != nil || len(es) != 1 {
		t.Fatalf(".zone/tmp holds %v (%v), want one temp folder", es, err)
	}
	tmp := filepath.Join(st.StatePath("tmp"), es[0].Name())
	if err := os.Chmod(tmp, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(tmp, 0o700) })
	next, log := finishTempsNext(t, st)
	if !strings.Contains(log, "left "+tmp) || !strings.Contains(log, "can't be removed") {
		t.Errorf("not said in the log: %s", log)
	}
	if !slices.Contains(takeFolderKeys(next), "main") {
		t.Errorf("keys %v, want main", takeFolderKeys(next))
	}
	if err := os.Chmod(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	next, _ = finishTempsNext(t, st)
	firstWriteTmpEmpty(t, next)
}

// main/'s temp folder still whole, a copy of it at main/, and it can't be
// removed: the start stops, as a later one would put it in the place of a
// main/ that is away. Once it can be removed the start goes on.
func TestFinishTempsMainsWholeLeftoverStops(t *testing.T) {
	st := initFolderStore(t)
	st.Cfg.Init = false
	finishTempsKilled(t, st, stepListStore, func() error { return st.StartFolder(st.Settings()) })
	es, err := os.ReadDir(st.StatePath("tmp"))
	if err != nil || len(es) != 1 {
		t.Fatalf(".zone/tmp holds %v (%v), want one temp folder", es, err)
	}
	tmp := filepath.Join(st.StatePath("tmp"), es[0].Name())
	if err := os.CopyFS(filepath.Join(st.Cfg.Data, "main"), os.DirFS(filepath.Join(tmp, storeTempRepo))); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(tmp, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(tmp, 0o700) })
	if _, err := startUnnamedNext(t, st, false, true); err == nil || !strings.Contains(err.Error(), tmp) || !strings.Contains(err.Error(), "Nothing in it is needed") {
		t.Errorf("the start: %v, want it stopped, naming %s and that it may go", err, tmp)
	}
	if err := os.Chmod(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	next, _ := finishTempsNext(t, st)
	firstWriteTmpEmpty(t, next)
}

// A temp folder whose line is anything but one whole line of the list (an
// older Zonewiki's bare key, an empty file, two lines) was never listed:
// taken away, though the list names the key.
func TestFinishTempsNoLineOfTheList(t *testing.T) {
	for _, text := range []string{"plans", "", "\n", "plans\twrite", "two"} {
		st := finishTempsStore(t, true)
		tmp := finishTempsCut(t, st, "plans", stepListStore)
		if text == "two" {
			text = reposListOf(t, st)["plans"].line() + "dev\twrite\t\n"
		}
		if err := os.WriteFile(filepath.Join(tmp, storeTempLine), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := st.finishTemps(); err != nil {
			t.Fatal(err)
		}
		firstWriteTmpEmpty(t, st)
		if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%q: put in place: %v", text, err)
		}
	}
}

// With no first write's temp folder there, the start's finish reads no
// list (one that can't be read stops nothing there) and touches nothing
// else in .zone/tmp; with one, a list that can't be read is an error and
// the folder kept.
func TestFinishTempsReadsTheListOnlyForATemp(t *testing.T) {
	st := finishTempsStore(t, true)
	merge := st.StatePath("tmp", "merge-1")
	if err := os.MkdirAll(merge, 0o700); err != nil {
		t.Fatal(err)
	}
	finishTempsListAway(t, st)
	if err := st.finishTemps(); err != nil {
		t.Errorf("no temp folder, yet: %v", err)
	}
	tmp := st.StatePath("tmp", storeTempPrefix+"1")
	if err := os.Mkdir(tmp, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := st.finishTemps(); err == nil {
		t.Error("a temp folder judged by a list that can't be read")
	}
	for _, p := range []string{merge, tmp} {
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s: %v, want it kept", p, err)
		}
	}
}
