package store

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// rescanSpacesChanged: the spaces' files of st read again from its
// folder and put in effect as a reload puts them (PutInEffect); the log meanwhile.
func rescanSpacesChanged(t *testing.T, st *Store) string {
	t.Helper()
	old := st.Settings()
	s := old.WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), old.Spaces()))
	return finishStderr(t, func() { st.PutInEffect(s)() })
}

// rescanRules: every name a page, for the reads of these tests.
var rescanRules = storage.NameRules{Page: func(string) bool { return true }}

// A space made by a command from outside (its file and its repository
// there, the settings reloaded) is a key once the change is in effect:
// PutInEffect rescans (F7).
func TestRescanOnSettingsTaken(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(takeFolderKeys(st), "ops") {
		t.Fatal("ops a key before it was made")
	}
	if err := os.MkdirAll(filepath.Join(st.Cfg.Data, "ops", ".git"), 0o777); err != nil {
		t.Fatal(err)
	}
	reposListedIn(t, st.Cfg.Data, "ops")
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("ops"))), []byte("title = Ops\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	rescanSpacesChanged(t, st)
	if keys := takeFolderKeys(st); !slices.Contains(keys, "ops") || !slices.Contains(keys, "dev") {
		t.Errorf("keys after the reload %v, want ops and dev among them", keys)
	}
}

// A space closed (its file gone, the settings reloaded): its store is no
// key from then on, its folder left as it is.
func TestRescanAfterSpaceEnded(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(takeFolderKeys(st), "dev") {
		t.Fatal("dev no key before it ended")
	}
	if err := os.Remove(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("dev")))); err != nil {
		t.Fatal(err)
	}
	log := rescanSpacesChanged(t, st)
	if slices.Contains(takeFolderKeys(st), "dev") {
		t.Errorf("dev still a key after its space ended: %v", takeFolderKeys(st))
	}
	if !strings.Contains(log, "no one's") {
		t.Errorf("log %q, want dev's repository said to be no one's", log)
	}
	if _, err := os.Stat(filepath.Join(st.Cfg.Data, "dev", ".git")); err != nil {
		t.Errorf("dev's repository: %v", err)
	}
}

// A rescan where a listed store's folder fails (dev's, now a file) while
// the wiki serves keeps that store as it was, adds no store newly listed
// without a folder (ops), and says why in the log: never no stores.
func TestRescanFailureKeepsTable(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	before := takeFolderKeys(st)
	dev := filepath.Join(st.Cfg.Data, "dev")
	if err := os.RemoveAll(dev); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dev, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("ops"))), []byte("title = Ops\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	log := rescanSpacesChanged(t, st)
	if after := takeFolderKeys(st); !slices.Equal(after, before) {
		t.Errorf("keys after a failed rescan %v, want %v as before", after, before)
	}
	if err := st.tableErr(); err != nil {
		t.Errorf("the table refuses after a failed rescan: %v", err)
	}
	if !strings.Contains(log, "is no folder") || !strings.Contains(log, "kept as") {
		t.Errorf("log %q, want the rescan's error and the table kept", log)
	}
}

// A scan begun before GitSetup found a store's .git gone (its table read
// with the store openable) puts nothing back over the mark: the store
// stays unopenable until a scan begun after finds its repository.
func TestRescanBegunBeforeMarkLeavesIt(t *testing.T) {
	t.Parallel()
	st := takeFolderStore(t, "4\n", true, "main/.git", "plans/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	at, _ := st.scanBegins()
	read := storesOnDisk(at, st.Settings())
	if read.failed != nil {
		t.Fatal(read.failed)
	}
	dir := filepath.Join(st.Cfg.Data, "plans")
	if err := st.unopenableInPlace("plans", dir); err != nil || st.unopenableErr("plans") == nil {
		t.Fatalf("no mark, or the start would stop at it: %v", err)
	}
	if err := st.scanPut(at, read); err == nil {
		t.Error("a scan begun before the mark put its table: nil error")
	}
	if err := st.unopenableErr("plans"); err == nil {
		t.Error("plans openable again after a scan begun before its mark")
	}
}

// A store GitSetup found without its repository comes back once a rescan
// finds its .git again: read, and a write committed there.
func TestRescanFindsGitAgainReopens(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "4\n", true, "plans")
	writePage(t, st, "plans/p.md")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	atStartStores(t, st)
	atStartStoresRefused(t, st, "plans", "before its .git came back")
	plans := filepath.Join(st.Cfg.Data, "plans")
	if out, err := exec.Command("git", "init", "-q", plans).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	makeRepoGit(t, plans, "-c", "user.name=x", "-c", "user.email=x@x", "commit", "-q", "--allow-empty", "-m", "first")
	reposListedIn(t, st.Cfg.Data, "plans")
	rescanNoGitIdentity(t)
	lock := filepath.Join(plans, ".git", "index.lock") // a stopped git's, stale
	if err := os.WriteFile(lock, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(lock, time.Now().Add(-2*time.Minute), time.Now().Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := st.scanStores(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.OpenPages(rescanRules).Read(context.Background(), "plans/p"); err != nil {
		t.Fatalf("Read after .git came back: %v", err)
	}
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Write", AsksNoRoom: true,
		Writes: []storage.Write{routedText("plans/q.md", "x\n")}}); err != nil {
		t.Fatalf("write after .git came back: %v", err)
	}
	out, err := exec.Command("git", "-C", plans, "log", "--format=%s|%cn <%ce>", "--", "q.md").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Write|Zonewiki <zonewiki@localhost>") {
		t.Errorf("q.md not committed in plans by Zonewiki: %v %s", err, out)
	}
}

