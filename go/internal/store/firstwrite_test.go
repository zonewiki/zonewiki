package store

import (
	"errors"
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
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// firstWriteStore: a wiki in format 4 taken and scanned (takeFolderStore,
// takeFolderScan: dev, plans and alice's journal listed, the users alice
// and carol), git on where history is (skipped without git), the folders
// dirs made, its pages opened.
func firstWriteStore(t *testing.T, history bool, dirs ...string) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); history && err != nil {
		t.Skip("no git")
	}
	st := takeFolderStore(t, "4\n", history, dirs...)
	if err := takeFolderScan(t, st); err != nil {
		t.Fatal(err)
	}
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	return st
}

// firstWriteLand: rel written with text by alice (LandWrites).
func firstWriteLand(t *testing.T, st *Store, rel, text string) (storage.Landed, error) {
	t.Helper()
	return st.LandWrites(t.Context(), Landing{User: "alice", Message: "Write " + rel, AsksNoRoom: true,
		Writes: []storage.Write{routedText(rel, text)}})
}

// firstWriteGit: git args in the store key's folder of st, its output.
func firstWriteGit(t *testing.T, st *Store, key string, args ...string) string {
	t.Helper()
	return makeRepoGit(t, filepath.Join(st.Cfg.Data, filepath.FromSlash(key)), args...)
}

// firstWriteTmpEmpty: .zone/tmp of st holds nothing (or isn't there).
func firstWriteTmpEmpty(t *testing.T, st *Store) {
	t.Helper()
	es, err := os.ReadDir(st.StatePath("tmp"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	if len(es) > 0 {
		t.Errorf(".zone/tmp holds %v, want nothing", es)
	}
}

// A write to a listed store the table lacks makes its repository (the
// space's first commit, its key in the trailer), puts the key in the
// table and lands in it, the user's folder made on the way.
func TestFirstWriteMakesRepoAndLands(t *testing.T) {
	st := firstWriteStore(t, true)
	d, err := firstWriteLand(t, st, "~/alice/journal/p.md", "# p\n")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(takeFolderKeys(st), "~/alice/journal") {
		t.Errorf("keys %q, want ~/alice/journal", takeFolderKeys(st))
	}
	if got := firstWriteGit(t, st, "~/alice/journal", "rev-parse", "HEAD"); got != string(d.Version) || got == "" {
		t.Errorf("HEAD %q, landed %q", got, d.Version)
	}
	if got := firstWriteGit(t, st, "~/alice/journal", "log", "--format=%B", "HEAD~1"); !strings.Contains(got, history.SpaceTrailerKey+": ~/alice/journal") {
		t.Errorf("first commit %q, want the space's trailer", got)
	}
	if got := firstWriteGit(t, st, "~/alice/journal", "ls-tree", "-r", "--name-only", "HEAD"); got != ".gitignore\np.md" {
		t.Errorf("committed %q", got)
	}
	if none, err := st.NoRepository("~/alice/journal"); none || err != nil {
		t.Errorf("NoRepository: %v, %v", none, err)
	}
	firstWriteTmpEmpty(t, st)
}

// A write to a store the registry doesn't list is refused as before
// (no repository keeps its rel), and nothing is made: no folder, no temp
// folder, no key.
func TestFirstWriteUnlistedRefusedNothingMade(t *testing.T) {
	st := firstWriteStore(t, true)
	for _, rel := range []string{"ops/p.md", "~/bob/home/p.md", "~/alice/notes/p.md"} {
		_, err := firstWriteLand(t, st, rel, "x\n")
		if err == nil || !strings.Contains(err.Error(), "no repository of the wiki keeps it") {
			t.Errorf("%s: %v, want refused as no store's", rel, err)
		}
		if _, err := os.Lstat(filepath.Join(st.Cfg.Data, filepath.FromSlash(filepath.Dir(rel)))); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: its folder is there: %v", rel, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "~", "bob")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("bob's folder is there: %v", err)
	}
	firstWriteTmpEmpty(t, st)
	if keys := takeFolderKeys(st); len(keys) != 0 {
		t.Errorf("keys %q, want none", keys)
	}
}

// A write stopped before the made repository is renamed into place
// leaves no folder there and no key; the next write makes it.
func TestFirstWriteStopBeforeRenameLeavesNoFolder(t *testing.T) {
	st := firstWriteStore(t, true)
	stop := errors.New("stopped")
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore {
			return stop
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); !errors.Is(err, stop) {
		t.Fatalf("err %v, want the stop", err)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("plans is there after the stop: %v", err)
	}
	if slices.Contains(takeFolderKeys(st), "plans") {
		t.Error("plans is a key after the stop")
	}
	firstWriteTmpEmpty(t, st)
	st.Steps = nil
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatalf("the next write: %v", err)
	}
}

// Two writes at once to one store the table lacks make one repository:
// both land in it, one after its first commit.
func TestFirstWriteTwiceMakesOne(t *testing.T) {
	st := firstWriteStore(t, true)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = firstWriteLand(t, st, "dev/p"+string(rune('a'+i))+".md", "x\n")
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("write %d: %v", i, err)
		}
	}
	if got := firstWriteGit(t, st, "dev", "rev-list", "--count", "HEAD"); got != "3" {
		t.Errorf("%s commits, want the first and two writes", got)
	}
	if got := firstWriteGit(t, st, "dev", "log", "--format=%s", "--grep="+history.SpaceTrailerKey); got == "" || strings.Count(got, "\n") != 0 {
		t.Errorf("first commits %q, want one", got)
	}
	firstWriteTmpEmpty(t, st)
}

