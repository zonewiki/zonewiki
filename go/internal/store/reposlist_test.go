package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// reposListedIn: keys put on the list of the repositories Zonewiki made
// in the wiki's folder data, as the format's switch puts them.
func reposListedIn(t *testing.T, data string, keys ...string) {
	t.Helper()
	for _, k := range keys {
		if err := ListRepos(data, false, RepoMade{Key: k, How: RepoByFormat}); err != nil {
			t.Fatal(err)
		}
	}
}

// reposListOf: the list of st's folder, failing the test where it can't
// be read.
func reposListOf(t *testing.T, st *Store) map[string]RepoMade {
	t.Helper()
	list, err := readReposList(st.Cfg.Data)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// reposForeignRepo: a repository not made by Zonewiki at the wiki rel
// dir of st (git init), whose hooks and fsmonitor would each leave a mark
// (the file it returns) where git ran there for Zonewiki.
func reposForeignRepo(t *testing.T, st *Store, dir string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	at := filepath.Join(st.Cfg.Data, filepath.FromSlash(dir))
	if out, err := exec.Command("git", "init", "-q", at).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	mark := filepath.Join(t.TempDir(), "ran")
	script := fmt.Sprintf("#!/bin/sh\necho ran >> %q\n", mark)
	for _, hook := range []string{"pre-commit", "post-commit", "post-checkout", "reference-transaction"} {
		if err := os.WriteFile(filepath.Join(at, ".git", "hooks", hook), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fsmonitor := filepath.Join(at, ".git", "fsmonitor.sh")
	if err := os.WriteFile(fsmonitor, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", at, "config", "core.fsmonitor", fsmonitor).CombinedOutput(); err != nil {
		t.Fatalf("git config: %v %s", err, out)
	}
	return mark
}

// A store whose folder holds a repository is a key only where the list
// names it: a listed space's .git off the list is no key, said in the
// log by its adopt command, and named among the folders no one's.
func TestReposListOpensOnlyListed(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git", "plans/.git")
	// plans taken off the list the helper wrote
	if err := os.WriteFile(reposListPath(st.Cfg.Data), []byte(reposHeader+"main\tformat\t\ndev\tformat\tabc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var noOnes []string
	log := finishStderr(t, func() {
		if err := st.TakeFolder(st.Cfg); err != nil {
			t.Fatal(err)
		}
		withUsers(t, st, "alice")
		var err error
		if noOnes, err = st.StartStores(st.Settings()); err != nil {
			t.Fatal(err)
		}
	})
	if keys := takeFolderKeys(st); !slices.Equal(keys, []storage.StoreKey{"dev", "main"}) {
		t.Errorf("keys %q, want dev and main alone", keys)
	}
	if !slices.Contains(noOnes, "plans") {
		t.Errorf("no one's %q, want plans among them", noOnes)
	}
	if !strings.Contains(log, "zonewiki space adopt plans") {
		t.Errorf("log %q, want plans's adopt command", log)
	}
}

// A ~/u/home/.git put there before the user's first write is no key; the
// write is refused by the adopt command, nothing is run there (no hook,
// no fsmonitor, no commit) and the list stays without it.
func TestReposUnlistedGitIsNoKey(t *testing.T) {
	st := takeFolderStore(t, "4\n", true)
	mark := reposForeignRepo(t, st, "~/alice/home")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	st.OpenPages(rescanRules)
	if slices.Contains(takeFolderKeys(st), "~/alice/home") {
		t.Fatal("~/alice/home a key")
	}
	_, err := firstWriteLand(t, st, "~/alice/home/p.md", "x\n")
	if err == nil || !strings.Contains(err.Error(), "zonewiki space adopt ~/alice/home") {
		t.Errorf("err %v, want refused by the adopt command", err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("git ran in the foreign repository")
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "~", "alice", "home", "p.md")); err == nil {
		t.Error("p.md written into the foreign repository")
	}
	if _, listed := reposListOf(t, st)["~/alice/home"]; listed {
		t.Error("~/alice/home put on the list")
	}
}

// Two writers at once, each under the settings lock shared (as first
// writes in the server and an adopt beside it), lose no line of the list.
func TestReposWritersLoseNoUpdate(t *testing.T) {
	st := testStore(t, nil)
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := range 40 {
		wg.Go(func() {
			unlock, err := st.ShareSettings()
			if err != nil {
				errs <- err
				return
			}
			defer unlock()
			errs <- ListRepos(st.Cfg.Data, false, RepoMade{Key: fmt.Sprintf("s%d", i), How: repoByWrite})
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if list := reposListOf(t, st); len(list) != 40 {
		t.Errorf("%d lines on the list, want 40", len(list))
	}
}

// A repository put on the list from outside (an adopt beside the running
// server) opens at the next look without a restart or a settings change,
// a personal space with no space's file too (F7).
func TestReposChangeRefreshesKeys(t *testing.T) {
	st := takeFolderStore(t, "4\n", true)
	reposForeignRepo(t, st, "~/alice/home")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(takeFolderKeys(st), "~/alice/home") {
		t.Fatal("~/alice/home a key before it was listed")
	}
	if err := ListRepos(st.Cfg.Data, false, RepoMade{Key: "~/alice/home", How: RepoByAdopt}); err != nil {
		t.Fatal(err)
	}
	st.LastLook = time.Time{}
	st.TakeSettings() //nolint:errcheck // no settings file: nothing to take but the look
	if !slices.Contains(takeFolderKeys(st), "~/alice/home") {
		t.Errorf("keys %q, want ~/alice/home once listed", takeFolderKeys(st))
	}
}

// A first write puts the repository it makes on the list (write, its
// first commit), and a new wiki's start puts main's there (start).
func TestFirstWriteListsRepo(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatal(err)
	}
	first := firstWriteGit(t, st, "plans", "rev-list", "--max-parents=0", "HEAD")
	if got := reposListOf(t, st)["plans"]; got != (RepoMade{Key: "plans", How: repoByWrite, Sha: first}) || first == "" {
		t.Errorf("listed %+v, want plans by write at %s", got, first)
	}
	started, err := startFolderStore(t, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := started.StartFolder(started.Settings()); err != nil {
		t.Fatal(err)
	}
	if got := reposListOf(t, started)["main"]; got.How != repoByStart || got.Sha == "" {
		t.Errorf("main listed %+v, want by the start with its first commit", got)
	}
}

// A first write whose repository isn't put in place (a folder came
// meanwhile) leaves no line on the list.
func TestReposFirstWriteNotPlacedUnlisted(t *testing.T) {
	st := firstWriteStore(t, true)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore {
			firstWriteFile(t, st, "plans/mine.md", "mine\n")
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil {
		t.Fatal("landed over a folder come meanwhile")
	}
	if _, listed := reposListOf(t, st)["plans"]; listed {
		t.Error("plans left on the list")
	}
}

// A list that can't be read, or with a line that is none of its, fails
// the scan (never "none listed") and refuses a first write onto a folder
// there; a wiki in format 4 with no list has none listed, so its .git
// folders are no one's.
func TestReposListUnreadableRefuses(t *testing.T) {
	for _, c := range []struct {
		name string
		bad  func(path string) error
	}{
		{"a folder", func(p string) error { return os.Mkdir(p, 0o777) }},
		{"a bad line", func(p string) error { return os.WriteFile(p, []byte("dev format\n"), 0o600) }},
		{"a bad key", func(p string) error { return os.WriteFile(p, []byte("../x\tformat\t\n"), 0o600) }},
		{"a bad how", func(p string) error { return os.WriteFile(p, []byte("dev\tfound\t\n"), 0o600) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := takeFolderStore(t, "4\n", true, "dev/.git")
			if err := os.Remove(reposListPath(st.Cfg.Data)); err != nil {
				t.Fatal(err)
			}
			if err := c.bad(reposListPath(st.Cfg.Data)); err != nil {
				t.Fatal(err)
			}
			if err := takeFolderScan(t, st); err == nil || !strings.Contains(err.Error(), ReposListName) {
				t.Errorf("scan: %v, want refused by the list", err)
			}
			if err := st.storeThere("dev", filepath.Join(st.Cfg.Data, "dev"), true); err == nil {
				t.Error("a first write onto dev not refused")
			}
		})
	}
	st := takeFolderStore(t, "4\n", true, "dev/.git")
	if err := os.Remove(reposListPath(st.Cfg.Data)); err != nil {
		t.Fatal(err)
	}
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	if keys := takeFolderKeys(st); slices.Contains(keys, "dev") {
		t.Errorf("keys %q with no list, want no dev", keys)
	}
}

// The import's list holds what it brought that the settings list: a
// repository at no space's folder stays off, so it opens no store;
// settings that can't be read refuse.
func TestReposImportListsOnlyListed(t *testing.T) {
	data := t.TempDir()
	for rel, text := range map[string]string{".zone/config": "\n", people.SpaceFileName("dev"): "title = Dev\n"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(data, rel)), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(data, rel), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := ListImported(data, []string{"main", "dev", "ops"}); err != nil {
		t.Fatal(err)
	}
	if got, err := readReposList(data); err != nil || len(got) != 2 || got["dev"].How != RepoByImport || got["main"].How != RepoByImport {
		t.Errorf("list %v (%v), want main and dev by import, no ops", got, err)
	}
	if _, err := os.Lstat(reposListPath(data) + ".lock"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the list's lock file left in the imported wiki: %v", err)
	}
	if err := os.WriteFile(filepath.Join(data, ".zone/config"), []byte("[user alice\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := ListImported(data, []string{"main"}); err == nil {
		t.Error("an unreadable settings file listed")
	}
}

// A first write lists its repository only once it is in place: at the
// sync step (after the rename) the folder holds the .git and the list
// doesn't name it yet, so a scan then sees a repository off the list.
func TestReposFirstWriteListsOncePlaced(t *testing.T) {
	st := firstWriteStore(t, true)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepSyncStore {
			if _, listed := reposListOf(t, st)["plans"]; listed {
				t.Error("plans listed before its repository was in place")
			}
			if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans", ".git")); err != nil {
				t.Errorf("plans/.git not in place at the sync step: %v", err)
			}
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatal(err)
	}
	if got := reposListOf(t, st)["plans"]; got.How != repoByWrite {
		t.Errorf("plans listed %+v, want by write", got)
	}
}

// reposCutBeforeListing: st left as a stop between a first write's rename
// into place and its listing leaves it: plans/.git there, off the list,
// its temp folder in .zone/tmp holding only its key, beside main/, a
// repository on the list, as a start wants. A scan then gives no key.
func reposCutBeforeListing(t *testing.T) *Store {
	t.Helper()
	st := firstWriteStore(t, true)
	startFolderGitInit(t, filepath.Join(st.Cfg.Data, "main"))
	if err := ListRepos(st.Cfg.Data, false, RepoMade{Key: "main", How: repoByStart}); err != nil {
		t.Fatal(err)
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatal(err)
	}
	if err := ListRepos(st.Cfg.Data, true); err != nil {
		t.Fatal(err)
	}
	tmp, err := os.MkdirTemp(st.StatePath("tmp"), storeTempName(repoByWrite, "plans")+"*")
	if err != nil {
		t.Fatal(err)
	}
	if err := markStoreTemp(tmp, "plans"); err != nil {
		t.Fatal(err)
	}
	st.rescanStores()
	if slices.Contains(takeFolderKeys(st), "plans") {
		t.Fatal("plans a key while off the list")
	}
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	return st
}

// What such a stop left, the next first write of the key finishes: listed
// (how it came), its temp folder gone, the write landed.
func TestReposCutBeforeListingFirstWriteFinishes(t *testing.T) {
	st := reposCutBeforeListing(t)
	if _, err := firstWriteLand(t, st, "plans/q.md", "y\n"); err != nil {
		t.Fatalf("the next write: %v", err)
	}
	if got := reposListOf(t, st)["plans"]; got.How != repoByWrite {
		t.Errorf("plans listed %+v, want by write", got)
	}
	firstWriteTmpEmpty(t, st)
}

// And the next start finishes it: listed, its temp folder gone, a key.
func TestReposCutBeforeListingStartFinishes(t *testing.T) {
	st := reposCutBeforeListing(t)
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	if got := reposListOf(t, st)["plans"]; got.How != repoByWrite {
		t.Errorf("plans listed %+v, want by write", got)
	}
	firstWriteTmpEmpty(t, st)
	if !slices.Contains(takeFolderKeys(st), "plans") {
		t.Errorf("keys %q, want plans", takeFolderKeys(st))
	}
}

// A first write whose repository is in place but whose listing fails
// (here the list is a folder for a moment) keeps its temp folder in
// .zone/tmp, so the next first write of the key lists it and lands,
// rather than finding Zonewiki's own repository off the list for good.
func TestReposListingFailedKeepsTemp(t *testing.T) {
	st := firstWriteStore(t, true)
	list := filepath.Join(st.Cfg.Data, ".zone", ReposListName)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepSyncStore {
			if err := os.Remove(list); err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			if err := os.Mkdir(list, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil {
		t.Fatal("the first write landed with its listing failed")
	}
	st.Steps = nil
	if es, err := os.ReadDir(st.StatePath("tmp")); err != nil || len(es) != 1 {
		t.Fatalf(".zone/tmp holds %v (%v), want the plans temp folder", es, err)
	}
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}
	if _, err := firstWriteLand(t, st, "plans/q.md", "y\n"); err != nil {
		t.Fatalf("the next write: %v", err)
	}
	if got := reposListOf(t, st)["plans"]; got.How != repoByWrite {
		t.Errorf("plans listed %+v, want by write", got)
	}
	firstWriteTmpEmpty(t, st)
}

// A first write of a store whose key is longer than half a name's 255
// bytes (a private space of a user of a 200-letter name) makes, lists
// and lands it: its temp folder's name stays short whatever the key.
func TestReposFirstWriteLongKey(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	user := strings.Repeat("long", 50)
	st := takeFolderStore(t, "4\n", true)
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("~"+user+"/journal")))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("title = Journal\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	st.StartSettings(st.Settings())
	withUsers(t, st, "alice", user)
	if _, err := st.scanStores(); err != nil {
		t.Fatal(err)
	}
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	key := "~/" + user + "/journal"
	if _, err := firstWriteLand(t, st, key+"/p.md", "x\n"); err != nil {
		t.Fatalf("the first write of a %d-byte key: %v", len(key), err)
	}
	if got := reposListOf(t, st)[key]; got.How != repoByWrite {
		t.Errorf("%s listed %+v, want by write", key, got)
	}
	firstWriteTmpEmpty(t, st)
}

// The start leaves a cut-off first write's temp folder that it can't
// judge (its key folder's .git or the temp folder itself can't be read,
// or its key file names a key not of its name), rather than dropping the only mark that its repository is to be
// listed; once readable, the next start lists it.
func TestReposStartKeepsTempItCantRead(t *testing.T) {
	for _, c := range []string{".git", "temp", "key"} {
		t.Run(c, func(t *testing.T) {
			if c == "temp" && os.Getuid() == 0 {
				t.Skip("root reads any folder")
			}
			st := reposCutBeforeListing(t)
			es, err := os.ReadDir(st.StatePath("tmp"))
			if err != nil || len(es) != 1 {
				t.Fatalf(".zone/tmp holds %v (%v)", es, err)
			}
			tmp := filepath.Join(st.StatePath("tmp"), es[0].Name())
			git := filepath.Join(st.Cfg.Data, "plans", ".git")
			hidden := git + "-away"
			unread, mend := func() error { return os.Chmod(tmp, 0o000) }, func() error { return os.Chmod(tmp, 0o700) }
			if c == "key" {
				unread = func() error { return os.WriteFile(filepath.Join(tmp, storeTempKeyFile), []byte("dev"), 0o600) }
				mend = func() error { return markStoreTemp(tmp, "plans") }
			}
			if c == ".git" {
				unread = func() error {
					if err := os.Rename(git, hidden); err != nil {
						return err
					}
					return os.Symlink(filepath.Join(st.Cfg.Data, "nowhere"), git)
				}
				mend = func() error {
					if err := os.Remove(git); err != nil {
						return err
					}
					return os.Rename(hidden, git)
				}
			}
			if err := unread(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(tmp, 0o700) })
			_ = st.StartFolder(st.Settings())
			if _, err := os.Lstat(tmp); err != nil {
				t.Fatalf("the start dropped the temp folder it couldn't judge: %v", err)
			}
			if err := mend(); err != nil {
				t.Fatal(err)
			}
			if err := st.StartFolder(st.Settings()); err != nil {
				t.Fatal(err)
			}
			if got := reposListOf(t, st)["plans"]; got.How != repoByWrite {
				t.Errorf("plans listed %+v, want by write", got)
			}
			firstWriteTmpEmpty(t, st)
		})
	}
}

// storeTempOf reads only a name with the store temp prefix: an older
// name ("write-<digest>-N") holds no key's digest.
func TestStoreTempOfNeedsItsPrefix(t *testing.T) {
	digest := strings.Repeat("ab", 16)
	if how, d, ok := storeTempOf(storeTempName(repoByWrite, "plans") + "123"); !ok || how != repoByWrite || d != storeKeyDigest("plans") {
		t.Errorf("a store temp name read as %q %q %v", how, d, ok)
	}
	if how, d, ok := storeTempOf(repoByWrite + "-" + digest + "-1"); ok {
		t.Errorf("a name without the prefix read as %q %q", how, d)
	}
}

// A start whose .zone/tmp holds no placed temp folder doesn't read
// .zone/repos: one that can't be read (a folder there, which fails even
// as root) stops nothing there.
func TestListPlacedStoresReadsListOnlyForPlacedTemp(t *testing.T) {
	st := firstWriteStore(t, true)
	if err := os.MkdirAll(filepath.Join(st.StatePath("tmp"), storeTempName(repoByWrite, "plans")+"x"), 0o700); err != nil {
		t.Fatal(err)
	}
	list := reposListPath(st.Cfg.Data)
	if err := os.RemoveAll(list); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(list, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := readReposList(st.Cfg.Data); err == nil {
		t.Fatal("a folder at .zone/repos read as a list")
	}
	if _, err := st.listPlacedStores(""); err != nil {
		t.Fatalf("no placed temp, yet: %v", err)
	}
}

// RepoFirstCommit: the first commit the list names for a key ("" where
// it names none); an error, never "", where the list can't be read or
// doesn't name the key.
func TestRepoFirstCommit(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "dev/.git")
	if err := ListRepos(st.Cfg.Data, true, RepoMade{Key: "dev", How: RepoByFormat, Sha: "abc"}, RepoMade{Key: "ops", How: RepoByFormat}); err != nil {
		t.Fatal(err)
	}
	if sha, listed, err := st.RepoFirstCommit("dev"); sha != "abc" || !listed || err != nil {
		t.Errorf("dev: %q, %v, %v", sha, listed, err)
	}
	if sha, listed, err := st.RepoFirstCommit("ops"); sha != "" || !listed || err != nil {
		t.Errorf("ops: %q, %v, %v", sha, listed, err)
	}
	if sha, listed, err := st.RepoFirstCommit("gone"); sha != "" || listed || err != nil {
		t.Errorf("a key the list doesn't name: %q, %v, %v", sha, listed, err)
	}
	if err := os.WriteFile(reposListPath(st.Cfg.Data), []byte("dev format\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if sha, _, err := st.RepoFirstCommit("dev"); err == nil {
		t.Errorf("a list that can't be read: %q, no error", sha)
	}
}

// RepoInPlace names the first commit only of a repository on the list
// whose user's folder, folder and .git are there, neither folder a link.
func TestRepoInPlace(t *testing.T) {
	const key = "~/alice/dev"
	st := takeFolderStore(t, "4\n", true, key+"/.git")
	if err := ListRepos(st.Cfg.Data, true); err != nil {
		t.Fatal(err)
	}
	if sha, err := st.RepoInPlace(key); err == nil {
		t.Errorf("a repository the list doesn't name: %q, no error", sha)
	}
	if err := ListRepos(st.Cfg.Data, true, RepoMade{Key: key, How: RepoByFormat, Sha: "abc"}); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{key + "/.git", key, "~/alice"} {
		if sha, err := st.RepoInPlace(key); sha != "abc" || err != nil {
			t.Fatalf("before %s goes: %q, %v", rel, sha, err)
		}
		p, away := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel)), filepath.Join(t.TempDir(), "away")
		if err := os.Rename(p, away); err != nil {
			t.Fatal(err)
		}
		if sha, err := st.RepoInPlace(key); err == nil {
			t.Errorf("%s gone: %q, no error", rel, sha)
		}
		if err := os.Symlink(away, p); err != nil {
			t.Fatal(err)
		}
		if sha, err := st.RepoInPlace(key); err == nil && rel != key+"/.git" {
			t.Errorf("%s a link: %q, no error", rel, sha)
		}
		if err := errors.Join(os.Remove(p), os.Rename(away, p)); err != nil {
			t.Fatal(err)
		}
	}
}

// ListedRepos names the spaces the settings on disk list, each with its
// line: main, a user's, a closed private one whose file has a line that
// can't be read; one never written in by its key alone. A space deleted
// for good or moved, a user gone and a space without its file are none;
// a list that can't be read is an error.
func TestListedRepos(t *testing.T) {
	st := takeFolderStore(t, "4\n", true) // with the files of dev, plans and alice's journal
	write := func(rel, text string) {
		t.Helper()
		p := st.StatePath(filepath.FromSlash(rel))
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	write("config", "[user alice]\npassword = "+people.HashPassword("p")+"\n")
	for name, text := range map[string]string{"dev": "ended = yes\n", "empty": "title = E\n", "gone": "ended = erased\n", "was": "ended = private\n",
		"~alice/shed": "ended = maybe\n", "~alice/new": "title = N\n"} {
		write("spaces/"+name, text)
	}
	write("repos", "main\tstart\ta\ndev\twrite\tb\ngone\twrite\tc\nwas\twrite\td\nnofile\twrite\te\n"+
		"~/alice/home\twrite\tf\n~/alice/shed\twrite\tg\n~/carol/home\twrite\th\n")
	want := []RepoMade{{"dev", "write", "b"}, {Key: "empty"}, {"main", "start", "a"}, {Key: "plans"},
		{"~/alice/home", "write", "f"}, {Key: "~/alice/journal"}, {Key: "~/alice/new"}, {"~/alice/shed", "write", "g"}}
	if got, err := st.ListedRepos(); err != nil || !slices.Equal(got, want) {
		t.Errorf("listed %+v, %v; want %+v", got, err, want)
	}
	write("repos", "no line\n")
	if got, err := st.ListedRepos(); err == nil {
		t.Errorf("a list that can't be read: %+v", got)
	}
}

// ReposAway names the listed spaces with a line whose folder isn't there:
// none without a line, deleted for good, moved or of a user gone; an error
// where the list, or a folder's place, can't be told.
func TestReposAway(t *testing.T) {
	st := takeFolderStore(t, "4\n", true) // with the files of dev, plans and alice's journal
	write := func(rel, text string) {
		t.Helper()
		p := st.StatePath(filepath.FromSlash(rel))
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	write("config", "[user alice]\npassword = "+people.HashPassword("p")+"\n")
	for name, text := range map[string]string{"dev": "ended = yes\n", "empty": "title = E\n", "gone": "ended = erased\n", "was": "ended = private\n", "~alice/shed": "ended = yes\n"} {
		write("spaces/"+name, text)
	}
	write("repos", "main\tstart\ta\ndev\twrite\tb\ngone\twrite\tc\nwas\twrite\td\n~/alice/shed\twrite\tg\n~/carol/home\twrite\th\n")
	for _, folder := range []string{"main", "dev", "~/alice"} {
		if err := os.MkdirAll(filepath.Join(st.Cfg.Data, filepath.FromSlash(folder)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	away := func() ([]string, error) {
		s, err := SettingsIn(st.Cfg.Data)
		if err != nil {
			t.Fatal(err)
		}
		return st.ReposAway(s)
	}
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, "~", "alice", "shed")); err != nil {
		t.Fatal(err)
	}
	if got, err := away(); err != nil || !slices.Equal(got, []string{"~/alice/shed"}) {
		t.Errorf("shed away: %q, %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "~", "alice", "shed"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := away(); err == nil {
		t.Errorf("a file at its place: %q", got)
	}
	write("repos", "main\n")
	if got, err := away(); err == nil {
		t.Errorf("a list that can't be read: %q", got)
	}
}
