package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/atomicfile"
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
		st = textGitRepo(t)
	} else {
		st = testStore(t, nil)
	}
	r := &landRun{st: st, path: filepath.Join(st.Cfg.Data, "d", "e", "p.md")}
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
	out := r.st.RunGit("status", "--porcelain", "--untracked-files=all")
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
	for _, stop := range []Step{StepSync, StepCommit} {
		r := landStopped(t, true, stop)
		if r.err == nil || r.sha != "" || r.steps[len(r.steps)-1] != stop {
			t.Errorf("stopped at %s: %q, %v after %q", stop, r.sha, r.err, r.steps)
		}
		if r.committed(t) || r.st.DraftAuthor(r.path) != "alice" || len(r.hooked) != 0 {
			t.Errorf("stopped at %s: committed %v, draft of %q, hooked %v", stop, r.committed(t), r.st.DraftAuthor(r.path), r.hooked)
		}
		if b, _ := os.ReadFile(r.path); string(b) != "text\n" {
			t.Errorf("stopped at %s: the page says %q", stop, b)
		}
	}
	r := landStopped(t, true, StepTell)
	if r.err != nil || r.sha == "" || !r.committed(t) || r.st.DraftAuthor(r.path) != "" || len(r.hooked) != 0 {
		t.Errorf("stopped at tell: %q, %v; committed %v, draft of %q, hooked %v", r.sha, r.err, r.committed(t), r.st.DraftAuthor(r.path), r.hooked)
	}
}

// Not stopped: the steps in their order, the commit made and told.
func TestLandGoesThroughTheStepsInOrder(t *testing.T) {
	r := landStopped(t, true, "")
	if r.err != nil || r.sha == "" || !r.committed(t) || !slices.Equal(r.steps, []Step{StepSync, StepCommit, StepTell}) {
		t.Errorf("Land: %q, %v, committed %v, steps %q", r.sha, r.err, r.committed(t), r.steps)
	}
	if len(r.hooked) != 1 || r.hooked[0].Sha != r.sha || r.hooked[0].User != "alice" || !r.hooked[0].Tells {
		t.Errorf("the hook heard %+v, want alice's commit %s, telling", r.hooked, r.sha)
	}
}

// Without git a write comes to the sync step only: a stop there is an
// error; otherwise no commit, sha "" and no error, as Land says.
func TestLandWithoutGitStopsOnlyAtSync(t *testing.T) {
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

// With ZONE_SYNC on (Config.Sync), Land syncs the page's folders, those
// the write made among them, up to the wiki's top; a sync the disk refuses
// fails the write before git is asked: an error, the draft kept. Not
// parallel: it swaps atomicfile.SyncFile.
func TestLandSyncsTheFoldersBeforeGitIsAsked(t *testing.T) {
	st := textGitRepo(t)
	st.Cfg.Sync = true
	var synced []string
	fail := false
	set(t, &atomicfile.SyncFile, func(f *os.File) error {
		rel, _ := st.WikiRel(f.Name())
		synced = append(synced, rel)
		if fail {
			return errors.New("the disk refused")
		}
		return nil
	})
	var steps []Step
	st.Steps = func(step Step, l Landing) error { steps = append(steps, step); return nil }
	p := filepath.Join(st.Cfg.Data, "d", "e", "p.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fail = true
	if _, err := st.Land(Landing{User: "alice", Message: "Update p", Paths: []string{p}}); err == nil ||
		slices.Contains(steps, StepCommit) || st.DraftAuthor(p) != "alice" {
		t.Errorf("a refused sync: %v, steps %q, draft of %q", err, steps, st.DraftAuthor(p))
	}
	fail, synced, steps = false, nil, nil
	if sha, err := st.Land(Landing{User: "alice", Message: "Update p", Paths: []string{p}}); err != nil || sha == "" ||
		!slices.Equal(synced, []string{"d/e", "d", "."}) {
		t.Errorf("Land: %q, %v, synced %q", sha, err, synced)
	}
}

// With ZONE_SYNC on and no git, Land still syncs the page's folders up to
// the wiki's top: a write without history is on disk when it is said done.
func TestLandSyncsTheFoldersWithoutGit(t *testing.T) {
	st := testStore(t, nil)
	st.Cfg.Sync = true
	synced := storeSyncs(t)
	p := filepath.Join(st.Cfg.Data, "d", "p.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("text\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(st.Cfg.Data, "d"), filepath.Clean(st.Cfg.Data)}
	if _, err := st.Land(Landing{User: "alice", Message: "Update p", Paths: []string{p}}); err != nil || !slices.Equal(synced(), want) {
		t.Errorf("Land without git: %v, synced %q, want %q", err, synced(), want)
	}
}