// A sequence across stores whose part lies in a listed store the table
// lacks makes it before it is cut, and lands each part.
func TestFirstWriteSequencePart(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "dev/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", AsksNoRoom: true,
		Writes: []storage.Write{{Rel: "dev/p.md"}, routedText("~/alice/journal/p.md", "# p\n")}}, sequenceSays(SequenceMove))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Parts) != 2 {
		t.Errorf("%d parts, want 2", len(s.Parts))
	}
	if got := firstWriteGit(t, st, "~/alice/journal", "ls-tree", "-r", "--name-only", "HEAD"); got != ".gitignore\np.md" {
		t.Errorf("journal holds %q", got)
	}
	if !slices.Contains(takeFolderKeys(st), "~/alice/journal") {
		t.Errorf("keys %q", takeFolderKeys(st))
	}
}

// Without git the first write makes the store's folder alone (its
// .gitignore, no repository) and lands in it.
func TestFirstWriteWithoutGitMakesFolder(t *testing.T) {
	st := firstWriteStore(t, false)
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(st.Cfg.Data, "plans", "p.md")); err != nil || string(b) != "x\n" {
		t.Errorf("p.md %q, %v", b, err)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans", ".git")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(".git: %v, want none", err)
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans", ".gitignore")); err != nil {
		t.Errorf(".gitignore: %v", err)
	}
	firstWriteTmpEmpty(t, st)
}

// A folder at a listed store's place that came after the scan is never
// renamed over: judged as the scan judges it, a folder without a
// repository is a store that can't be opened, the write refused with
// why and the folder left as it was.
func TestFirstWriteFolderThereNotRenamedOver(t *testing.T) {
	st := firstWriteStore(t, true)
	mine := filepath.Join(st.Cfg.Data, "plans", "mine.md")
	if err := os.MkdirAll(filepath.Dir(mine), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mine, []byte("mine\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil || !strings.Contains(err.Error(), "has no repository in its folder") {
		t.Errorf("err %v, want why plans can't be opened", err)
	}
	es, err := os.ReadDir(filepath.Dir(mine))
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 || es[0].Name() != "mine.md" {
		t.Errorf("plans holds %v, want mine.md alone", es)
	}
	firstWriteTmpEmpty(t, st)
}

// A landing across stores refused as one of them keeps no history
// (acrossKeepsHistory) makes no store for the listed space it reaches
// first: no folder, no key.
func TestFirstWriteAcrossWithoutHistoryMakesNothing(t *testing.T) {
	st := firstWriteStore(t, false, "main")
	_, err := st.LandSequence(t.Context(), Landing{User: "alice", Message: "Both", AsksNoRoom: true,
		Writes: []storage.Write{routedText("main/p.md", "# p\n"), routedText("~/alice/journal/p.md", "# p\n")}}, sequenceIntentMoveSays())
	if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict {
		t.Fatalf("%v, want refused as keeping no history", err)
	}
	if slices.Contains(takeFolderKeys(st), "~/alice/journal") {
		t.Error("the refused landing's store is in the table")
	}
	for _, rel := range []string{"~/alice/journal", "main/p.md"} {
		if _, err := os.Lstat(filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: %v, want nothing there", rel, err)
		}
	}
}

// firstWriteFile: text written at rel in st's folder (its folders made),
// its path.
func firstWriteFile(t *testing.T, st *Store, rel, text string) string {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	return p
}

// A landing whose files on disk (Paths) lie in a listed space not made
// yet is refused before anything is made, with or without writes beside
// them: the space's first write is a page's. Nothing at its place, no
// key, nothing in .zone/tmp.
func TestFirstWriteWithPathsRefused(t *testing.T) {
	for _, c := range []struct {
		name   string
		writes []storage.Write
	}{{"writes and paths", []storage.Write{routedText("~/alice/journal/p.md", "# p\n")}}, {"paths alone", nil}} {
		t.Run(c.name, func(t *testing.T) {
			st := firstWriteStore(t, true)
			q := filepath.Join(st.Cfg.Data, "~", "alice", "journal", "q.md") // removed: not on disk
			_, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Write p, remove q", AsksNoRoom: true,
				Writes: c.writes, Paths: []string{q}})
			if err == nil || !strings.Contains(err.Error(), "isn't made yet") || !strings.Contains(err.Error(), "write a page there first") {
				t.Errorf("err %v, want the space's repository isn't made yet", err)
			}
			if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "~", "alice", "journal")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the journal's folder is there: %v", err)
			}
			if slices.Contains(takeFolderKeys(st), "~/alice/journal") {
				t.Error("~/alice/journal is a key")
			}
			firstWriteTmpEmpty(t, st)
		})
	}
}

