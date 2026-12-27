package store

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// A space removed while a first write to another space makes its store: the
// made store waits for the scan the removal asks for before it is on the
// list (placeMade), so the scan reads once and gives up nothing: the
// removed space's key goes, the made one comes.
func TestAStoreMadeWaitsForAScan(t *testing.T) {
	st := scannedStore(t, true, "main/.git", "dev/.git")
	if !slices.Contains(takeFolderKeys(st), "dev") {
		t.Fatal("dev no key before it ended")
	}
	if err := os.Remove(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("dev")))); err != nil {
		t.Fatal(err)
	}
	old := st.Settings()
	s := old.WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), old.Spaces()))
	reads, made, landed := 0, make(chan bool), make(chan error, 1)
	st.Steps = func(step Step, _ Landing) error {
		switch step {
		case stepScanRead:
			if reads++; reads == 1 {
				go func() {
					landed <- st.makeStore("plans")
				}()
				<-made
				time.Sleep(100 * time.Millisecond) // one that didn't wait would be on the list now
				if m, listed := reposListOf(t, st)["plans"]; listed {
					t.Errorf("listed beside a scan: %+v", m)
				}
			}
		case stepMakeStore:
			close(made)
		}
		return nil
	}
	st.StartSettings(s)
	if _, err := st.scanStores(); err != nil {
		t.Errorf("scan: %v", err)
	}
	if err := <-landed; err != nil {
		t.Errorf("the making of plans: %v", err)
	}
	if keys := takeFolderKeys(st); slices.Contains(keys, "dev") || !slices.Contains(keys, "plans") || reads != 1 {
		t.Errorf("keys %v after %d reads, want plans and not dev after one", keys, reads)
	}
}

// A space newly listed with its repository, while the table changes under
// the scan (gen): it reads again, and the found
// repository is set up and said in the log once, not on each read.
func TestRescanRetrySaysFoundRepoOnce(t *testing.T) {
	st := scannedStore(t, true, "main/.git", "dev/.git")
	qa := filepath.Join(st.Cfg.Data, "qa")
	startFolderGitInit(t, qa)
	if err := ListRepos(st.Cfg.Data, false, RepoMade{Key: "qa", How: RepoByFormat}); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("qa")))
	if err := os.WriteFile(p, []byte("title = QA\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	old := st.Settings()
	s := old.WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), old.Spaces()))
	made := false
	st.Steps = func(step Step, l Landing) error {
		if step == stepScanRead && !made {
			made = true
			st.repos.Lock()
			st.repos.gen++
			st.repos.Unlock()
		}
		return nil
	}
	log := finishStderr(t, func() {
		st.StartSettings(s)
		if _, err := st.scanStores(); err != nil {
			t.Errorf("scan: %v", err)
		}
	})
	if n := strings.Count(log, "found a git repository in "+qa+":"); n != 1 || !made {
		t.Errorf("qa found %d times (read again: %v), want once\n%s", n, made, log)
	}
}

// The start that makes main's repository (a new wiki's, or --init's on a
// folder of files) doesn't say it found one there; the next start does,
// and both tend it (a stale index lock goes).
func TestStartSaysARepositoryFoundOnlyWhereItWasThere(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for name, entries := range map[string][]string{"new": nil, "init": {"main/notes.md"}} {
		st, err := startFolderStore(t, "", entries...)
		if name == "init" {
			st.Cfg.Init = true
			if err = st.InitFolder(initFolderAsk(new(string))); err == nil {
				err = st.TakeFolder(st.Cfg)
			}
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		main := filepath.Join(st.Cfg.Data, "main")
		start := func(st *Store) string {
			lock := filepath.Join(main, ".git", "index.lock")
			log := finishStderr(t, func() {
				if err := st.StartFolder(st.Settings()); err != nil {
					t.Errorf("%s: %v", name, err)
				}
				if err := os.WriteFile(lock, nil, 0o666); err != nil {
					t.Fatal(err)
				}
				old := time.Now().Add(-time.Hour)
				if err := os.Chtimes(lock, old, old); err != nil {
					t.Fatal(err)
				}
				if err := st.GitSetup(); err != nil {
					t.Errorf("%s: %v", name, err)
				}
			})
			if _, err := os.Lstat(lock); !os.IsNotExist(err) {
				t.Errorf("%s: the stale index lock is still there (%v)", name, err)
			}
			return log
		}
		if log := start(st); strings.Contains(log, "found a git repository") {
			t.Errorf("%s: the start that made main/ says it found it:\n%s", name, log)
		}
		next, err := NewIn(st.Cfg.Data, nil, "", func(Commit) {}, func(old, s *Settings) {}, func() {})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { settleStore(next) })
		next.Cfg.Caps.History = true
		if err := next.TakeFolder(next.Cfg); err != nil {
			t.Fatal(err)
		}
		if log := start(next); strings.Count(log, "found a git repository in "+main+":") != 1 {
			t.Errorf("%s: the next start doesn't say once that it found main/:\n%s", name, log)
		}
	}
}