// rescanNoGitIdentity: git run by the test and the store finds no
// identity of the host's or the test run's: no global or system config,
// no committer in the environment.
func rescanNoGitIdentity(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	empty := filepath.Join(home, "gitconfig")
	if err := os.WriteFile(empty, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"HOME": home, "XDG_CONFIG_HOME": home, "GIT_CONFIG_GLOBAL": empty,
		"GIT_CONFIG_NOSYSTEM": "1"} {
		t.Setenv(k, v)
	}
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "GIT_COMMITTER_NAME", "GIT_COMMITTER_EMAIL", "EMAIL"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
}

// A scan read by the settings before a user was removed, put after the
// rescan of that change: it puts nothing (gen), the table is the newer
// one's, and the removed user's stores don't come back.
func TestRescanOlderPutAfterNewerRefused(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "~/carol/home/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(takeFolderKeys(st), "~/carol/home") {
		t.Fatalf("carol's store no key before: %v", takeFolderKeys(st))
	}
	at, _ := st.scanBegins()
	older := storesOnDisk(at, st.Settings())
	finishStderr(t, func() { st.PutInEffect(st.Settings().WithUsers(map[string]*User{"alice": {Name: "alice"}}))() })
	if err := st.scanPut(at, older); err == nil {
		t.Error("the older scan put its table after the newer one's: nil error")
	}
	if keys := takeFolderKeys(st); slices.Contains(keys, "~/carol/home") || !slices.Contains(keys, "main") {
		t.Errorf("keys after both scans %v, want main and none of carol's (removed)", keys)
	}
}

// A removed user's store whose .git can't be looked at leaves the table
// all the same: whether it is listed is told before any look at .git.
func TestRescanRemovedUnreadableGitLeaves(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "~/carol/home/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(st.Cfg.Data, "~", "carol", "home")
	if err := os.Chmod(home, 0o200); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(home, 0o777) })
	if _, err := os.Stat(filepath.Join(home, ".git")); err == nil {
		t.Skip("a folder without search permission is read here (root with CAP_DAC_OVERRIDE)")
	}
	finishStderr(t, func() { st.PutInEffect(st.Settings().WithUsers(map[string]*User{"alice": {Name: "alice"}}))() })
	if keys := takeFolderKeys(st); slices.Contains(keys, "~/carol/home") {
		t.Errorf("keys after carol was removed %v, want none of hers though her .git can't be looked at", keys)
	}
}

// A rescan where one listed folder fails (dev's, now a file) and a space
// ended (plans) in the same change: plans' store leaves the table, dev's
// keeps what it had, main is served, and the log says which failed.
func TestRescanFailedFolderStillDropsEnded(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git", "plans/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	dev := filepath.Join(st.Cfg.Data, "dev")
	if err := os.RemoveAll(dev); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dev, []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("plans")))); err != nil {
		t.Fatal(err)
	}
	log := rescanSpacesChanged(t, st)
	if keys := takeFolderKeys(st); !slices.Equal(keys, []storage.StoreKey{"dev", "main"}) {
		t.Errorf("keys after the rescan %v, want [dev main]: plans ended, dev kept", keys)
	}
	if err := st.tableErr(); err != nil {
		t.Errorf("the table refuses after a rescan with one folder failing: %v", err)
	}
	if !strings.Contains(log, "is no folder") {
		t.Errorf("log %q, want dev's folder said to fail", log)
	}
}