// A landing with files on disk (Paths) in a store made already lands
// them beside its writes.
func TestFirstWriteWithPathsInAMadeStoreLands(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "plans/p.md", "# p\n"); err != nil {
		t.Fatal(err)
	}
	q := firstWriteFile(t, st, "plans/q.md", "# q\n")
	if _, err := st.LandWrites(t.Context(), Landing{User: "alice", Message: "Write r and q", AsksNoRoom: true,
		Writes: []storage.Write{routedText("plans/r.md", "# r\n")}, Paths: []string{q}}); err != nil {
		t.Fatal(err)
	}
	if got := firstWriteGit(t, st, "plans", "ls-tree", "-r", "--name-only", "HEAD"); got != ".gitignore\np.md\nq.md\nr.md" {
		t.Errorf("committed %q", got)
	}
}

// A space removed while its first write makes its repository (the make
// held at stepMakeStore) is refused: no key, no folder at its place.
func TestFirstWriteSpaceRemovedMeanwhile(t *testing.T) {
	st := firstWriteStore(t, true)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore {
			if err := os.Remove(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("plans")))); err != nil {
				t.Error(err)
			}
			st.StartSettings(st.Settings())
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil {
		t.Error("landed in a space removed meanwhile")
	}
	if slices.Contains(takeFolderKeys(st), "plans") {
		t.Error("plans is a key")
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("plans is there: %v", err)
	}
	firstWriteTmpEmpty(t, st)
}

// A space removed after its repository is in place and before its key
// goes into the table (the sync step held) leaves no key.
func TestFirstWriteSpaceRemovedBeforeTheKey(t *testing.T) {
	st := firstWriteStore(t, true)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepSyncStore {
			if err := os.Remove(filepath.Join(st.Cfg.Data, filepath.FromSlash(people.SpaceFileName("plans")))); err != nil {
				t.Error(err)
			}
			st.StartSettings(st.Settings())
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil {
		t.Error("landed in a space removed meanwhile")
	}
	if slices.Contains(takeFolderKeys(st), "plans") {
		t.Error("plans is a key")
	}
}

// The store made on a first write has the mode every store folder has
// (0777 under the process's umask), not a temp folder's 0700.
func TestFirstWriteFolderMode(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(st.Cfg.Data, "mine")
	if err := os.Mkdir(mine, 0o777); err != nil {
		t.Fatal(err)
	}
	want, err := os.Stat(mine)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.Stat(filepath.Join(st.Cfg.Data, "plans"))
	if err != nil {
		t.Fatal(err)
	}
	if got.Mode().Perm() != want.Mode().Perm() {
		t.Errorf("plans has mode %v, a folder made with 0777 %v", got.Mode().Perm(), want.Mode().Perm())
	}
}

// A folder with a repository at a listed place that came after the scan,
// on the list of those Zonewiki made, is taken as the scan takes it: a
// key, the write lands in it.
func TestFirstWriteRepoThereTaken(t *testing.T) {
	st := firstWriteStore(t, true)
	dir := filepath.Join(st.Cfg.Data, "plans")
	if _, err := MakeSpaceRepo(dir, "plans", time.Now().Unix(), makeRepoRun(dir)); err != nil {
		t.Fatal(err)
	}
	reposListedIn(t, st.Cfg.Data, "plans")
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatal(err)
	}
	if got := firstWriteGit(t, st, "plans", "rev-list", "--count", "HEAD"); got != "2" {
		t.Errorf("%s commits, want the first and the write", got)
	}
}

