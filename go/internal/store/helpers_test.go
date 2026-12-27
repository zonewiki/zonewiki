package store

// The helpers the store's own tests call: a store alone (testStore), made
// as the wiki's testWiki makes a wiki, but without one: no main space, and
// hooks that do nothing; and one started (startedStore, startedGitStore).

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
)

// testStore gives the test a store of its own: a fresh folder with these
// pages (slug → text; pages under secret/ are not for sharing) and the
// settings testWiki writes, the config pointed at it with git off, the
// settings in effect; its hooks do nothing (New refuses nil ones). When
// the test ends, a pack it started has ended, so that its folder can go.
// A folder never started: only for what a wiki is before its start
// (startedStore for any other).
func testStore(t testing.TB, pages map[string]string) *Store {
	t.Helper()
	st, err := NewIn(t.TempDir(), pages, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	return st
}

// startedStore: testStore's store after its start (StartFolder), as the
// other packages' helpers make theirs: a wiki with main/, and these pages
// put in it (a rel without .md → text, each in a space's store; pages
// under main/secret/ are not for sharing). Started without git: main/ is
// a plain folder without a repository (startedGitStore).
func startedStore(t testing.TB, pages map[string]string) *Store {
	t.Helper()
	return startStore(t, pages, false)
}

// startedGitStore: startedStore, started with git: main/ is a repository
// with its first commit, the wiki's folder none. git is off again after,
// as testStore leaves it, for the test to turn on.
func startedGitStore(t testing.TB, pages map[string]string) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	return startStore(t, pages, true)
}

// startStore: startedStore, git on or off while it starts.
func startStore(t testing.TB, pages map[string]string, git bool) *Store {
	t.Helper()
	for rel := range pages {
		if _, _, ok := place.StoreOf(rel); !ok {
			t.Fatalf("the test's page %q is in no space's store: name the page's space (main/%s, dev/…, ~/alice/home/…)", rel, rel)
		}
	}
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, main/secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	caps := st.Cfg.Caps
	if git {
		st.Cfg.Caps = gitCaps(true)
	}
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	st.Cfg.Caps = caps
	if err := st.PagesByHand(pages); err != nil {
		t.Fatal(err)
	}
	return st
}

// madeLand: rel written with text by alice (landText) in a store
// that is there: one the settings list and the table lacks is made first,
// as the server makes it (makeStore; its error where it can't be made).
func madeLand(t *testing.T, st *Store, rel, text string) (storage.Landed, error) {
	t.Helper()
	if key, _, ok := st.StoreOf(rel); ok && !slices.Contains(takeFolderKeys(st), key) {
		if err := st.makeStore(key); err != nil {
			return storage.Landed{}, err
		}
	}
	return landText(t, st, rel, text)
}

// mainByHand: a raw store with git whose one store is main/, an empty
// folder of the test's (its table set by hand: SplitStores): for what the
// folder's check and git's setup do in a repository's folder.
func mainByHand(t testing.TB) *Store {
	t.Helper()
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	if err := os.Mkdir(filepath.Join(st.Cfg.Data, string(mainStore)), 0o777); err != nil {
		t.Fatal(err)
	}
	st.SplitStores([]storage.StoreKey{mainStore})
	return st
}

// makeRepoRun: SpaceRepoRun running real git in dir.
func makeRepoRun(dir string) SpaceRepoRun {
	return SpaceRepoRun{Git: func(env []string, args ...string) GitResult {
		return gitrepo.Repo{Dir: dir, Env: env}.Run(context.Background(), gitrepo.Call{Timeout: time.Minute}, args...)
	}}
}

func makeRepoGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	res := makeRepoRun(dir).Git(nil, args...)
	if res.Code != 0 {
		t.Fatalf("git %v: %s", args, res.Stderr)
	}
	return strings.TrimSpace(res.Stdout)
}

// oneWayRepos: each of rs whose folder has no .git made a repository there
// as the product makes a space's (MakeSpaceRepo: its files the first
// commit), for a store whose table the test set by hand.
func oneWayRepos(t testing.TB, rs ...*repo) {
	t.Helper()
	for _, r := range rs {
		if there, err := history.HasGitDir(r.dir()); err != nil {
			t.Fatal(err)
		} else if there {
			continue
		}
		if _, err := MakeSpaceRepo(r.dir(), string(r.key), time.Now().Unix(), makeRepoRun(r.dir())); err != nil {
			t.Fatal(err)
		}
	}
}

// oneWaySetUp: GitSetup once each of st's stores has its repository
// (oneWayRepos): what storetest.GitOn, which imports this package, is to
// the packages above.
func oneWaySetUp(t testing.TB, st *Store) {
	t.Helper()
	rs, err := st.allRepos()
	if err != nil {
		t.Fatal(err)
	}
	oneWayRepos(t, rs...)
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
}

