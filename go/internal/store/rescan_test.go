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
	"zonewiki/internal/people"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// rescanSpacesChanged: the spaces' files of st read again from its
// folder and put in effect as a reload puts them (BetweenRequests, so
// tookSettings runs); the log meanwhile.
func rescanSpacesChanged(t *testing.T, st *Store) string {
	t.Helper()
	old := st.Settings()
	s := old.WithSpaceBook(people.LoadSpaceBook(st.StatePath(people.SpaceFilesDir), old.Spaces()))
	return finishStderr(t, func() { st.BetweenRequests(s) })
}

// rescanRules: every name a page, for the reads of these tests.
var rescanRules = storage.NameRules{Page: func(string) bool { return true }}

// A space made by a command from outside (its file and its repository
// there, the settings reloaded) is a key once the change is in effect:
// tookSettings rescans (F7).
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
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("ops"))), []byte("title = Ops\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	rescanSpacesChanged(t, st)
	if keys := takeFolderKeys(st); !slices.Contains(keys, "ops") || !slices.Contains(keys, "dev") {
		t.Errorf("keys after the reload %v, want ops and dev among them", keys)
	}
}

// A space ended (its file gone, the settings reloaded): its store is no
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

// A rescan that fails while the wiki serves keeps the table it had and
// says why in the log: never no stores.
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
	st := takeFolderStore(t, "4\n", true, "main/.git", "plans/.git")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	gen, data := st.scanBegins()
	keys, unopenable, _, err := st.storesOnDisk(data, st.Settings())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(st.Cfg.Data, "plans")
	if why := st.unopenableInPlace("plans", dir); why == nil {
		t.Fatal("no mark")
	}
	if err := st.scanPut(gen, keys, unopenable, nil); err == nil {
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
	for _, kv := range [][2]string{{"user.name", "Zonewiki"}, {"user.email", "zonewiki@localhost"}} {
		if out, err := exec.Command("git", "-C", plans, "config", kv[0], kv[1]).CombinedOutput(); err != nil {
			t.Fatalf("git config: %v %s", err, out)
		}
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
	out, err := exec.Command("git", "-C", plans, "log", "--format=%s", "--", "q.md").CombinedOutput()
	if err != nil || !strings.Contains(string(out), "Write") {
		t.Errorf("q.md not committed in plans: %v %s", err, out)
	}
}

// Pages opened before the start (their router) answer that they are
// closed once the start finds a store's .git gone: never the page, nor
// "not there".
func TestRescanRouterHeldFromBeforeStartRefused(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "4\n", true, "plans/.git")
	writePage(t, st, "plans/p.md")
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	held := st.OpenPages(rescanRules)
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, "plans", ".git")); err != nil {
		t.Fatal(err)
	}
	atStartStores(t, st)
	if _, _, err := held.Read(context.Background(), "plans/p"); !errors.Is(err, router.ErrClosed) {
		t.Errorf("Read on pages held from before the start: %v, want router.ErrClosed", err)
	}
}

// The start's folder check goes on past a store that can't be opened
// (P7 a): its folder, without a repository inside another one's working
// tree, isn't the start's refusal, as no repository is made there.
func TestRescanFolderCheckSkipsUnopenable(t *testing.T) {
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

// A wiki kept whole whose spaces' folders hold repositories of their own
// (a formatted wiki whose format file was taken back to 3 by hand) gets
// no repository at its root over them: GitSetup refuses.
func TestRescanRootInitRefusedOverSpacesRepositories(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "3\n", true)
	if out, err := exec.Command("git", "init", "-q", filepath.Join(st.Cfg.Data, "dev")).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Fatal(err)
	}
	if err := st.GitSetup(); err == nil || !strings.Contains(err.Error(), "dev") {
		t.Errorf("GitSetup: %v, want a refusal naming dev", err)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, ".git")); err == nil {
		t.Error("GitSetup made a repository at the root over dev's")
	}
}

// A folder whose format was cut off in its switch, or one in format 3
// beside the switch's archive, isn't taken: its error, and the table
// refuses every read.
func TestRescanTakeFolderRefusesFormatCutOff(t *testing.T) {
	for _, c := range []struct{ name, format, file, text string }{
		{"journal says switch", "4\n", ".zone/" + FormatJournalName, `{"step":"switch"}`},
		{"format 3 beside the archive", "3\n", ".zone/" + FormatArchiveDirName + "/x", "x"},
	} {
		st := takeFolderStore(t, c.format, true, "main/.git")
		p := filepath.Join(st.Cfg.Data, filepath.FromSlash(c.file))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c.text), 0o666); err != nil {
			t.Fatal(err)
		}
		want := FormatCutOffIn(st.Cfg.Data)
		if want == nil {
			t.Fatalf("%s: FormatCutOffIn nil", c.name)
		}
		if err := st.TakeFolder(st.Cfg); err == nil || err.Error() != want.Error() {
			t.Errorf("%s: TakeFolder %v, want %v", c.name, err, want)
		}
		if _, _, err := st.OpenPages(rescanRules).Read(context.Background(), "main/home"); err == nil {
			t.Errorf("%s: Read on a folder not taken: nil error", c.name)
		}
	}
}
