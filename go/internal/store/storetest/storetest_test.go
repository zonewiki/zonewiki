package storetest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// storetestFailTB: a TB whose Fatal is caught (failed) and ends only the
// goroutine it runs in.
type storetestFailTB struct {
	testing.TB
	failed string
}

func (f *storetestFailTB) Helper()           {}
func (f *storetestFailTB) Fatal(args ...any) { f.failed = fmt.Sprint(args...); runtime.Goexit() }
func (f *storetestFailTB) Fatalf(s string, a ...any) {
	f.failed = fmt.Sprintf(s, a...)
	runtime.Goexit()
}

// storetestFails: what do says in failing tb, "" where it didn't fail.
func storetestFails(t *testing.T, do func(tb testing.TB)) string {
	f := &storetestFailTB{TB: t}
	done := make(chan struct{})
	go func() { defer close(done); do(f) }()
	<-done
	return f.failed
}

// storetestStore: a store of a fresh folder, made a new wiki without git
// (StartFolder); main/a.md written by hand.
func storetestStore(t *testing.T) *store.Store {
	t.Helper()
	if KeptWhole() {
		t.Skip("repositories in the wiki's folders")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st, err := store.NewIn(t.TempDir(), nil, "", func(store.Commit) {}, func(_, _ *store.Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "main", "a.md"), []byte("# A\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return st
}

// GitOn on a store made without git: main and the key it is given each
// made a repository of their files, listed as the format's; called
// again, it makes nothing anew. A key of no store's folder fails it.
func TestGitOnMakesEachStoreAListedRepository(t *testing.T) {
	st := storetestStore(t)
	GitOn(t, st, "ops")
	list, err := os.ReadFile(filepath.Join(st.Cfg.Data, people.StateDirName, store.ReposListName))
	if err != nil {
		t.Fatal(err)
	}
	for key, file := range map[string]string{"main": "a.md", "ops": ".gitignore"} {
		if got := GitIn(t, st, key, "ls-files").Stdout; !strings.Contains(got, file) {
			t.Errorf("%s's first commit holds %q: want %s", key, got, file)
		}
		if !strings.Contains("\n"+string(list), "\n"+key+"\t"+store.RepoByFormat+"\t") {
			t.Errorf("%s isn't listed as the format's: %q", key, list)
		}
	}
	head := HeadSHA(t, st, "main")
	GitOn(t, st)
	if again := HeadSHA(t, st, "main"); again != head {
		t.Errorf("main after GitOn again: %s, was %s", again, head)
	}
	if got := storetestFails(t, func(tb testing.TB) { GitOn(tb, st, "spaces") }); !strings.Contains(got, "names no store's folder") {
		t.Errorf("GitOn with the key spaces: %q, want a failure", got)
	}
}

// storetestKeys: the stores of st, each checked to have its repository.
func storetestKeys(t *testing.T, st *store.Store) []string {
	t.Helper()
	repos, err := st.Repositories()
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, r := range repos {
		HeadSHA(t, st, string(r.Key))
		keys = append(keys, string(r.Key))
	}
	return keys
}

// StartStores makes the homes the settings list, StartUnmade none;
// MadeAlone makes those named and no other; Unmade takes one away until
// the stores are made again, and never one that holds a page.
func TestStoresAreMadeOrNotAsATestSays(t *testing.T) {
	st := storetestStore(t)
	GitOn(t, st)
	s := st.Settings()
	s.Users = map[string]*people.User{"alice": {Name: "alice"}, "bob": {Name: "bob"}, "carol": {Name: "carol"}}
	holds := func(when string, want ...string) {
		t.Helper()
		if got := storetestKeys(t, st); !slices.Equal(got, want) {
			t.Errorf("%s: the stores %q, want %q", when, got, want)
		}
	}
	StartUnmade(t, st, s)
	GitOn(t, st)
	holds("unmade", "main")
	MadeAlone(t, st, "~/alice/home")
	holds("alice's alone", "main", "~/alice/home")
	StartStores(t, st, s)
	holds("made", "main", "~/alice/home", "~/bob/home", "~/carol/home")
	Unmade(t, st, "~/bob/home", "~/carol/home")
	holds("two away", "main", "~/alice/home")
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "~", "bob")); !os.IsNotExist(err) {
		t.Errorf("bob's folder is left: %v", err)
	}
	GitOn(t, st)
	holds("made again", "main", "~/alice/home", "~/bob/home", "~/carol/home")
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "~", "bob", "home", "a.md"), []byte("# A\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	refused := func(what string) {
		t.Helper()
		if said := storetestFails(t, func(tb testing.TB) { Unmade(tb, st, "~/bob/home") }); !strings.Contains(said, "more than a new repository") {
			t.Errorf("Unmade of a home with %s: %q", what, said)
		}
	}
	refused("a page")
	ignore := filepath.Join(st.Cfg.Data, "~", "bob", "home", ".gitignore")
	if err := os.Rename(ignore, filepath.Join(t.TempDir(), "ignore")); err != nil {
		t.Fatal(err)
	}
	refused("a page in its .gitignore's stead")
	holds("a page there", "main", "~/alice/home", "~/bob/home", "~/carol/home")
}