// startFolderStore: a store of its own on a folder holding the space dev
// listed in its file, the format file saying format where it isn't ""
// and the entries (wiki rels: one ending in .git or / a folder, else a
// file), git on where git is installed; taken (TakeFolder), its error.
func startFolderStore(t *testing.T, format string, entries ...string) (*Store, error) {
	t.Helper()
	// A raw store: a folder before its start, which the test takes.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	_, err = exec.LookPath("git")
	st.Cfg.Caps.History = err == nil
	files := map[string]string{people.SpaceFileName("dev"): "title = Dev\n"}
	if format != "" {
		files[FormatFileName] = format
	}
	for _, e := range entries {
		if key, ok := strings.CutSuffix(e, "/.git"); ok && repoKeyOK(key) {
			reposListedIn(t, st.Cfg.Data, key) // a repository Zonewiki made
		}
		if strings.HasSuffix(e, ".git") && st.Cfg.Caps.History {
			startFolderGitInit(t, filepath.Join(st.Cfg.Data, filepath.FromSlash(strings.TrimSuffix(e, ".git"))))
			continue
		}
		if strings.HasSuffix(e, ".git") || strings.HasSuffix(e, "/") {
			if err := os.MkdirAll(filepath.Join(st.Cfg.Data, filepath.FromSlash(e)), 0o777); err != nil {
				t.Fatal(err)
			}
			continue
		}
		files[e] = "x\n"
	}
	for rel, text := range files {
		p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return st, st.TakeFolder(st.Cfg)
}

// startFolderGitInit: an empty repository made in dir (git init).
func startFolderGitInit(t *testing.T, dir string) {
	t.Helper()
	if out, err := exec.Command("git", "init", "-q", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init %s: %v %s", dir, err, out)
	}
}

// startFolderRoot: the entries at the root of st's folder, A–Z.
func startFolderRoot(t *testing.T, st *Store) []string {
	t.Helper()
	es, err := os.ReadDir(st.Cfg.Data)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range es {
		names = append(names, e.Name())
	}
	return names
}

// A .git at the root of a wiki in format 4, or of a new one (which the
// start makes format 4), refuses the start once, for the root: no
// repository holds another. Nothing is written.
func TestStartRefusesRootGitFormat4(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"4\n", ""} {
		st, err := startFolderStore(t, format, ".git", "main/.git")
		if err != nil && format == "" {
			continue // a folder without the file, with main/.git: TakeFolder's refusal (splitWikiErrorIn)
		}
		if err != nil {
			t.Fatal(err)
		}
		before := startFolderRoot(t, st)
		if err := st.StartFolderError(); err == nil || !strings.Contains(err.Error(), "no repository holds another") {
			t.Errorf("format %q: %v, want the root's .git refused", format, err)
		}
		if after := startFolderRoot(t, st); !slices.Equal(before, after) {
			t.Errorf("format %q: root %v, was %v", format, after, before)
		}
	}
	st, err := startFolderStore(t, "", ".git")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.StartFolderError(); err == nil || !strings.Contains(err.Error(), "zonewiki space adopt") || strings.Contains(err.Error(), "--init") {
		t.Errorf("a new wiki with a root .git: %v, want refused naming zonewiki space adopt, not --init", err)
	}
}

