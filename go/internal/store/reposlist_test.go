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
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// reposListedIn: keys put on the list of the repositories Zonewiki made
// in the wiki's folder data, as Zonewiki 0.9's change to format 4 put them.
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
// dir of st, with one commit, whose hooks, fsmonitor and, as a partial
// clone's, its remote's upload-pack (for any object it lacks) would each
// leave a mark (the file it returns) where git ran there for Zonewiki.
func reposForeignRepo(t *testing.T, st *Store, dir string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	at := filepath.Join(st.Cfg.Data, filepath.FromSlash(dir))
	if out, err := exec.Command("git", "init", "-q", at).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	makeRepoGit(t, at, "-c", "user.name=x", "-c", "user.email=x@x", "commit", "-q", "--allow-empty", "-m", "theirs")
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
	for _, kv := range [][2]string{{"core.fsmonitor", fsmonitor}, {"core.repositoryformatversion", "1"}, {"extensions.partialClone", "origin"},
		{"remote.origin.promisor", "true"}, {"remote.origin.url", at}, {"remote.origin.uploadpack", fsmonitor}} {
		makeRepoGit(t, at, "config", kv[0], kv[1])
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
	if !strings.Contains(log, "zonewiki space adopt THAT-FOLDER plans") {
		t.Errorf("log %q, want plans's adopt command", log)
	}
}

// A ~/u/home/.git put there before the user's repository is made is no
// key; a write there is refused, the making by the adopt command, nothing is run there (no hook,
// no fsmonitor, no commit) and the list stays without it.
func TestReposUnlistedGitIsNoKey(t *testing.T) {
	t.Parallel()
	st := takeFolderStore(t, "4\n", true)
	mark := reposForeignRepo(t, st, "~/alice/home")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	st.OpenPages(rescanRules)
	if slices.Contains(takeFolderKeys(st), "~/alice/home") {
		t.Fatal("~/alice/home a key")
	}
	if _, err := landText(t, st, "~/alice/home/p.md", "x\n"); err == nil {
		t.Error("a write landed in it")
	}
	err := st.makeStore("~/alice/home")
	if err == nil || !strings.Contains(err.Error(), "zonewiki space adopt THAT-FOLDER ~/alice/home") {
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
	t.Parallel()
	st := startedStore(t, nil)
	start := len(reposListOf(t, st)) // main/'s line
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
	if list := reposListOf(t, st); len(list) != start+40 {
		t.Errorf("%d lines on the list, want 40 more than the start's %d", len(list), start)
	}
}

// A repository put on the list from outside (an adopt beside the running
// server) opens at the next look without a restart or a settings change,
// a personal space with no space's file too (F7).
func TestReposChangeRefreshesKeys(t *testing.T) {
	t.Parallel()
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

// The maker puts the repository it makes on the list (write, its
// first commit), and a new wiki's start puts main's there (start).
func TestMakeStoreListsRepo(t *testing.T) {
	t.Parallel()
	st := scannedStore(t, true)
	if _, err := madeLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatal(err)
	}
	first := storeGit(t, st, "plans", "rev-list", "--max-parents=0", "HEAD")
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

// A store whose repository isn't put in place (a folder came
// meanwhile) leaves no line on the list.
func TestReposNotPlacedUnlisted(t *testing.T) {
	t.Parallel()
	st := scannedStore(t, true)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore {
			storeFile(t, st, "plans/mine.md", "mine\n")
		}
		return nil
	}
	if err := st.makeStore("plans"); err == nil {
		t.Fatal("made over a folder come meanwhile")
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
	t.Parallel()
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
			if err := st.judgedAgain("dev", errors.New("dev is there")); err == nil {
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
	t.Parallel()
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

// A first write lists its repository, by its first commit, before it is in
// place: at the list step the list names it and nothing is at its place,
// at the sync step (after the rename) both are there.
func TestReposFirstWriteListsBeforePlaced(t *testing.T) {
	t.Parallel()
	st := scannedStore(t, true)
	asked := 0
	st.Steps = func(step Step, _ Landing) error {
		if step != stepListStore && step != stepSyncStore {
			return nil
		}
		asked++
		if m := reposListOf(t, st)["plans"]; m.How != repoByWrite || m.Sha == "" {
			t.Errorf("%s: plans listed %+v, want by write with its first commit", step, m)
		}
		there, err := history.HasGitDir(filepath.Join(st.Cfg.Data, "plans"))
		if err != nil || there != (step == stepSyncStore) {
			t.Errorf("%s: plans/.git there %v, %v", step, there, err)
		}
		return nil
	}
	if _, err := madeLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatal(err)
	}
	if asked != 2 {
		t.Errorf("%d of the two steps asked", asked)
	}
	if got, first := reposListOf(t, st)["plans"].Sha, storeGit(t, st, "plans", "rev-list", "--max-parents=0", "HEAD"); got != first {
		t.Errorf("listed at %q, its first commit %s", got, first)
	}
}

// A store whose line can't be written (the list is a folder for a moment)
// isn't put in place and leaves no temp folder; made again after, it
// takes a write.
func TestReposListingFailedPlacesNothing(t *testing.T) {
	t.Parallel()
	st := scannedStore(t, true)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore {
			finishTempsListAway(t, st)
		}
		return nil
	}
	if err := st.makeStore("plans"); err == nil {
		t.Fatal("made with its listing failed")
	}
	st.Steps = nil
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("plans in place and off the list: %v", err)
	}
	tmpEmpty(t, st)
	finishTempsListBack(t, st)
	if _, err := madeLand(t, st, "plans/q.md", "y\n"); err != nil {
		t.Fatalf("the next write: %v", err)
	}
}

// A first write of a store whose key is longer than half a name's 255
// bytes (a private space of a user of a 200-letter name) makes, lists
// and lands it: its temp folder's name stays short whatever the key.
func TestReposFirstWriteLongKey(t *testing.T) {
	t.Parallel()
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
	if _, err := madeLand(t, st, key+"/p.md", "x\n"); err != nil {
		t.Fatalf("the first write of a %d-byte key: %v", len(key), err)
	}
	if got := reposListOf(t, st)[key]; got.How != repoByWrite {
		t.Errorf("%s listed %+v, want by write", key, got)
	}
	tmpEmpty(t, st)
}

// RepoFirstCommit: the first commit the list names for a key ("" where
// it names none); an error, never "", where the list can't be read or
// doesn't name the key.
func TestRepoFirstCommit(t *testing.T) {
	t.Parallel()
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

// ListedRepos names the spaces the settings on disk list, each with its
// line: main, a user's, a closed private one whose file has a line that
// can't be read; one never written in by its key alone. A space deleted
// for good, a user gone and a space without its file are none;
// a list that can't be read is an error.
func TestListedRepos(t *testing.T) {
	t.Parallel()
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
		{"was", "write", "d"}, {"~/alice/home", "write", "f"}, {Key: "~/alice/journal"}, {Key: "~/alice/new"}, {"~/alice/shed", "write", "g"}}
	if got, err := st.ListedRepos(); err != nil || !slices.Equal(got, want) {
		t.Errorf("listed %+v, %v; want %+v", got, err, want)
	}
	write("repos", "no line\n")
	if got, err := st.ListedRepos(); err == nil {
		t.Errorf("a list that can't be read: %+v", got)
	}
}

// ReposAway names the listed spaces with a line whose folder isn't there:
// none without a line, deleted for good or of a user gone; an error
// where the list, or a folder's place, can't be told.
func TestReposAway(t *testing.T) {
	t.Parallel()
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
	if got, err := away(); err != nil || !slices.Equal(got, []string{"was", "~/alice/shed"}) {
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