// GitIn and HeadSHA fail the test in a folder without a repository of
// its own (main/ before GitOn), rather than answer nothing.
func TestGitInFailsWithoutARepository(t *testing.T) {
	st := storetestStore(t)
	for name, do := range map[string]func(tb testing.TB){
		"GitIn":   func(tb testing.TB) { GitIn(tb, st, "main", "log") },
		"HeadSHA": func(tb testing.TB) { HeadSHA(tb, st, "main") },
	} {
		if got := storetestFails(t, do); !strings.Contains(got, "holds no repository") {
			t.Errorf("%s in main/ without git: %q, want a failure", name, got)
		}
	}
}

// storetestHeadsByStore: HeadSHA of st, a wiki of main and dev with
// history, is each store's own: what commit (a page's text written at a
// wiki rel, one commit) puts in main leaves dev's as it was. A key that
// names no store's folder fails HeadSHA and GitOn, one no commit is in
// (a mistyped dev) HeadSHA.
func storetestHeadsByStore(t *testing.T, st *store.Store, commit func(rel string)) {
	t.Helper()
	commit("main/first.md")
	commit("dev/x.md")
	main, dev := HeadSHA(t, st, "main"), HeadSHA(t, st, "dev")
	if main == dev {
		t.Errorf("main and dev are both at %s: want each at its own commit", main)
	}
	commit("main/second.md")
	if now := HeadSHA(t, st, "dev"); now != dev {
		t.Errorf("dev is at %s after a commit in main: want %s still", now, dev)
	}
	if now := HeadSHA(t, st, "main"); now == main || now == dev {
		t.Errorf("main is at %s after a commit in it, was at %s (dev %s): want the new one", now, main, dev)
	}
	for name, do := range map[string]func(tb testing.TB){
		"names no store's folder: GitOn":   func(tb testing.TB) { GitOn(tb, st, "dev", "spaces") },
		"names no store's folder: HeadSHA": func(tb testing.TB) { HeadSHA(tb, st, "spaces") },
		"no commit is in: HeadSHA":         func(tb testing.TB) { HeadSHA(tb, st, "dve") },
	} {
		got := storetestFails(t, do)
		if got == "" || strings.HasPrefix(name, "names") != strings.Contains(got, "names no store's folder") {
			t.Errorf("a key that %s says %q, want its failure", name, got)
		}
	}
}

func TestHeadSHAIsTheStoresOwn(t *testing.T) {
	st := storetestStore(t)
	GitOn(t, st, "dev")
	storetestHeadsByStore(t, st, func(rel string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(st.Cfg.Data, filepath.FromSlash(rel)), []byte("# X\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		key, page, _ := strings.Cut(rel, "/")
		for _, args := range [][]string{{"add", page}, {"-c", "user.name=alice", "-c", "user.email=alice@zone", "commit", "-q", "-m", rel}} {
			if r := GitIn(t, st, key, args...); r.Code != 0 {
				t.Fatalf("git %q in %s: exit %d: %s", args, key, r.Code, r.Stderr)
			}
		}
	})
}

// PagesInStores' check: a page of main is in a store, one of a space the
// settings never made (dev, bob's home) is not.
func TestPagesOutsideStoresNamesPagesOfNoStore(t *testing.T) {
	st := storetestStore(t)
	got := pagesOutsideStores(st, map[string]string{"main/a": "", "dev/x": "", "~/bob/home/y": ""})
	if strings.Join(got, " ") != "dev/x ~/bob/home/y" {
		t.Fatalf("pages in no store: %q, want dev/x and ~/bob/home/y", got)
	}
}