// A rescan where a user's folder can't be listed and another user was
// removed: the removed user's stores leave the table, those of the user
// whose folder fails stay as they were.
func TestRescanUnlistableFolderStillDropsRemoved(t *testing.T) {
	st := takeFolderStore(t, "4\n", true, "main/.git", "~/alice/home/.git", "~/carol/home/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	alice := filepath.Join(st.Cfg.Data, "~", "alice")
	if err := os.Chmod(alice, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(alice, 0o777) })
	if _, err := os.ReadDir(alice); err == nil {
		t.Skip("a folder without permissions is read here (root with CAP_DAC_OVERRIDE)")
	}
	finishStderr(t, func() { st.PutInEffect(st.Settings().WithUsers(map[string]*User{"alice": {Name: "alice"}}))() })
	if keys := takeFolderKeys(st); !slices.Equal(keys, []storage.StoreKey{"main", "~/alice/home"}) {
		t.Errorf("keys after the rescan %v, want [main ~/alice/home]: carol removed, alice's kept", keys)
	}
}

// Pages held from before a rescan that ends a space answer from the
// table as it is now, as ones opened anew: the ended space's page isn't
// there, its folder and all still on disk; a walk the space ends in is
// an error (router.ErrGone), never a list without it.
func TestRescanHeldPagesOfAnEndedSpace(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "4\n", true, "main/.git", "dev/.git")
	writePage(t, st, "dev/p.md")
	writePage(t, st, "main/p.md")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	held := st.OpenPages(rescanRules)
	if err := os.Remove(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("dev")))); err != nil {
		t.Fatal(err)
	}
	ended := false
	err := held.Names(t.Context(), storage.Whole(), func(string) bool {
		if !ended {
			ended = true
			rescanSpacesChanged(t, st)
		}
		return true
	})
	if !ended || !errors.Is(err, router.ErrGone) || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Names while dev ends: %v, want router.ErrGone", err)
	}
	if text, _, err := held.Read(t.Context(), "dev/p"); !errors.Is(err, storage.ErrNotExist) || text != "" {
		t.Errorf("Read on pages held from before the rescan: %q, %v, want storage.ErrNotExist", text, err)
	}
}

// The start's folder check goes on past a store that can't be opened
// (P7 a): its folder, without a repository inside another one's working
// tree, isn't the start's refusal, as no repository is made there.
func TestRescanFolderCheckSkipsUnopenable(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "4\n", true, "plans")
	outer := filepath.Dir(st.Cfg.Data)
	if out, err := exec.Command("git", "init", "-q", outer).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if out, err := exec.Command("git", "init", "-q", filepath.Join(st.Cfg.Data, "main")).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	if err := st.WikiFolderError(); err != nil {
		t.Errorf("WikiFolderError: %v, want nil: plans can't be opened, and the start goes on", err)
	}
}

// A folder whose spaces' folders hold repositories of their own gets none
// at its root over them: the start refuses, whatever the table says.
func TestRescanRootInitRefusedOverSpacesRepositories(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "3\n", true)
	if out, err := exec.Command("git", "init", "-q", filepath.Join(st.Cfg.Data, "dev")).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	st.SplitStores([]storage.StoreKey{""})
	if err := st.WikiFolderError(); err == nil || !strings.Contains(err.Error(), "dev") {
		t.Errorf("WikiFolderError: %v, want a refusal naming dev", err)
	}
	if err := st.GitSetup(); err == nil {
		t.Error("GitSetup went on without a repository")
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, ".git")); err == nil {
		t.Error("GitSetup made a repository at the root over dev's")
	}
}

// A folder whose change of format didn't finish, or one in format 3
// beside the archive a change leaves, isn't taken: its error, and the table
// refuses every read.
func TestRescanTakeFolderRefusesFormatCutOff(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, format, file, text string }{
		{"journal says switch", "4\n", ".zone/" + formatJournalName, `{"step":"switch"}`},
		{"format 3 beside the archive", "3\n", ".zone/" + formatArchiveName + "/x", "x"},
	} {
		st := takeFolderStore(t, c.format, true, "main/.git")
		p := filepath.Join(st.Cfg.Data, filepath.FromSlash(c.file))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c.text), 0o666); err != nil {
			t.Fatal(err)
		}
		_, want := formatUnfinishedIn(st.Cfg.Data)
		if want == nil {
			t.Fatalf("%s: formatUnfinishedIn nil", c.name)
		}
		if err := st.TakeFolder(st.Cfg); err == nil || err.Error() != want.Error() {
			t.Errorf("%s: TakeFolder %v, want %v", c.name, err, want)
		}
		if _, _, err := st.OpenPages(rescanRules).Read(context.Background(), "main/home"); err == nil {
			t.Errorf("%s: Read on a folder not taken: nil error", c.name)
		}
	}
}