// A named wiki in format 4 whose settings name no user is refused,
// whatever it holds: main alone too; each names the backup and user add,
// which ends every connection and link from before. One
// whose format file says it is not named yet waits for its first user
// (NotNamed) with main alone, and is refused where it shows it had users:
// the users' folder (~/), a made space's folder (a listed one, or a
// repository no one's). Without main/ it is refused before
// (TestStartFormat4WithoutMainRefuses).
func TestStartLostUsersFormat4(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		format  string
		entries []string
		lost    bool
		add     bool // a user can be added: the naming, asked on a wiki not named yet, takes one
	}{
		{"4\n", []string{"main/.git"}, true, true},
		{"4\n", []string{"main/.git", "~/alice/home/.git"}, true, true},
		{"4\n", []string{"main/.git", "dev/.git"}, true, true},
		{"4\n", []string{"main/.git", "dev/"}, true, true},
		{"4\n", []string{"main/.git", "old/.git"}, true, true},
		{"4 unnamed\n", []string{"main/.git"}, false, false},
		{"4 unnamed\n", []string{"main/.git", "~/alice/home/.git"}, true, false},
		{"4 unnamed\n", []string{"main/.git", "dev/"}, true, false},
		{"4 unnamed\n", []string{"main/.git", "old/.git"}, true, true},
	} {
		st, err := startFolderStore(t, c.format, c.entries...)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.StartFolder(st.Settings()); err != nil {
			t.Fatalf("%v: StartFolder: %v", c.entries, err)
		}
		kind, err := st.StartKind()
		switch {
		case c.lost && (err == nil || !strings.Contains(err.Error(), "names no user")):
			t.Errorf("%q %v: %v, %v; want the users' file said lost", c.format, c.entries, kind, err)
		case c.lost && strings.Contains(err.Error(), "zonewiki user add NAME") != c.add:
			t.Errorf("%q %v: %v; want user add named: %v", c.format, c.entries, err, c.add)
		case !c.lost && (err != nil || kind != NotNamed):
			t.Errorf("%q %v: %v, %v; want NotNamed", c.format, c.entries, kind, err)
		}
	}
}

// A new wiki (an empty folder) gets its format file first, saying it is
// not named yet, and its guard, then main's repository, as a first write makes a store:
// a stop before main/ is in place leaves those two alone (the next start
// clears the temp folder), a stop after it main/ as made; either the next start (its checks too) finishes, --init or not.
func TestStartNewWikiFileThenMain(t *testing.T) {
	t.Parallel()
	for step, root := range map[Step][]string{stepMakeStore: {".zone", ".zone-format"}, stepListStore: {".zone", ".zone-format"}, stepSyncStore: {".zone", ".zone-format", "main"}} {
		st, err := startFolderStore(t, "")
		if err != nil {
			t.Fatal(err)
		}
		st.Steps = func(at Step, l Landing) error {
			if at == step {
				return errors.New("stop")
			}
			return nil
		}
		if err := st.StartFolder(st.Settings()); err == nil {
			t.Fatalf("%s: StartFolder went on past the stop", step)
		}
		if got := startUnnamedText(t, st); got != "4 unnamed\n" {
			t.Errorf("%s: the format file %q, want it before main", step, got)
		}
		if got := startFolderRoot(t, st); !slices.Equal(got, root) {
			t.Errorf("%s: root %v after the stop, want %v", step, got, root)
		}
		startNewWikiLeftChecked(t, st, string(step))
		st.Steps = nil
		startNewWikiCompletes(t, st)
		if got := startUnnamedText(t, st); got != "4 unnamed\n" {
			t.Errorf("%s: the format file %q after the next start", step, got)
		}
	}
}

// startNewWikiLeftChecked: every check the next start asks of st's
// folder before it writes (the wiki's folderError: the format's, the
// folder taken, the start's) lets a
// new wiki's start that a stop cut off through.
func startNewWikiLeftChecked(t *testing.T, st *Store, what string) {
	t.Helper()
	if err := FormatRefusalIn(st.Cfg.Data); err != nil {
		t.Errorf("%s: the next start's format check: %v", what, err)
	}
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Errorf("%s: the next start's folder taken: %v", what, err)
	}
	if err := st.StartFolderError(); err != nil {
		t.Errorf("%s: the next start's checks: %v", what, err)
	}
}

