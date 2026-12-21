package storetest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
// where spaced (StartFolder), else left on one store; main/a.md (a.md)
// written by hand.
func storetestStore(t *testing.T, spaced bool) *store.Store {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("repositories in the wiki's folders")
	}
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st, err := store.NewIn(t.TempDir(), nil, "", func(store.Commit) {}, func() {}, func(_, _ *store.Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(st.Cfg.Data, "a.md")
	if spaced {
		if err := st.StartFolder(st.Settings()); err != nil {
			t.Fatal(err)
		}
		page = filepath.Join(st.Cfg.Data, "main", "a.md")
	}
	if err := os.WriteFile(page, []byte("# A\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return st
}

// GitOn on a store made without git: main and the key it is given each
// made a repository of their files, listed as the format's; called
// again, it makes nothing anew. A key of no store's folder fails it.
func TestGitOnMakesEachStoreAListedRepository(t *testing.T) {
	st := storetestStore(t, true)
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

// GitOn on a wiki kept whole: its one repository at the top.
func TestGitOnMakesTheOneRepositoryOfAWikiKeptWhole(t *testing.T) {
	st := storetestStore(t, false)
	GitOn(t, st)
	if got := HeadSHA(t, st, ""); got == "" {
		t.Error("no commit at the top")
	}
}

// GitIn and HeadSHA fail the test in a folder without a repository of
// its own (main/ before GitOn), rather than answer nothing.
func TestGitInFailsWithoutARepository(t *testing.T) {
	st := storetestStore(t, true)
	for name, do := range map[string]func(tb testing.TB){
		"GitIn":   func(tb testing.TB) { GitIn(tb, st, "main", "log") },
		"HeadSHA": func(tb testing.TB) { HeadSHA(tb, st, "main") },
	} {
		if got := storetestFails(t, do); !strings.Contains(got, "holds no repository") {
			t.Errorf("%s in main/ without git: %q, want a failure", name, got)
		}
	}
}

// PagesInStores' check: a page of main is in a store, one of a space the
// settings never made (dev, bob's home) is not.
func TestPagesOutsideStoresNamesPagesOfNoStore(t *testing.T) {
	st := storetestStore(t, true)
	got := pagesOutsideStores(st, map[string]string{"main/a": "", "dev/x": "", "~/bob/home/y": ""})
	if strings.Join(got, " ") != "dev/x ~/bob/home/y" {
		t.Fatalf("pages in no store: %q, want dev/x and ~/bob/home/y", got)
	}
}