// subjectMadeUp: a message of a test's own words, for the tests under the
// tag sqlitestore, which may not import commitwords
// (TestOnlyTheWikiAsksTheAccessLayer).
func subjectMadeUp(message string) commitwords.Subject { return commitwords.Subject(message) }

// commitFiles: the files at paths, as they lie on disk, landed by user
// (storetest.Commit, which imports this package).
func commitFiles(t testing.TB, st *Store, user, message string, paths ...string) {
	t.Helper()
	if _, err := st.Land(Landing{User: user, Message: commitwords.Subject(message), Paths: paths}); err != nil {
		t.Fatal(err)
	}
}

// settleStore: what the store still has running ended, as Wiki.Settle
// waits for it: a pack a commit started in any repository (waited for up
// to ten seconds).
func settleStore(st *Store) {
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if !st.PackingNow() || time.Now().After(end) {
			break
		}
	}
}

// endPack ends the pack a test marked running in r, which settleStore
// would wait for.
func endPack(r *repo) {
	r.packing.Lock()
	defer r.packing.Unlock()
	r.packing.Running = false
}

// set changes a variable for one test.
func set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// setAlone: set of a package variable, which the whole test binary shares:
// not for a test that runs in parallel (plaintest.Alone).
func setAlone[T any](t *testing.T, v *T, to T) {
	t.Helper()
	plaintest.Alone(t)
	set(t, v, to)
}

// clock replaces now for a test.
func clock(t *testing.T, st *Store, at time.Time) *time.Time {
	t.Helper()
	cur := at
	set(t, &st.Clock, func() time.Time { return cur })
	return &cur
}

// writePage writes a page's file, # P, at rel (a path from the wiki's
// folder), with no commit.
func writePage(t *testing.T, st *Store, rel string) {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
}

// withUsers: the settings in effect have these users, and no others.
func withUsers(t *testing.T, st *Store, names ...string) {
	t.Helper()
	st.Settings().Users = map[string]*User{}
	for _, n := range names {
		st.Settings().Users[n] = &User{Name: n}
	}
}

// must: v, where err is nil; a panic, failing the test, otherwise.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// mustParse: the settings file's text read, as people.ParseConfig reads it.
func mustParse(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := people.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// storeSyncs: atomicfile.SyncFile swapped, till the test ends, for one
// that syncs nothing and keeps what it was asked to: a file's or folder's
// path. Not for a test that runs in parallel. (The wiki's tests have it
// as selectiveSyncs.)
func storeSyncs(t *testing.T) func() []string {
	var mu sync.Mutex
	var synced []string
	setAlone(t, &atomicfile.SyncFile, func(f *os.File) error {
		path := f.Name()
		mu.Lock()
		defer mu.Unlock()
		synced = append(synced, path)
		return nil
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(synced)
	}
}

// storeDurablyWritten: path was written by atomicfile.WriteDurable: a temp
// file of it synced, its folder after. (The wiki's tests' durablyWritten.)
func storeDurablyWritten(synced []string, path string) bool {
	dir, base := filepath.Split(path)
	i := slices.IndexFunc(synced, func(s string) bool { return strings.HasPrefix(s, dir+"."+base+".tmp-") })
	return i >= 0 && slices.Contains(synced[i+1:], filepath.Clean(dir))
}

// draftWriterOf: Writer of the file at path, its error said in the
// answer, which no test's name matches.
func draftWriterOf(st *Store, path string) string {
	rel, _ := st.WikiRel(path)
	w, err := st.Writer(rel)
	if err != nil {
		return "error: " + err.Error()
	}
	return w
}

// writeRel writes text to the wiki rel in st's folder, for its owner alone.
func writeRel(t *testing.T, st *Store, rel, text string) {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil || os.WriteFile(p, []byte(text), 0o600) != nil {
		t.Fatal("can't write", rel)
	}
}

// gitIn: git's output of args at the top of st's wiki, failing the test
// where git fails.
func gitIn(t *testing.T, st *Store, args ...string) string {
	t.Helper()
	r := st.repoOf("").RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %v: %s", args, r.Stderr)
	}
	return strings.TrimSpace(r.Stdout)
}

// fileState: a file's bytes, mode and time, as a check that it is untouched.
func fileState(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	fi, err2 := os.Stat(path)
	if err != nil || err2 != nil {
		t.Fatal(err, err2)
	}
	return string(b) + fi.Mode().String() + fi.ModTime().Format(time.RFC3339Nano)
}