// A main/ holding the empty ignore file and a .git that is no folder (a
// file naming a repository elsewhere, or a symlink to one) is not as a
// new wiki's start makes it: refused by the checks and by the start
// itself, whose words say why without a "(<nil>)", and main/ kept.
func TestStartMainWithGitNotFolderRefuses(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, kind := range []string{"gitfile", "symlink"} {
		st, err := startFolderStore(t, "")
		if err != nil {
			t.Fatal(err)
		}
		other := filepath.Join(t.TempDir(), "other")
		startFolderGitInit(t, other)
		main := filepath.Join(st.Cfg.Data, "main")
		if err := os.MkdirAll(main, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(main, place.StoreIgnoreFile), nil, 0o666); err != nil {
			t.Fatal(err)
		}
		if kind == "gitfile" {
			err = os.WriteFile(filepath.Join(main, ".git"), []byte("gitdir: "+filepath.Join(other, ".git")+"\n"), 0o666)
		} else {
			err = os.Symlink(filepath.Join(other, ".git"), filepath.Join(main, ".git"))
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := st.StartFolderError(); err == nil {
			t.Errorf("%s: main/ with a .git that is no folder passed the checks, want refused", kind)
		}
		err = st.StartFolder(st.Settings())
		if err == nil || strings.Contains(err.Error(), "<nil>") {
			t.Errorf("%s: StartFolder: %v, want refused in words without <nil>", kind, err)
		}
		if n, _ := st.ReadWikiFormat(); n != 0 {
			t.Errorf("%s: format %d written, want none", kind, n)
		}
	}
}

// startNewWikiCompletes: the start of st (StartFolder, StartKind)
// leaves main/ a repository, a store's key, a wiki not named, and
// .zone/tmp empty.
func startNewWikiCompletes(t *testing.T, st *Store) {
	t.Helper()
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(takeFolderKeys(st), "main") {
		t.Errorf("keys %v; want main among them", takeFolderKeys(st))
	}
	if git, err := history.HasGitDir(filepath.Join(st.Cfg.Data, "main")); st.Cfg.Caps.History && (!git || err != nil) {
		t.Errorf("main/.git: %v, %v", git, err)
	}
	if kind, err := st.StartKind(); kind != NotNamed || err != nil {
		t.Errorf("StartKind %v, %v; want NotNamed", kind, err)
	}
	tmpEmpty(t, st)
}

// A named wiki in format 4 without main/ lost it (it was named only once
// main/ was made): the start refuses, saying main/ is
// missing, users named or not, and makes nothing.
func TestStartFormat4WithoutMainRefuses(t *testing.T) {
	t.Parallel()
	for _, entries := range [][]string{nil, {"notes.txt"}} {
		st, err := startFolderStore(t, "4\n", entries...)
		if err != nil {
			t.Fatal(err)
		}
		before := startFolderRoot(t, st)
		if err := st.StartFolder(st.Settings()); err == nil || !strings.Contains(err.Error(), "main/ is missing") {
			t.Errorf("%v: %v, want refused saying main/ is missing", entries, err)
		}
		if got := startFolderRoot(t, st); !slices.Equal(got, before) {
			t.Errorf("%v: root %v after the refusal, was %v", entries, got, before)
		}
	}
}

// A folder without a format file whose main/ holds a repository, with a
// page or without, lost the file (no stop leaves main/ without it):
// refused, main/ kept.
func TestStartMainWithFilesNoFormatRefuses(t *testing.T) {
	t.Parallel()
	for _, entries := range [][]string{{"main/.git", "main/p.md"}, {"main/.git"}} {
		st, err := startFolderStore(t, "", entries...)
		if err == nil {
			err = st.StartFolderError()
		}
		if err == nil {
			t.Errorf("%v and no format file: taken, want refused", entries)
		}
	}
}

// Each entry at the root of a format 4 wiki that is no store's place (a
// file, a folder of no space listed) is said once in the log at the
// start; a repository of no one's is said by the scan, once.
func TestStartNoOnesEntryLogged(t *testing.T) {
	st, err := startFolderStore(t, "4\n", "main/.git", "notes.txt", "stuff/", "old/.git")
	if err != nil {
		t.Fatal(err)
	}
	withUsers(t, st, "alice")
	var started error
	log := finishStderr(t, func() { started = st.StartFolder(st.Settings()) })
	if started != nil {
		t.Fatal(started)
	}
	for _, name := range []string{"notes.txt", "stuff", "old"} {
		if n := strings.Count(log, filepath.Join(st.Cfg.Data, name)+" "); n != 1 {
			t.Errorf("%s said %d times in %q, want once", name, n, log)
		}
	}
	for _, name := range []string{"main", ".zone"} {
		if strings.Contains(log, filepath.Join(st.Cfg.Data, name)+" ") {
			t.Errorf("%s said in %q", name, log)
		}
	}
}

// The start clears the temp folders of stores a stop cut off on their
// first write (.zone/tmp/store-*), and nothing else there.
func TestStartClearsStoreTemps(t *testing.T) {
	t.Parallel()
	st, err := startFolderStore(t, "4\n", "main/.git", ".zone/tmp/store-123/store/.git", ".zone/tmp/other/")
	if err != nil {
		t.Fatal(err)
	}
	withUsers(t, st, "alice")
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(st.StatePath("tmp/store-123")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("store-123: %v, want cleared", err)
	}
	if _, err := os.Lstat(st.StatePath("tmp/other")); err != nil {
		t.Errorf("other: %v, want kept", err)
	}
}
