package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// spaceRenameJournal: alice's private space's key, which the tests'
// wiki lists (takeFolderStore) and holds no folder of.
const spaceRenameJournal storage.StoreKey = "~/alice/journal"

// spaceRenameWiki: a format-4 wiki whose dev is made by a first write
// (dev/p.md: listed, its first commit on the list), a last-change table
// for dev, and an intent moving dev to alice's journal; the intent.
func spaceRenameWiki(t *testing.T) (*Store, SpaceIntent) {
	t.Helper()
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "dev/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	lc := st.StatePath("last-change", "dev.json")
	if err := os.MkdirAll(filepath.Dir(lc), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lc, []byte(`{"root":"x","pages":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	si, err := st.WriteSpaceIntent(SpaceIntent{User: "alice", Old: "dev", New: spaceRenameJournal, Direction: SpacePrivate, File: json.RawMessage(`{"title":"Dev"}`)})
	if err != nil {
		t.Fatal(err)
	}
	return st, si
}

// spaceRenameAtNew: dev's folder, list line and last-change table are
// at the journal's key, as before at dev's (was: dev's line).
func spaceRenameAtNew(t *testing.T, st *Store, was RepoMade) {
	t.Helper()
	if _, err := os.Lstat(keyDir(st.Cfg.Data, "dev")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dev's folder: %v, want gone", err)
	}
	if _, err := os.Stat(filepath.Join(keyDir(st.Cfg.Data, spaceRenameJournal), ".git")); err != nil {
		t.Errorf("the journal's .git: %v", err)
	}
	list := reposListOf(t, st)
	if _, ok := list["dev"]; ok || list[string(spaceRenameJournal)] != (RepoMade{Key: string(spaceRenameJournal), How: was.How, Sha: was.Sha}) {
		t.Errorf("the list %v, want dev's line %v at the journal's key", list, was)
	}
	if _, err := os.Stat(st.StatePath("last-change", "~", "alice", "journal.json")); err != nil {
		t.Errorf("the journal's last-change table: %v", err)
	}
	if _, err := os.Lstat(st.StatePath("last-change", "dev.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dev's last-change table: %v, want gone", err)
	}
}

// A space's rename stopped after its intent, after the folder or after
// the list is finished by running it again (forward, never back), and a
// run after the end finds nothing left; handed over and swapped, the
// table has the journal with dev's history, not dev, though the spaces'
// files read as before (N9), and the journal takes a commit once the
// intent is past "renamed".
func TestSpaceRenameFinishedFromEachStop(t *testing.T) {
	for _, stop := range []Step{"", stepSpaceFolder, stepSpaceList} {
		t.Run(string(stop)+"-", func(t *testing.T) {
			st, si := spaceRenameWiki(t)
			was := reposListOf(t, st)["dev"]
			count := func(key string) string {
				return strings.TrimSpace(firstWriteGit(t, st, key, "rev-list", "--count", "HEAD"))
			}
			devHad := count("dev")
			if was.Sha == "" || was.How != repoByWrite {
				t.Fatalf("dev's line %+v", was)
			}
			if stop != "" {
				st.Steps = func(step Step, _ Landing) error {
					if step == stop {
						return errors.New("killed")
					}
					return nil
				}
				if err := st.RenameSpaceStore(si.ID); err == nil {
					t.Fatal("not stopped")
				}
				st.Steps = nil
			}
			for range 2 {
				if err := st.RenameSpaceStore(si.ID); err != nil {
					t.Fatal(err)
				}
			}
			spaceRenameAtNew(t, st, was)
			must(0, st.HandOverRepo("dev", spaceRenameJournal))
			st.ReloadMu.Lock()
			rest, err := st.SwapSpacesNow()
			st.ReloadMu.Unlock()
			rest()
			if err != nil {
				t.Fatal(err)
			}
			st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
			if keys := takeFolderKeys(st); slices.Contains(keys, "dev") || !slices.Contains(keys, spaceRenameJournal) {
				t.Errorf("keys %v, want the journal, not dev", keys)
			}
			spaceIntentStagedTo(t, st, si.ID, SpaceStageRenamed)
			if _, err := firstWriteLand(t, st, "~/alice/journal/q.md", "# q\n"); err != nil {
				t.Fatal(err)
			}
			if n, want := count(string(spaceRenameJournal)), fmt.Sprint(must(strconv.Atoi(devHad))+1); n != want {
				t.Errorf("the journal's history has %s commits, want dev's %s and the new", n, devHad)
			}
		})
	}
}

// Where the disk is in no state the rename knows (both folders there,
// neither, something else than a folder at the new key) or its intent
// is past its start, it refuses and moves nothing.
func TestSpaceRenameRefusesUnknownStates(t *testing.T) {
	for name, set := range map[string]func(t *testing.T, st *Store, si SpaceIntent){
		"both folders": func(t *testing.T, st *Store, _ SpaceIntent) {
			must(0, os.MkdirAll(keyDir(st.Cfg.Data, spaceRenameJournal), 0o700))
		},
		"neither": func(t *testing.T, st *Store, _ SpaceIntent) {
			must(0, os.Rename(keyDir(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")))
		},
		"a file at the new key": func(t *testing.T, st *Store, _ SpaceIntent) {
			must(0, os.MkdirAll(filepath.Dir(keyDir(st.Cfg.Data, spaceRenameJournal)), 0o700))
			must(0, os.WriteFile(keyDir(st.Cfg.Data, spaceRenameJournal), nil, 0o600))
		},
		"past its start": func(t *testing.T, st *Store, si SpaceIntent) {
			spaceIntentStagedTo(t, st, si.ID, SpaceStageRenamed)
		},
	} {
		t.Run(name, func(t *testing.T) {
			st, si := spaceRenameWiki(t)
			set(t, st, si)
			before := reposListOf(t, st)
			if err := st.RenameSpaceStore(si.ID); err == nil {
				t.Fatal("renamed")
			}
			if !maps.Equal(reposListOf(t, st), before) {
				t.Errorf("the list changed: %v", reposListOf(t, st))
			}
			if _, err := os.Stat(st.StatePath("last-change", "dev.json")); err != nil {
				t.Errorf("dev's last-change table: %v", err)
			}
		})
	}
}

// A folder or a last-change table that can't be looked at (an error
// other than not there: here a file where a folder of its path should
// be, as root reads past a folder's mode) is refused, never read as not
// there.
func TestSpaceRenameRefusesWhatCantBeLookedAt(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f")
	must(0, os.WriteFile(file, nil, 0o600))
	if there, err := folderThere(filepath.Join(file, "x")); err == nil {
		t.Errorf("a folder under a file: there %v, no error", there)
	}
	st, _ := spaceRenameWiki(t)
	lc := st.StatePath("last-change")
	must(0, os.Rename(lc, filepath.Join(t.TempDir(), "lc")))
	must(0, os.WriteFile(lc, nil, 0o600))
	if err := st.renameLastChange("dev", spaceRenameJournal); err == nil {
		t.Error("a last-change table under a file: nothing to do")
	}
}

// renameRepo carries old's line to new with its how and first commit,
// judged from the list: done where new alone is on it; refused where
// both are (new taken), where neither is and new's folder holds a .git,
// or where the list can't be read; nothing to carry where neither is
// and no .git is there.
func TestSpaceRenameRepo(t *testing.T) {
	data := t.TempDir()
	must(0, os.MkdirAll(StateDirIn(data), 0o700))
	line := func(key string) RepoMade { return RepoMade{Key: key, How: RepoByAdopt, Sha: "abc"} }
	must(0, ListRepos(data, true, line("dev"), line("main")))
	if err := renameRepo(data, "dev", "plans"); err != nil {
		t.Fatal(err)
	}
	list := must(readReposList(data))
	if _, ok := list["dev"]; ok || list["plans"] != line("plans") || list["main"] != line("main") {
		t.Errorf("the list %v", list)
	}
	if err := renameRepo(data, "dev", "plans"); err != nil {
		t.Errorf("run again: %v", err)
	}
	if err := renameRepo(data, "main", "plans"); err == nil {
		t.Error("carried onto a key taken")
	}
	if err := renameRepo(data, "ops", "~/alice/x"); err != nil {
		t.Errorf("neither listed, no .git: %v", err)
	}
	must(0, os.MkdirAll(filepath.Join(data, "~", "alice", "x", ".git"), 0o700))
	if err := renameRepo(data, "ops", "~/alice/x"); err == nil {
		t.Error("neither listed beside a .git: done")
	}
	if l := must(readReposList(data)); !maps.Equal(l, list) {
		t.Errorf("a refusal changed the list: %v", l)
	}
	must(0, os.WriteFile(reposListPath(data), []byte("dev\n"), 0o600))
	if err := renameRepo(data, "plans", "ops"); err == nil {
		t.Error("an unreadable list carried")
	}
}

// The hand-over takes dev's entry out of the table of repositories and
// gives the journal's, fresh, dev's notes of what isn't committed.
func TestSpaceRenameHandOverKeepsDrafts(t *testing.T) {
	st, si := spaceRenameWiki(t)
	p := filepath.Join(st.Cfg.Data, "dev", "p.md")
	must(0, os.WriteFile(p, []byte("# p, edited\n"), 0o600))
	st.NoteDraft(p, "carol")
	must(0, st.RenameSpaceStore(si.ID))
	must(0, st.HandOverRepo("dev", spaceRenameJournal))
	st.repos.Lock()
	_, devThere := st.repos.by["dev"]
	j := st.repos.by[spaceRenameJournal]
	st.repos.Unlock()
	if devThere || j == nil {
		t.Fatalf("dev's entry there %v, the journal's %v", devThere, j)
	}
	if d := j.drafts.All(keyDir(st.Cfg.Data, spaceRenameJournal)); len(d) != 1 || d["p.md"].Writer() != "carol" {
		t.Errorf("the journal's drafts %v, want p.md by carol", d)
	}
}

// The hand-over is refused, the table as it was, where an entry left
// at the journal's key from an earlier store there still packs.
func TestSpaceRenameHandOverRefusesAStalePack(t *testing.T) {
	st, si := spaceRenameWiki(t)
	must(0, st.RenameSpaceStore(si.ID))
	stale := &repo{st: st, key: spaceRenameJournal, packing: &packing{Running: true}}
	st.repos.Lock()
	dev := st.repos.by["dev"]
	st.repos.by[spaceRenameJournal] = stale
	st.repos.Unlock()
	if err := st.HandOverRepo("dev", spaceRenameJournal); err == nil {
		t.Error("handed over beside a pack still running")
	}
	st.repos.Lock()
	defer st.repos.Unlock()
	if st.repos.by["dev"] != dev || st.repos.by[spaceRenameJournal] != stale {
		t.Error("a refused hand-over changed the table")
	}
}

// SwapSpacesNow puts the change waiting for a request in flight in
// effect now, with the spaces' files, and the request's end changes
// nothing after.
func TestSpaceSwapNowTakesTheWaitingChange(t *testing.T) {
	st := firstWriteStore(t, true)
	st.BeginRequest()
	users := maps.Clone(st.Settings().Users)
	users["dave"] = &User{Name: "dave"}
	st.BetweenRequests(st.Settings().WithUsers(users))
	if st.Settings().Users["dave"] != nil {
		t.Fatal("in effect while a request runs")
	}
	st.ReloadMu.Lock()
	rest, err := st.SwapSpacesNow()
	st.ReloadMu.Unlock()
	rest()
	if err != nil {
		t.Fatal(err)
	}
	if st.Settings().Users["dave"] == nil || st.LatestSettings() != st.Settings() {
		t.Error("the waiting change isn't in effect")
	}
	if st.Settings().Spaces() == nil {
		t.Error("no spaces' files in effect")
	}
	now := st.Settings()
	st.EndRequest()
	if st.Settings() != now {
		t.Error("the request's end swapped again")
	}
}

// SwapSpacesNow returns the stores' read's error where the list of the
// repositories can't be read, and without settings in effect, where no
// registry judges them: the table isn't known to be at the move's new
// key.
func TestSpaceSwapNowSaysAFailedScan(t *testing.T) {
	for _, settings := range []bool{true, false} {
		st := firstWriteStore(t, true)
		if !settings {
			st.Current.Store(nil)
		}
		swap := func() error {
			st.ReloadMu.Lock()
			rest, err := st.SwapSpacesNow()
			st.ReloadMu.Unlock()
			rest()
			return err
		}
		if err := swap(); (err != nil) == settings {
			t.Errorf("settings %v, the list intact: %v (without settings no registry judges the stores)", settings, err)
		}
		must(0, os.WriteFile(reposListPath(st.Cfg.Data), []byte("dev\n"), 0o600))
		if err := swap(); err == nil {
			t.Errorf("settings %v: a scan that failed swapped as done", settings)
		}
	}
}

// The claim waits, holding no lock, while a pack runs, and refuses
// once it ran too long (each claim given 5 s before the test fails, not
// left to hang); where a pack began while the locks were taken,
// it lets them go and claims after; its release unmarks the pack and
// lets the locks go.
func TestSpacePackClaim(t *testing.T) {
	st, _, dev, _ := routedStore(t)
	dev.packing.Lock()
	dev.packing.Running = true
	dev.packing.Unlock()
	var takes, lets atomic.Int32
	take := func() (func(), error) {
		takes.Add(1)
		st.CommitMu.Lock()
		return func() { lets.Add(1); st.CommitMu.Unlock() }, nil
	}
	done := make(chan error)
	go func() {
		_, err := st.claimSpacePack("dev", 150*time.Millisecond, take)
		done <- err
	}()
	time.Sleep(50 * time.Millisecond)
	if !st.CommitMu.TryLock() {
		t.Error("CommitMu held while the pack runs")
	} else {
		st.CommitMu.Unlock()
	}
	select {
	case err := <-done:
		if err == nil || takes.Load() != 0 {
			t.Fatalf("claimed beside a running pack: %v, %d takes", err, takes.Load())
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("the claim beside a running pack didn't refuse once it ran too long (%d takes)", takes.Load())
	}
	dev.packing.Lock()
	dev.packing.Running = false
	dev.packing.Unlock()
	began := func() (func(), error) {
		let, err := take()
		if takes.Load() == 1 { // a pack begins while the locks are taken
			dev.packing.Lock()
			dev.packing.Running = true
			dev.packing.Unlock()
			time.AfterFunc(30*time.Millisecond, func() {
				dev.packing.Lock()
				dev.packing.Running = false
				dev.packing.Unlock()
			})
		}
		return let, err
	}
	type claimed struct {
		release func()
		err     error
	}
	got := make(chan claimed, 1)
	go func() {
		release, err := st.claimSpacePack("dev", time.Second, began)
		got <- claimed{release, err}
	}()
	var release func()
	var err error
	select {
	case c := <-got:
		release, err = c.release, c.err
	case <-time.After(5 * time.Second):
		t.Fatal("the claim didn't come back after the pack that began ended")
	}
	if err != nil || takes.Load() != 2 || lets.Load() != 1 || !dev.packRunning() {
		t.Fatalf("claim: %v, %d takes, %d lets, running %v", err, takes.Load(), lets.Load(), dev.packRunning())
	}
	release()
	if dev.packRunning() || lets.Load() != 2 || !st.CommitMu.TryLock() {
		t.Errorf("after the release: running %v, %d lets", dev.packRunning(), lets.Load())
	}
}

// SpaceRepoMoves: a listed repository in place, to a key no line names,
// can be carried; not where the new key's line is left on the list or a
// last-change table at it (each named), the old key's line is gone with
// its .git there, the folder holds no .git though git keeps a history (without one it needs
// none), or the list can't be read.
func TestSpaceRepoMoves(t *testing.T) {
	st, _ := spaceRenameWiki(t)
	if err := st.SpaceRepoMoves("dev", spaceRenameJournal); err != nil {
		t.Errorf("dev's repository in place: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(st.Cfg.Data, string(spaceRenameJournal), ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := st.SpaceRepoMoves(spaceRenameJournal, "dev"); err == nil {
		t.Error("the new key listed: moved")
	}
	table := filepath.Join(st.StatePath("last-change"), "~", "alice", "journal.json")
	if err := errors.Join(os.MkdirAll(filepath.Dir(table), 0o700), os.WriteFile(table, []byte("{}"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if err := st.SpaceRepoMoves("dev", spaceRenameJournal); err == nil || !strings.Contains(err.Error(), table) {
		t.Errorf("a last-change table at the new key: %v, want it named", err)
	}
	line := func(key string, on bool) {
		if err := editReposList(st.Cfg.Data, func(list map[string]RepoMade) (bool, error) {
			delete(list, key)
			if on {
				list[key] = RepoMade{Key: key, How: repoByWrite}
			}
			return true, nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	line(string(spaceRenameJournal), true)
	if err := st.SpaceRepoMoves("dev", spaceRenameJournal); err == nil || !strings.Contains(err.Error(), "off the list") || !strings.Contains(err.Error(), table) {
		t.Errorf("the new key listed, a table there: %v, want both named", err)
	}
	line(string(spaceRenameJournal), false)
	if err := os.Remove(table); err != nil {
		t.Fatal(err)
	}
	line("dev", false)
	if err := st.SpaceRepoMoves("dev", spaceRenameJournal); err == nil || !strings.Contains(err.Error(), "isn't on the list") {
		t.Errorf("dev's .git there, its line gone: %v, want refused", err)
	}
	line("dev", true)
	if err := os.Rename(filepath.Join(st.Cfg.Data, "dev", ".git"), filepath.Join(st.Cfg.Data, "dev", "git")); err != nil {
		t.Fatal(err)
	}
	if err := st.SpaceRepoMoves("dev", spaceRenameJournal); err == nil {
		t.Error("no .git in dev's folder: moved")
	}
	st.Cfg.Caps.History = false
	if err := st.SpaceRepoMoves("dev", spaceRenameJournal); err != nil {
		t.Errorf("without a history: %v", err)
	}
	if err := os.WriteFile(filepath.Join(st.StatePath(ReposListName)), []byte("not a line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.SpaceRepoMoves("dev", spaceRenameJournal); err == nil {
		t.Error("the list unreadable: moved")
	}
}
