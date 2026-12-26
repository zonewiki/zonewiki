package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/storage"
)

// landRun: a page written into a new folder of a wiki with git (or
// without), landed by alice with Steps stopping it at stopAt ("": none);
// what Land said, the steps it came to, and the hook's commits.
type landRun struct {
	st     *Store
	path   string
	sha    string
	err    error
	steps  []Step
	hooked []Commit
}

func landStopped(t *testing.T, git bool, stopAt Step) *landRun {
	t.Helper()
	var st *Store
	if git {
		st = gitStoreRepo(t)
	} else {
		st = startedStore(t, nil)
	}
	r := &landRun{st: st, path: filepath.Join(st.Cfg.Data, "main", "d", "e", "p.md")}
	st.Committed = func(c Commit) { r.hooked = append(r.hooked, c) }
	st.Steps = func(step Step, l Landing) error {
		r.steps = append(r.steps, step)
		if step == stopAt {
			return errors.New("stopped at " + string(step))
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(r.path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.path, []byte("text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.sha, r.err = st.Land(Landing{User: "alice", Message: "Update p", Paths: []string{r.path}})
	return r
}

// committed: git has the page as written (nothing of it uncommitted).
func (r *landRun) committed(t *testing.T) bool {
	t.Helper()
	out := gitStoreMain(r.st).RunGit("status", "--porcelain", "--untracked-files=all")
	if out.Code != 0 {
		t.Fatalf("git status: %s", out.Stderr)
	}
	return !strings.Contains(out.Stdout, "p.md")
}

// A write stopped at sync or at commit is a failure before git is asked:
// an error, the page on disk uncommitted and alice's draft, no hook; at
// tell git has committed: the commit stands, the draft is forgotten, only
// the hook is skipped and Land says nil with the commit's sha.
func TestLandStoppedAtEachStep(t *testing.T) {
	t.Parallel()
	for _, stop := range []Step{StepSync, StepCommit} {
		r := landStopped(t, true, stop)
		if r.err == nil || r.sha != "" || r.steps[len(r.steps)-1] != stop {
			t.Errorf("stopped at %s: %q, %v after %q", stop, r.sha, r.err, r.steps)
		}
		if r.committed(t) || draftWriterOf(r.st, r.path) != "alice" || len(r.hooked) != 0 {
			t.Errorf("stopped at %s: committed %v, draft of %q, hooked %v", stop, r.committed(t), draftWriterOf(r.st, r.path), r.hooked)
		}
		if b, _ := os.ReadFile(r.path); string(b) != "text\n" {
			t.Errorf("stopped at %s: the page says %q", stop, b)
		}
	}
	r := landStopped(t, true, StepTell)
	if r.err != nil || r.sha == "" || !r.committed(t) || draftWriterOf(r.st, r.path) != "" || len(r.hooked) != 0 {
		t.Errorf("stopped at tell: %q, %v; committed %v, draft of %q, hooked %v", r.sha, r.err, r.committed(t), draftWriterOf(r.st, r.path), r.hooked)
	}
}

// Not stopped: the steps in their order, the commit made and told.
func TestLandGoesThroughTheStepsInOrder(t *testing.T) {
	t.Parallel()
	r := landStopped(t, true, "")
	if r.err != nil || r.sha == "" || !r.committed(t) || !slices.Equal(r.steps, []Step{StepSync, StepCommit, StepTell}) {
		t.Errorf("Land: %q, %v, committed %v, steps %q", r.sha, r.err, r.committed(t), r.steps)
	}
	if len(r.hooked) != 1 || string(r.hooked[0].Sha.ID) != r.sha || r.hooked[0].User != "alice" || !r.hooked[0].Tells {
		t.Errorf("the hook heard %+v, want alice's commit %s, telling", r.hooked, r.sha)
	}
}

// Without git a write comes to the sync step only: a stop there is an
// error; otherwise no commit, sha "" and no error, as Land says.
func TestLandWithoutGitStopsOnlyAtSync(t *testing.T) {
	t.Parallel()
	if r := landStopped(t, false, StepSync); r.err == nil {
		t.Errorf("stopped at sync without git: no error")
	}
	r := landStopped(t, false, "")
	if r.err != nil || r.sha != "" || !slices.Equal(r.steps, []Step{StepSync}) || len(r.hooked) != 0 {
		t.Errorf("without git: %q, %v, steps %q, hooked %v", r.sha, r.err, r.steps, r.hooked)
	}
	if sha, err := r.st.Land(Landing{User: "alice", Message: "Update p", Paths: []string{r.path}}); sha != "" || err != nil {
		t.Errorf("Land without git: %q, %v", sha, err)
	}
}

// With ZONE_SYNC on (Config.Sync), Land syncs a page in place and its folders, those
// the write made among them, up to the store's folder; a sync the disk refuses
// fails the write before git is asked: an error, the draft kept. Not
// parallel: it swaps atomicfile.SyncFile.
func TestLandSyncsTheFoldersBeforeGitIsAsked(t *testing.T) {
	st := gitStoreRepo(t)
	st.Cfg.Sync = true
	var mu sync.Mutex
	var synced, before []string // all of them, and those git was asked after
	fail := false
	setAlone(t, &atomicfile.SyncFile, func(f *os.File) error {
		mu.Lock()
		defer mu.Unlock()
		rel, _ := st.WikiRel(f.Name())
		synced = append(synced, rel)
		if fail {
			return errors.New("the disk refused")
		}
		return nil
	})
	var steps []Step
	st.Steps = func(step Step, l Landing) error {
		if steps = append(steps, step); step == StepCommit {
			before = slices.Sorted(slices.Values(synced))
		}
		return nil
	}
	p := filepath.Join(st.Cfg.Data, "main", "d", "e", "p.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fail = true
	if _, err := st.Land(Landing{User: "alice", Message: "Update p", Paths: []string{p}}); err == nil ||
		slices.Contains(steps, StepCommit) || draftWriterOf(st, p) != "alice" {
		t.Errorf("a refused sync: %v, steps %q, draft of %q", err, steps, draftWriterOf(st, p))
	}
	fail, synced, steps = false, nil, nil
	if sha, err := st.Land(Landing{User: "alice", Message: "Update p", Paths: []string{p}}); err != nil || sha == "" ||
		!slices.Equal(before, []string{"main", "main/.git", "main/.git/zonewiki-saved", "main/d", "main/d/e", "main/d/e/p.md"}) { // the saved note and the page beside the folders
		t.Errorf("Land: %q, %v, synced before git %q", sha, err, before)
	}
}

// With ZONE_SYNC on and no git, Land still syncs the page's folders up to
// the store's folder: a write without history is on disk when it is said done.
func TestLandSyncsTheFoldersWithoutGit(t *testing.T) {
	st := startedStore(t, nil)
	st.Cfg.Sync = true
	synced := storeSyncs(t)
	p := filepath.Join(st.Cfg.Data, "main", "d", "p.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(st.Cfg.Data, "main"), filepath.Join(st.Cfg.Data, "main", "d"), p}
	if _, err := st.Land(Landing{User: "alice", Message: "Update p", Paths: []string{p}}); err != nil || !slices.Equal(slices.Sorted(slices.Values(synced())), want) {
		t.Errorf("Land without git: %v, synced %q, want %q", err, synced(), want)
	}
}

// landWritesStore: a wiki with git whose pages' store is open (OpenPages,
// every name a page's), its steps and the hook's commits noted.
func landWritesStore(t *testing.T) (*Store, *[]Step, *[]Commit) {
	t.Helper()
	return landWritesOn(t, gitStoreRepo(t))
}

// landWritesOn: landWritesStore's pages' store and notes, on st.
func landWritesOn(t *testing.T, st *Store) (*Store, *[]Step, *[]Commit) {
	t.Helper()
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	var steps []Step
	var hooked []Commit
	st.Committed = func(c Commit) { hooked = append(hooked, c) }
	st.Steps = func(step Step, l Landing) error {
		if step != StepTell && st.CommitMu.TryLock() {
			st.CommitMu.Unlock()
			t.Errorf("a Landing with writes at %s: the commit lock not held", step)
		}
		steps = append(steps, step)
		return nil
	}
	return st, &steps, &hooked
}

// A Landing with writes is placed, synced and committed by the git store
// under the commit lock (steps sync and commit inside it), as alice's,
// the hook told of the commit by its full sha; one the store refuses
// (an Expect that doesn't hold) writes and tells nothing.
func TestLandPlacesWritesUnderTheCommitLock(t *testing.T) {
	t.Parallel()
	st, steps, hooked := landWritesStore(t)
	text := "# P\n"
	d, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: "Add p",
		Writes: []storage.Write{{Rel: "main/d/p.md", Text: &text}}, Expect: []storage.Expect{{Rel: "main/d/p.md"}}})
	if err != nil || len(d.Version) != 40 || !slices.Equal(*steps, []Step{StepSync, StepCommit, StepTell}) {
		t.Fatalf("%+v, %v; steps %q", d, err, *steps)
	}
	if len(*hooked) != 1 || (*hooked)[0].Sha.ID != d.Version || (*hooked)[0].User != "alice" || !slices.Equal((*hooked)[0].Changed, []string{"main/d/p.md"}) {
		t.Errorf("the hook heard %+v", *hooked)
	}
	if log := gitStoreMain(st).RunGit("log", "-1", "--format=%an %s"); strings.TrimSpace(log.Stdout) != "alice Add p" {
		t.Errorf("the commit: %q", log.Stdout)
	}
	if _, err := st.LandWrites(context.Background(), Landing{User: "bob", Message: "Add p again",
		Writes: []storage.Write{{Rel: "main/d/p.md", Text: &text}}, Expect: []storage.Expect{{Rel: "main/d/p.md"}}}); !errors.Is(err, storage.ErrChanged) || len(*hooked) != 1 {
		t.Errorf("an Expect that doesn't hold: %v, hooked %d", err, len(*hooked))
	}
}

// Writes are refused where the pages' store isn't open (no name rules to
// hold them to), and beside Paths: nothing written, Placing never called.
func TestLandRefusesWritesItCantJudge(t *testing.T) {
	t.Parallel()
	st := gitStoreRepo(t)
	text := "x"
	placing := 0
	l := Landing{User: "alice", Message: "Add p", Writes: []storage.Write{{Rel: "main/p.md", Text: &text}}, Placing: func() func() { placing++; return nil }}
	if _, err := st.Land(l); err == nil || placing != 0 {
		t.Errorf("writes landed without the pages' store, or Placing called %d times", placing)
	}
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	l.Paths = []string{filepath.Join(st.Cfg.Data, "main", "q.md")}
	l.Draft = true
	if _, err := st.Land(l); err == nil || placing != 0 {
		t.Errorf("a draft landed beside paths, or Placing called %d times", placing)
	}
	if _, err := os.Stat(filepath.Join(st.Cfg.Data, "main/p.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("p.md: %v", err)
	}
	l.Draft, l.Paths = false, []string{filepath.Join(st.Cfg.Data, "..", "q.md")}
	if _, err := st.Land(l); err == nil || placing != 0 {
		t.Errorf("writes landed beside a path outside the wiki, or Placing called %d times", placing)
	}
	l.Paths = nil
	if _, err := st.Land(l); err != nil || placing != 1 {
		t.Errorf("the writes alone: %v, Placing called %d times; want once", err, placing)
	}
}

// Files written above the store (Paths: an import's uploads) beside
// writes go into the writes' commit.
func TestLandCommitsPathsWithItsWrites(t *testing.T) {
	t.Parallel()
	st, _, _ := landWritesStore(t)
	q := filepath.Join(st.Cfg.Data, "main", "q.md")
	if err := os.WriteFile(q, []byte("q\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text := "p\n"
	d, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: "Add p and q", Paths: []string{q},
		Writes: []storage.Write{{Rel: "main/p.md", Text: &text}}, Expect: []storage.Expect{{Rel: "main/p.md"}}})
	if err != nil || !slices.Equal(d.Changed, []string{"main/p.md", "main/q.md"}) {
		t.Errorf("%+v, %v: want p.md and q.md in one commit", d, err)
	}
}

// A deletion git can't be asked about (ls-files fails) is no "nothing to
// commit": Land fails and the file stays alice's draft.
func TestLandFailsWhereGitCantSayWhatItTracks(t *testing.T) {
	st := gitStoreRepo(t)
	p := filepath.Join(st.Cfg.Data, "main", "gone.md")
	if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Land(Landing{User: "alice", Message: "Add gone", Paths: []string{p}}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	deletedHistoryFailingGit(t, "ls-files")
	if _, err := st.Land(Landing{User: "alice", Message: "Delete gone", Paths: []string{p}}); err == nil || draftWriterOf(st, p) != "alice" {
		t.Errorf("a deletion with ls-files failing: %v, draft of %q", err, draftWriterOf(st, p))
	}
}

// A landing the store answers ErrBusy after placing its writes (a step's
// refusal after placing, as if busy) is never handed in again: its writes
// are in place, so the door answers ErrNotCommitted, the write named in
// Written and on disk, after one try.
func TestLandNeverRetriesABusyLandingItPlaced(t *testing.T) {
	t.Parallel()
	st, _, _ := landWritesStore(t)
	tries := 0
	st.Steps = func(step Step, l Landing) error {
		if step == StepCommit {
			tries++
			return fmt.Errorf("refused for now: %w", storage.ErrBusy)
		}
		return nil
	}
	text := "# P\n"
	d, err := st.LandWrites(context.Background(), Landing{User: "alice", Message: "Add p",
		Writes: []storage.Write{{Rel: "main/d/p.md", Text: &text}}, Expect: []storage.Expect{{Rel: "main/d/p.md"}}})
	if tries != 1 || !errors.Is(err, storage.ErrNotCommitted) || errors.Is(err, storage.ErrChanged) || !slices.Equal(d.Written, []string{"main/d/p.md"}) {
		t.Errorf("tries %d, %+v, %v: want one try, ErrNotCommitted, d/p.md written", tries, d, err)
	}
	if b, rerr := os.ReadFile(filepath.Join(st.Cfg.Data, "main", "d", "p.md")); rerr != nil || string(b) != text {
		t.Errorf("d/p.md: %q, %v", b, rerr)
	}
}

// deletedHistoryFailingGit: from here to the test's end git exits 128,
// saying nothing on its standard output, when one of its arguments is one
// of fail, and is itself otherwise. It changes PATH: no t.Parallel().
func deletedHistoryFailingGit(t *testing.T, fail ...string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	script := "#!/bin/sh\nfor a in \"$@\"; do case \"$a\" in"
	for _, f := range fail {
		script += " '" + f + "')"
		script += " echo 'fatal: failing on purpose' >&2; exit 128;;"
	}
	script += " esac; done\nexec " + real + " \"$@\"\n"
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}