// A file at a listed store's place is no store: the write refused, the
// file left as it was.
func TestFirstWriteFileThereRefused(t *testing.T) {
	st := firstWriteStore(t, true)
	p := firstWriteFile(t, st, "plans", "mine\n")
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil || !strings.Contains(err.Error(), "is no folder") {
		t.Errorf("err %v, want plans is no folder", err)
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != "mine\n" {
		t.Errorf("plans %q, %v", b, err)
	}
	firstWriteTmpEmpty(t, st)
}

// A folder that comes at the place while the repository is made (at
// stepMakeStore) is never renamed over: refused, the folder as it was.
func TestFirstWriteFolderCameMeanwhile(t *testing.T) {
	st := firstWriteStore(t, true)
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore {
			firstWriteFile(t, st, "plans/mine.md", "mine\n")
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err == nil || !strings.Contains(err.Error(), "came while it was made") {
		t.Errorf("err %v, want refused as come meanwhile", err)
	}
	if es, err := os.ReadDir(filepath.Join(st.Cfg.Data, "plans")); err != nil || len(es) != 1 {
		t.Errorf("plans holds %v, %v; want mine.md alone", es, err)
	}
	firstWriteTmpEmpty(t, st)
}

// A sync that fails after the rename (stepSyncStore) refuses the write
// and leaves the repository at its place, its key not in the table; the
// next write takes it as the scan would and lands.
func TestFirstWriteSyncFailsAfterRename(t *testing.T) {
	st := firstWriteStore(t, true)
	stop := errors.New("sync fails")
	st.Steps = func(step Step, _ Landing) error {
		if step == stepSyncStore {
			return stop
		}
		return nil
	}
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); !errors.Is(err, stop) {
		t.Fatalf("err %v, want the sync's", err)
	}
	if slices.Contains(takeFolderKeys(st), "plans") {
		t.Error("plans is a key after the failed sync")
	}
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans", ".git")); err != nil {
		t.Errorf("plans/.git: %v", err)
	}
	firstWriteTmpEmpty(t, st)
	st.Steps = nil
	if _, err := firstWriteLand(t, st, "plans/p.md", "x\n"); err != nil {
		t.Fatalf("the next write: %v", err)
	}
}

// A first write of a key an adopt's journal names in its switch is
// refused, and one beside a journal that can't be read too (design-8
// F2: its folder may lie in the archive): nothing is made. A journal of
// another key, or in its stage, makes no difference.
func TestFirstWriteAdoptSwitchKeyRefused(t *testing.T) {
	for _, c := range []struct{ journal, want string }{
		{`{"key":"~/alice/journal","step":"switch"}`, "cut off in its switch"},
		{"{", "can't be read"},
		{`{"key":"plans","step":"switch"}`, ""},
		{`{"key":"~/alice/journal","step":"stage"}`, ""},
	} {
		st := firstWriteStore(t, true)
		firstWriteFile(t, st, ".zone/"+AdoptJournalName, c.journal)
		_, err := firstWriteLand(t, st, "~/alice/journal/p.md", "# p\n")
		if c.want == "" {
			if err != nil {
				t.Errorf("beside %s: %v, want landed", c.journal, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("beside %s: %v, want refused as %q", c.journal, err, c.want)
		}
		if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "~", "alice", "journal")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("beside %s: the folder is there: %v", c.journal, err)
		}
		firstWriteTmpEmpty(t, st)
	}
}

// A first write waits with its check and rename while the settings lock
// is held exclusively (adopt from A7 to A13, design-8 S6): a folder put
// at the key's place meanwhile, as adopt's switch puts its repository,
// is never renamed over and refuses the write once the lock is let go.
func TestFirstWriteAdoptWaitsForSettingsLock(t *testing.T) {
	st := firstWriteStore(t, true)
	h, err := st.LockSettings()
	if err != nil {
		t.Fatal(err)
	}
	made := make(chan struct{})
	st.Steps = func(step Step, _ Landing) error {
		if step == stepMakeStore {
			close(made)
		}
		return nil
	}
	done := make(chan error, 1)
	go func() {
		_, err := firstWriteLand(t, st, "plans/p.md", "x\n")
		done <- err
	}()
	<-made
	time.Sleep(200 * time.Millisecond)
	if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "plans")); !errors.Is(err, fs.ErrNotExist) {
		h.Unlock()
		t.Fatalf("plans is there while the settings lock is held: %v", err)
	}
	firstWriteFile(t, st, "plans/adopted.md", "adopted\n")
	h.Unlock()
	if err := <-done; err == nil || !strings.Contains(err.Error(), "came while it was made") {
		t.Errorf("err %v, want refused as come meanwhile", err)
	}
	if es, err := os.ReadDir(filepath.Join(st.Cfg.Data, "plans")); err != nil || len(es) != 1 {
		t.Errorf("plans holds %v, %v; want adopted.md alone", es, err)
	}
}
