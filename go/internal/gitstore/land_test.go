package gitstore

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// gitLandGit: git run in a test's repository, the pathspec as arguments.
type gitLandGit struct{ repo gitrepo.Repo }

func (g gitLandGit) RunGit(args ...string) gitrepo.Result {
	return g.RunGitEnv(time.Minute, "", nil, args...)
}

func (g gitLandGit) RunGitPaths(paths []string, args ...string) gitrepo.Result {
	return g.RunGit(append(append(args, "--"), paths...)...)
}

func (g gitLandGit) RunGitShares(paths []string, args ...string) gitrepo.Result {
	return g.RunGitPaths(paths, args...)
}

func (g gitLandGit) RunGitEnv(timeout time.Duration, input string, env []string, args ...string) gitrepo.Result {
	return g.repo.Run(context.Background(), gitrepo.Call{Timeout: timeout, Input: input, Env: env}, args...)
}

// gitLandDrafts: the drafts a test's store notes, by rel (the store's own).
type gitLandDrafts = DraftMap

// gitLandStore: a git store over a new repository holding files,
// committed, opened with rules and hooks; its drafts.
func gitLandStore(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) (*Store, *gitLandDrafts) {
	t.Helper()
	st := gitstoreWith(t, rules, files)
	git := gitLandGit{gitrepo.Repo{Dir: st.root}}
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "Zonewiki"}, {"config", "user.email", "z@localhost"},
		{"add", "-A"}, {"commit", "-q", "--allow-empty", "-m", "first"}} {
		if r := git.RunGit(args...); r.Code != 0 {
			t.Fatalf("git %s: %s", args[0], r.Stderr)
		}
	}
	drafts := &gitLandDrafts{}
	st.opts = Options{Hooks: hooks, Git: git, Drafts: drafts, CommitLock: &sync.Mutex{},
		Author: func(user string) string {
			if user == "" {
				return ""
			}
			return user + " <" + user + "@zone>"
		}}
	return st, drafts
}

// The git store holds the store's contract as far as it has the store's
// operations (storagetest's onlyYet): Land's over a repository.
func TestGitstoreHoldsTheStoresContract(t *testing.T) {
	t.Parallel()
	storagetest.RunStore(t, "git", func(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) storage.Pages {
		st, _ := gitLandStore(t, rules, hooks, files)
		return gitContractStore{st}
	}, func(t *testing.T, st storage.Pages, rel string) { gitstoreUnlistable(t, gitContractOf(st), rel) },
		func(t *testing.T, st storage.Pages, rel string) { gitstoreFilesFailing(t, gitContractOf(st), rel) })
}

// gitContractStore: the store the contract runs on, whose placing it may
// fail (storagetest.PlacingFailer: failAt "write").
type gitContractStore struct{ *Store }

// gitContractOf: the git store under st, a gitContractStore.
func gitContractOf(st storage.Pages) *Store { return st.(gitContractStore).Store }

func (s gitContractStore) FailPlacing(rel string) {
	path := filepath.Join(s.root, filepath.FromSlash(rel))
	s.failAt = func(what, p string) error {
		if what == "write" && p == path {
			return errors.New("the disk refused")
		}
		return nil
	}
}

// NoteLanding: each placing (failAt "write") and each barrier's sync
// (failAt "sync") noted from here on (storagetest.TaskLandingNoter).
func (s gitContractStore) NoteLanding() func() []string {
	var mu sync.Mutex
	var noted []string
	s.failAt = func(what, p string) error {
		if what != "write" && what != "sync" {
			return nil
		}
		if what == "write" {
			rel, _ := filepath.Rel(s.root, p)
			what += " " + filepath.ToSlash(rel)
		}
		mu.Lock()
		defer mu.Unlock()
		noted = append(noted, what)
		return nil
	}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(noted)
	}
}

// FoldersBelow: every folder below under on the disk, empty ones too
// (storagetest.TaskLandingFolders); a failed walk one named "error: ...".
func (s gitContractStore) FoldersBelow(under string) []string {
	var out []string
	top := filepath.Join(s.root, filepath.FromSlash(under))
	err := filepath.WalkDir(top, func(p string, e fs.DirEntry, err error) error {
		if err != nil || p == top || !e.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(s.root, p)
		out = append(out, filepath.ToSlash(rel))
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		out = append(out, "error: "+err.Error())
	}
	return out
}

// gitLandFiles: what the wiki's folder holds, but .git: each file's text
// by its rel, each folder as rel + "/".
func gitLandFiles(t *testing.T, st *Store) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(st.root, func(p string, e fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(st.root, p)
		switch {
		case err != nil:
			return err
		case e.Name() == ".git":
			return filepath.SkipDir
		case e.IsDir():
			out[filepath.ToSlash(rel)+"/"] = ""
			return nil
		}
		b, err := os.ReadFile(p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A Landing of three pages whose second placing fails notes no draft
// for what it took back (the files and the folders it made gone, as the
// contract's landAllOrNone holds).
func TestGitstoreLandTakesBackWhatItMade(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n"})
	n := 0
	st.failAt = func(what, _ string) error {
		if n++; what == "write" && n == 2 {
			return errors.New("the disk refused")
		}
		return nil
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/a/x/1.md", Text: storagetest.Text("1")}, {Rel: "main/b/2.md", Text: storagetest.Text("2")}, {Rel: "main/index.md", Text: storagetest.Text("3")},
	}})
	if err == nil || pagefiles.WrittenAnyway(err) || len(d.Written) != 0 {
		t.Errorf("%+v, %v: want the write's error, nothing written", d, err)
	}
	if len(drafts.by) != 0 {
		t.Errorf("drafts noted for nothing written: %v", drafts.by)
	}
}

// An overwrite of two pages whose second placing fails and whose take-back
// of the first fails too: ErrTakeBack (ErrNotCommitted), written anyway
// (not "nothing written"), the first page in Written, uncommitted and alice's draft.
func TestGitstoreLandSaysWhatAFailedTakeBackLeft(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
	st.failAt = func(what, path string) error {
		if what == "back" || filepath.Base(path) == "b.md" {
			return errors.New("the disk refused " + what)
		}
		return nil
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/a.md", Text: storagetest.Text("A2")}, {Rel: "main/b.md", Text: storagetest.Text("B2")},
	}})
	if !errors.Is(err, storage.ErrTakeBack) || !errors.Is(err, storage.ErrNotCommitted) || !pagefiles.WrittenAnyway(err) ||
		!slices.Equal(d.Written, []string{"main/a.md"}) || d.Version != "" {
		t.Errorf("%+v, %v: want ErrTakeBack, not committed, written anyway, a.md written", d, err)
	}
	if gitstoreDraftWriter(drafts, st.root, "main/a.md") != "alice" || gitstoreDraftWriter(drafts, st.root, "main/b.md") != "" {
		t.Errorf("drafts %v: want a.md alice's alone", drafts.by)
	}
	if b, _ := os.ReadFile(filepath.Join(st.root, "main/a.md")); string(b) != "A2" {
		t.Errorf("a.md holds %q", b)
	}
}

// gitLandUnreadable: path made unreadable (mode) for the test's span; the
// test skipped where the mode doesn't keep this process out (root with
// CAP_DAC_OVERRIDE).
func gitLandUnreadable(t *testing.T, path string, mode fs.FileMode) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, info.Mode().Perm()) })
	if _, err := os.ReadFile(filepath.Join(path, "x")); errors.Is(err, fs.ErrPermission) {
		return
	}
	if _, err := os.ReadFile(path); !errors.Is(err, fs.ErrPermission) && !info.IsDir() {
		t.Skip("the mode keeps nobody out here (root?)")
	}
	if info.IsDir() {
		if _, err := os.Lstat(filepath.Join(path, "x")); !errors.Is(err, fs.ErrPermission) {
			t.Skip("the mode keeps nobody out here (root?)")
		}
	}
}

// An Expect whose stat the disk refuses (a folder it may not search,
// taken away while the Landing waits for the lock, its names judged and
// its texts staged) refuses the Landing with that error, not "not
// there": nothing written.
func TestGitstoreLandRefusesAnExpectItCantStat(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n", "main/locked/p.md": "# P\n"})
	release := gitLandHeld(t, st, storage.Landing{User: "alice",
		Writes: []storage.Write{{Rel: "main/index.md", Text: storagetest.Text("x")}}, Expect: []storage.Expect{{Rel: "main/locked/p.md"}}})
	gitLandUnreadable(t, filepath.Join(st.root, "main", "locked"), 0)
	d, err := release()
	if !errors.Is(err, fs.ErrPermission) || len(d.Written) != 0 {
		t.Errorf("%+v, %v: want the stat's error", d, err)
	}
	os.Chmod(filepath.Join(st.root, "main", "locked"), 0o755)
	if now := gitLandFiles(t, st); now["main/index.md"] != "# Home\n" || now["main/locked/p.md"] != "# P\n" {
		t.Errorf("written though refused: %q", now)
	}
}

// An overwrite of a file that can't be read (its mode) needs no read to
// be taken back: the file itself is set aside, so a later write's
// failure gives it back, bytes, mode and inode, and nothing is written.
func TestGitstoreLandRefusesAnOldFileItCantRead(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n", "main/p.md": "# P\n"})
	gitLandUnreadable(t, filepath.Join(st.root, "main/p.md"), 0o200)
	was, err := os.Lstat(filepath.Join(st.root, "main/p.md"))
	if err != nil {
		t.Fatal(err)
	}
	st.failAt = func(what, path string) error {
		if what == "write" && filepath.Base(path) == "index.md" {
			return errors.New("the disk refused")
		}
		return nil
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/p.md", Text: storagetest.Text("y")}, {Rel: "main/index.md", Text: storagetest.Text("x")},
	}})
	if err == nil || pagefiles.WrittenAnyway(err) || len(d.Written) != 0 {
		t.Errorf("%+v, %v: want the write's error, nothing written", d, err)
	}
	if now, err := os.Lstat(filepath.Join(st.root, "main/p.md")); err != nil || !os.SameFile(now, was) || now.Mode() != was.Mode() {
		t.Errorf("p.md after the take-back: %v, %v; want the file it was", now, err)
	}
	os.Chmod(filepath.Join(st.root, "main/p.md"), 0o644)
	if now := gitLandFiles(t, st); now["main/index.md"] != "# Home\n" || now["main/p.md"] != "# P\n" {
		t.Errorf("written though refused: %q", now)
	}
}

// A store opened without git, and not as keeping no history (one opened
// to be read), lands nothing: never a write placed and left uncommitted.
func TestGitstoreLandRefusesWithoutGitOrNoHistory(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"main/index.md": "# Home\n"})
	if d, err := st.Land(context.Background(), storage.Landing{Writes: []storage.Write{{Rel: "main/p.md", Text: storagetest.Text("x")}}}); err == nil || len(d.Written) != 0 {
		t.Errorf("%+v, %v; want refused", d, err)
	}
	if _, err := os.Stat(filepath.Join(st.root, "main/p.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("p.md: %v", err)
	}
	if _, err := LandPaths(&Options{}, st.root, storage.Landing{}, []string{"main/index.md"}); err == nil {
		t.Error("LandPaths without git or NoHistory: no error")
	}
}

// A write through a link on the way (a folder that is a link out of the
// wiki) is a name refused, before anything is staged there.
func TestGitstoreLandRefusesAWriteThroughALink(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n"})
	out := t.TempDir()
	if err := os.Symlink(out, filepath.Join(st.root, "main", "notes")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"main/notes/p.md", "main/notes/deep/q.md"} {
		d, err := st.Land(context.Background(), storage.Landing{Writes: []storage.Write{{Rel: rel, Text: storagetest.Text("x")}}})
		if !errors.Is(err, storage.ErrBadName) || len(d.Written) != 0 {
			t.Errorf("%s: %+v, %v; want ErrBadName", rel, d, err)
		}
	}
	if es, _ := os.ReadDir(out); len(es) != 0 {
		t.Errorf("written through the link: %v", es)
	}
}

// A failed placing gives a changed page its old bytes and moves a moved
// one back: the wiki as it was, nothing committed.
func TestGitstoreLandTakesBackWhatItChangedAndMoved(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n", "main/m.md": "# M\n", "main/b.md": "# B\n"})
	was := gitLandFiles(t, st)
	st.failAt = func(what, path string) error {
		if what == "write" && filepath.Base(path) == "b.md" {
			return errors.New("the disk refused")
		}
		return nil
	}
	_, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/a.md", Text: storagetest.Text("A2")}, {Rel: "main/d/m.md", From: "main/m.md", Text: storagetest.Text("M2")}, {Rel: "main/b.md", Text: storagetest.Text("B2")},
	}})
	if err == nil || pagefiles.WrittenAnyway(err) {
		t.Errorf("%v: want the write's error", err)
	}
	if now := gitLandFiles(t, st); !maps.Equal(now, was) {
		t.Errorf("after the take-back: %q, was %q", now, was)
	}
}

// A stop at the step sync or commit (Hooks.Step) leaves the writes
// placed, uncommitted, in Landed.Written and the writer's drafts; without
// a stop the steps come in their order and the hook hears the version.
func TestGitstoreLandStopsAtItsSteps(t *testing.T) {
	t.Parallel()
	for _, stop := range []storage.Step{storage.StepSync, storage.StepCommit, ""} {
		var steps []storage.Step
		var told []storage.Landed
		hooks := storage.Hooks{
			Landed: func(_ storage.Landing, d storage.Landed) { told = append(told, d) },
			Step: func(s storage.Step, _ storage.Landing) error {
				if steps = append(steps, s); s == stop {
					return errors.New("stopped")
				}
				return nil
			}}
		st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
		st = st.With(Options{Hooks: hooks, Git: st.opts.Git, Drafts: drafts, Sync: true})
		d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{{Rel: "main/n/b.md", Text: storagetest.Text("# B\n")}}})
		switch {
		case stop == "" && (err != nil || len(told) != 1 || told[0].Version != d.Version || !slices.Equal(steps, []storage.Step{storage.StepSync, storage.StepCommit})):
			t.Errorf("no stop: %+v, %v; steps %q, told %+v", d, err, steps, told)
		case stop != "" && (err == nil || !slices.Equal(d.Written, []string{"main/n/b.md"}) || gitstoreDraftWriter(drafts, st.root, "main/n/b.md") != "alice" || len(told) != 0):
			t.Errorf("stopped at %s: %+v, %v; drafts %v, told %+v", stop, d, err, drafts.by, told)
		}
	}
}

// Files written above the store (LandPaths): without history, the hook
// told with no version and the files as changed; with git, committed; a
// stop at sync an error, the files the writer's drafts, whose time a
// second failed commit leaves.
func TestGitstoreLandsPathsWrittenAbove(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
	if err := os.WriteFile(filepath.Join(st.root, "main/b.md"), []byte("# B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var told []storage.Landed
	o := Options{NoHistory: true, Sync: true, Hooks: storage.Hooks{Landed: func(_ storage.Landing, d storage.Landed) { told = append(told, d) }}}
	if d, err := LandPaths(&o, st.root, storage.Landing{Message: "b"}, []string{"main/b.md"}); err != nil || d.Version != "" ||
		len(told) != 1 || !slices.Equal(told[0].Changed, []string{"main/b.md"}) {
		t.Errorf("without history: %+v, %v, told %+v", d, err, told)
	}
	o = st.opts
	o.Hooks.Step = func(s storage.Step, _ storage.Landing) error { return errors.New("stopped at " + string(s)) }
	if _, err := LandPaths(&o, st.root, storage.Landing{User: "bob", Message: "b"}, []string{"main/b.md"}); err == nil || gitstoreDraftWriter(drafts, st.root, "main/b.md") != "bob" {
		t.Errorf("stopped: %v, drafts %v", err, drafts.by)
	}
	since := drafts.All(st.root)["main/b.md"].Since
	if _, err := LandPaths(&o, st.root, storage.Landing{User: "carol", Message: "b"}, []string{"main/b.md"}); err == nil ||
		gitstoreDraftWriter(drafts, st.root, "main/b.md") != "bob" || !drafts.All(st.root)["main/b.md"].Since.Equal(since) {
		t.Errorf("stopped again: %v, drafts %v; want bob's since the first, a failed commit no typing", err, drafts.All(st.root))
	}
	o.Hooks.Step = nil
	if d, err := LandPaths(&o, st.root, storage.Landing{User: "bob", Message: "b"}, []string{"main/b.md", "main/gone.md"}); err != nil || len(d.Version) != 40 ||
		!slices.Equal(d.Changed, []string{"main/b.md"}) || gitstoreDraftWriter(drafts, st.root, "main/b.md") != "" {
		t.Errorf("with git: %+v, %v, drafts %v", d, err, drafts.by)
	}
	if _, err := LandPaths(&o, st.root, storage.Landing{Message: "out"}, []string{"main/../x.md"}); err == nil {
		t.Error("a path outside the wiki: no error")
	}
}

// gitLandAltered: git as inner runs it, each answer as alter makes it of
// the command's arguments.
type gitLandAltered struct {
	inner Git
	alter func(args []string, r gitrepo.Result) gitrepo.Result
}

func (g gitLandAltered) RunGit(args ...string) gitrepo.Result {
	return g.alter(args, g.inner.RunGit(args...))
}

func (g gitLandAltered) RunGitPaths(paths []string, args ...string) gitrepo.Result {
	return g.alter(args, g.inner.RunGitPaths(paths, args...))
}

func (g gitLandAltered) RunGitShares(paths []string, args ...string) gitrepo.Result {
	return g.alter(args, g.inner.RunGitShares(paths, args...))
}

func (g gitLandAltered) RunGitEnv(timeout time.Duration, input string, env []string, args ...string) gitrepo.Result {
	return g.alter(args, g.inner.RunGitEnv(timeout, input, env, args...))
}

// A failure after the writes are placed (a stop at sync or commit, git
// commit refused) says so in its class: ErrNotCommitted, written anyway,
// the writes in Written and the writer's drafts; never a plain error.
func TestGitstoreLandSaysWrittenNotCommittedAfterPlacing(t *testing.T) {
	t.Parallel()
	for _, stop := range []string{string(storage.StepSync), string(storage.StepCommit), "git commit"} {
		st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n"})
		o := st.opts
		o.Hooks.Step = func(s storage.Step, _ storage.Landing) error {
			if string(s) == stop {
				return errors.New("stopped")
			}
			return nil
		}
		o.Git = gitLandAltered{st.opts.Git, func(args []string, r gitrepo.Result) gitrepo.Result {
			if stop == "git commit" && slices.Contains(args, "commit") {
				return gitrepo.Result{Code: 128, Stderr: "index.lock exists"}
			}
			return r
		}}
		d, err := st.With(o).Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{{Rel: "main/n.md", Text: storagetest.Text("N")}}})
		if !errors.Is(err, storage.ErrNotCommitted) || !pagefiles.WrittenAnyway(err) || !slices.Equal(d.Written, []string{"main/n.md"}) ||
			gitstoreDraftWriter(drafts, st.root, "main/n.md") != "alice" || d.Version != "" {
			t.Errorf("%s: %+v, %v; drafts %v: want written, not committed", stop, d, err, drafts.by)
		}
	}
}

// gitLandHeld: st's commit lock held while l lands: Land started, the
// lock held until its texts are staged (a temp in the wiki's top folder)
// and then until the returned release; release hands back what Land did.
func gitLandHeld(t *testing.T, st *Store, l storage.Landing) (release func() (storage.Landed, error)) {
	t.Helper()
	lock := st.opts.lock()
	lock.Lock()
	type result struct {
		d   storage.Landed
		err error
	}
	done := make(chan result, 1)
	go func() {
		d, err := st.Land(context.Background(), l)
		done <- result{d, err}
	}()
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		es, err := os.ReadDir(filepath.Join(st.root, "main"))
		if err != nil || time.Now().After(deadline) {
			lock.Unlock()
			t.Fatalf("never staged: %v", err)
		}
		if slices.ContainsFunc(es, func(e fs.DirEntry) bool { return strings.Contains(e.Name(), ".tmp-") }) {
			break
		}
	}
	release = sync.OnceValues(func() (storage.Landed, error) {
		lock.Unlock()
		r := <-done
		return r.d, r.err
	})
	t.Cleanup(func() { release() })
	return release
}

// The commit lock is held from the Expect checks to the commit: a page
// rewritten while a Landing waits for the lock, its texts staged, refuses
// it (ErrChanged) and stays as rewritten; a Landing that holds finds the
// lock held at its sync and commit.
func TestGitstoreLandHoldsTheLockFromItsExpectsToItsCommit(t *testing.T) {
	t.Parallel()
	var free []storage.Step
	var st *Store
	hooks := storage.Hooks{Step: func(s storage.Step, _ storage.Landing) error {
		if st.opts.CommitLock.TryLock() {
			st.opts.CommitLock.Unlock()
			free = append(free, s)
		}
		return nil
	}}
	st, _ = gitLandStore(t, storagetest.Rules(), hooks, map[string]string{"main/index.md": "# Home\n", "main/p.md": "# P\n"})
	p := filepath.Join(st.root, "main/p.md")
	info, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	l := storage.Landing{User: "alice", Message: "m", Writes: []storage.Write{{Rel: "main/p.md", Text: storagetest.Text("mine")}},
		Expect: []storage.Expect{{Rel: "main/p.md", At: storage.FileStamp(info)}}}
	release := gitLandHeld(t, st, l)
	if b, _ := os.ReadFile(p); string(b) != "# P\n" {
		t.Errorf("placed before the lock: %q", b)
	}
	if err := os.WriteFile(p, []byte("theirs, longer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := release(); !errors.Is(err, storage.ErrChanged) {
		t.Errorf("%v: want ErrChanged", err)
	}
	if b, _ := os.ReadFile(p); string(b) != "theirs, longer\n" {
		t.Errorf("the other write lost: %q", b)
	}
	if info, err = os.Lstat(p); err != nil {
		t.Fatal(err)
	}
	l.Expect[0].At = storage.FileStamp(info)
	if d, err := st.Land(context.Background(), l); err != nil || d.Version == "" || len(free) != 0 {
		t.Errorf("%+v, %v; the lock free at %q", d, err, free)
	}
}

// A move with a new text whose take-back fails elsewhere: Written and the
// drafts name what is left changed, not the move's destination, moved
// back and gone.
func TestGitstoreLandNamesWhatIsLeftAfterAMoveTakenBack(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n", "main/a.md": "# A\n", "main/d.md": "# D\n"})
	st.failAt = func(what, path string) error {
		if what == "back" && filepath.Base(path) == "d.md" || what == "write" && filepath.Base(path) == "e.md" {
			return errors.New("refused " + what)
		}
		return nil
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/b.md", From: "main/a.md", Text: storagetest.Text("B")}, {Rel: "main/d.md", Text: storagetest.Text("D2")}, {Rel: "main/e.md", Text: storagetest.Text("E")},
	}})
	files := gitLandFiles(t, st)
	if _, moved := files["main/b.md"]; !errors.Is(err, storage.ErrTakeBack) || !slices.Equal(d.Written, []string{"main/d.md"}) || moved || files["main/a.md"] != "# A\n" {
		t.Errorf("%+v, %v; files %q: want d.md alone left", d, err, files)
	}
	if all := drafts.All(st.root); len(all) != 1 || all["main/d.md"].Writer() != "alice" {
		t.Errorf("drafts %v: want d.md alice's alone", all)
	}
}

// Git's commit made but named neither by its output nor by git log: the
// hook still hears of it (Version ""), as the commit counts all the same.
func TestGitstoreLandTellsOfACommitGitDidntName(t *testing.T) {
	t.Parallel()
	var told []storage.Landed
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{Landed: func(_ storage.Landing, d storage.Landed) { told = append(told, d) }},
		map[string]string{"main/index.md": "# Home\n"})
	st.opts.Git = gitLandAltered{st.opts.Git, func(args []string, r gitrepo.Result) gitrepo.Result {
		switch {
		case slices.Contains(args, "commit"):
			r.Stdout = ""
		case slices.Contains(args, "log"):
			r.Code = 128
		}
		return r
	}}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{{Rel: "main/n.md", Text: storagetest.Text("N")}}})
	if err != nil || d.Version != "" || len(told) != 1 || !slices.Equal(told[0].Changed, []string{"main/n.md"}) {
		t.Errorf("%+v, %v; told %+v", d, err, told)
	}
}

// The folders a Land makes get the mode the wiki's other writes give them
// (0777 less the umask), so a group-writable wiki's group can write in
// them. Not parallel: the umask is the process's.
func TestGitstoreLandMakesFoldersAsTheWikiDoes(t *testing.T) {
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n"})
	defer syscall.Umask(syscall.Umask(0o002))
	if _, err := st.Land(context.Background(), storage.Landing{Writes: []storage.Write{
		{Rel: "main/n/deep/p.md", Text: storagetest.Text("P")}, {Rel: "main/m/index.md", From: "main/index.md"}}}); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"main/n", "main/n/deep", "main/m"} {
		if info, err := os.Stat(filepath.Join(st.root, dir)); err != nil || info.Mode().Perm() != 0o775 {
			t.Errorf("%s: %v, %v; want 0775", dir, info.Mode(), err)
		}
	}
}

// A move into a folder that is there when its Landing begins, and that an
// empty folder's removal takes away before the lock is its, still lands:
// a move's folders are made under the commit lock, where what removes an
// empty folder holds it too.
func TestGitstoreLandMakesAMovesFolderUnderTheLock(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n", "main/m.md": "# M\n"})
	x := filepath.Join(st.root, "main", "x")
	if err := os.Mkdir(x, 0o777); err != nil {
		t.Fatal(err)
	}
	st.failAt = func(what, path string) error {
		if what == "write" && filepath.Base(path) == "m.md" {
			return os.Remove(x)
		}
		return nil
	}
	if d, err := st.Land(context.Background(), storage.Landing{Writes: []storage.Write{{Rel: "main/x/m.md", From: "main/m.md"}}}); err != nil || d.Version == "" {
		t.Errorf("%+v, %v; want the move landed", d, err)
	}
}

// A take-back that fails on a rel that holds what it held before (a.md
// written with its own bytes) leaves nothing changed: the write's own
// error, nothing written, never ErrTakeBack naming nothing.
func TestGitstoreLandTakeBackLeavingNothingChangedSaysNothingWritten(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
	st.failAt = func(what, path string) error {
		if what == "back" || filepath.Base(path) == "b.md" {
			return errors.New("the disk refused " + what)
		}
		return nil
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/a.md", Text: storagetest.Text("# A\n")}, {Rel: "main/b.md", Text: storagetest.Text("B2")},
	}})
	if err == nil || errors.Is(err, storage.ErrNotCommitted) || pagefiles.WrittenAnyway(err) || len(d.Written) != 0 {
		t.Errorf("%+v, %v: want the write's error, nothing written", d, err)
	}
	if len(drafts.by) != 0 {
		t.Errorf("drafts noted for nothing changed: %v", drafts.by)
	}
}

// Files written above the store (Also: an import's uploads) go into the
// writes' version; where the writes are refused they are left to the
// caller (no drafts); where a failed take-back leaves writes in place,
// they are alice's drafts with them, never removed.
func TestGitstoreLandCommitsAlsoWithItsWrites(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/a.md": "# A\n", "main/b.md": "# B\n"})
	if err := os.WriteFile(filepath.Join(st.root, "main/up.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	with := st.With(Options{Git: st.opts.Git, Drafts: drafts})
	up := []string{"main/up.png"}
	with.failAt = func(what, path string) error {
		if filepath.Base(path) == "b.md" {
			return errors.New("the disk refused " + what)
		}
		return nil
	}
	two := []storage.Write{{Rel: "main/a.md", Text: storagetest.Text("A2")}, {Rel: "main/b.md", Text: storagetest.Text("B2")}}
	if _, err := with.Land(context.Background(), storage.Landing{User: "alice", Writes: two, Also: up}); err == nil || pagefiles.WrittenAnyway(err) ||
		gitstoreDraftWriter(drafts, st.root, "main/up.png") != "" {
		t.Errorf("taken back whole: %v, drafts %v: want the write's error, nothing noted", err, drafts.by)
	}
	inner := with.failAt
	with.failAt = func(what, path string) error {
		if what == "back" {
			return errors.New("the disk refused back")
		}
		return inner(what, path)
	}
	if _, err := with.Land(context.Background(), storage.Landing{User: "alice", Writes: two, Also: up}); !errors.Is(err, storage.ErrTakeBack) ||
		gitstoreDraftWriter(drafts, st.root, "main/up.png") != "alice" || gitstoreDraftWriter(drafts, st.root, "main/a.md") != "alice" {
		t.Errorf("a take-back that failed: %v, drafts %v: want up.png and a.md alice's", err, drafts.by)
	}
	with.failAt = nil
	d, err := with.Land(context.Background(), storage.Landing{User: "alice", Message: "both", Writes: two[1:], Also: up})
	if err != nil || !slices.Equal(d.Changed, []string{"main/b.md", "main/up.png"}) {
		t.Errorf("%+v, %v: want b.md and up.png in one version", d, err)
	}
}

// SizeOf counts the regular files under a wiki's folder reached by a
// link (followed once), not its own folders at the top nor a link inside
// it; a folder that isn't there or is a file, a folder it can't read and an ended
// context are errors, never 0 or fewer bytes.
func TestSizeOfTheWikisFolder(t *testing.T) {
	dir := t.TempDir()
	wiki := filepath.Join(dir, "wiki")
	for rel, text := range map[string]string{"main/index.md": "12345", layouttest.Uploads(layouttest.Main, "x.png"): "123", ".git/HEAD": "ref", ".zone/config": "secret", "main/notes/.x/y": "12"} {
		p := filepath.Join(wiki, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("main/index.md", filepath.Join(wiki, "main/link.md")); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(wiki, link); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if n, err := SizeOf(ctx, link); err != nil || n != 10 {
		t.Errorf("%d, %v; want 10", n, err)
	}
	if n, err := SizeOf(ctx, filepath.Join(dir, "none")); err == nil {
		t.Errorf("a folder not there: %d, no error", n)
	}
	if n, err := SizeOf(ctx, filepath.Join(wiki, "main/index.md")); !errors.Is(err, syscall.ENOTDIR) {
		t.Errorf("a folder that is a file: %d, %v; want ENOTDIR", n, err)
	}
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if n, err := SizeOf(ended, wiki); !errors.Is(err, context.Canceled) {
		t.Errorf("an ended context: %d, %v", n, err)
	}
	notes := filepath.Join(wiki, "main", "notes")
	if err := os.Chmod(notes, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(notes, 0o755) })
	if n, err := SizeOf(ctx, wiki); err == nil {
		t.Errorf("a folder it can't read: %d, no error", n)
	}
}

// SizeBeside counts what lies in the wiki's folder beside its stores: not
// what is named to it as kept, no history, a folder's in it too, nor
// Zonewiki's own; a folder it can't read is an error.
func TestSizeBesideTheStores(t *testing.T) {
	wiki, ctx := t.TempDir(), context.Background()
	for rel, text := range map[string]string{"main/index.md": "12345", "main/.git/HEAD": "ref", "gone/a.md": "123", "gone/.git/HEAD": "ref",
		"top.md": "12", "guard": "4", ".git/HEAD": "ref", ".zone/config": "secret"} {
		p := filepath.Join(wiki, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	kept := func(rel string) bool { return rel == "main" || rel == "guard" }
	if n, err := SizeBeside(ctx, wiki, kept); err != nil || n != 5 {
		t.Errorf("%d, %v; want 5: gone/a.md and top.md", n, err)
	}
	if n, err := SizeBeside(ctx, filepath.Join(wiki, "none"), kept); err == nil {
		t.Errorf("a folder not there: %d, no error", n)
	}
	gone := filepath.Join(wiki, "gone")
	if err := os.Chmod(gone, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(gone, 0o755) })
	if n, err := SizeBeside(ctx, wiki, kept); err == nil {
		t.Errorf("a folder it can't read: %d, no error", n)
	}
}

// A Body whose folder can't be made (its parent read-only) refuses the
// Landing before the Body is called; the text beside it is not placed
// and the folders made for it are taken away.
func TestGitstoreLandABodyWhoseFolderCantBeMade(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n", "main/locked/a.md": "# A\n"})
	locked := filepath.Join(st.root, "main", "locked")
	if err := os.Chmod(locked, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	was := gitLandFiles(t, st)
	calls := 0
	body := func(w io.Writer) error { calls++; _, err := io.WriteString(w, "x"); return err }
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "Upload", Writes: []storage.Write{
		{Rel: "main/new/p.md", Text: storagetest.Text("# P\n")}, {Rel: "main/locked/sub/x.md", Body: body, Size: 1}}})
	if err == nil || len(d.Written) != 0 || calls != 0 {
		t.Errorf("%+v, %v, Body called %d times; want refused, never called", d, err, calls)
	}
	if now := gitLandFiles(t, st); !maps.Equal(now, was) {
		t.Errorf("the folder holds %q, was %q", now, was)
	}
}

// A MayFail write that fails, over a folder or at its placing, leaves
// what someone else left at its rel out of the commit of the rest: bob's
// uncommitted drafts stay out of alice's commit, out of Changed, and his.
func TestGitstoreLandCommitsNothingAtAFailedMayFailWrite(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n", "main/notes/kept.md": "k"})
	for rel, text := range map[string]string{"main/notes/bobs.md": "bob's draft", "main/b.md": "bob's b"} {
		if err := os.WriteFile(filepath.Join(st.root, filepath.FromSlash(rel)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		drafts.NoteDraft(st.root, rel, "bob", nil)
	}
	st.failAt = func(what, path string) error {
		if what == "write" && filepath.Base(path) == "b.md" {
			return errors.New("the disk refused")
		}
		return nil
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "m", Writes: []storage.Write{
		{Rel: "main/notes", Text: storagetest.Text("x"), MayFail: true}, {Rel: "main/b.md", Text: storagetest.Text("alice's b"), MayFail: true},
		{Rel: "main/a.md", Text: storagetest.Text("a")}}})
	if err != nil || !slices.Equal(d.Written, []string{"main/a.md"}) || len(d.Failed) != 2 || !slices.Equal(d.Changed, []string{"main/a.md"}) {
		t.Errorf("%+v, %v: want a.md written and alone changed, notes and b.md failed", d, err)
	}
	if r := st.opts.Git.RunGit("show", "--name-only", "--format=", "HEAD"); r.Stdout != "main/a.md\n" {
		t.Errorf("alice's commit holds %q, want a.md alone", r.Stdout)
	}
	if gitstoreDraftWriter(drafts, st.root, "main/notes/bobs.md") != "bob" || gitstoreDraftWriter(drafts, st.root, "main/b.md") != "bob" {
		t.Errorf("bob's drafts now %v", drafts.by)
	}
}

// The folders made for a MayFail Body that fails stand until the commit
// lock is held, where a move's are made (drop), and are gone after.
func TestGitstoreLandDropsAFailedBodysFoldersUnderTheLock(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"main/index.md": "# Home\n"})
	var during error
	st.failAt = func(what, path string) error {
		if what == "write" && filepath.Base(path) == "a.md" {
			_, during = os.Stat(filepath.Join(st.root, "main", "notes", "p", "q"))
		}
		return nil
	}
	fails := func(w io.Writer) error { io.WriteString(w, "ab"); return errors.New("gone") }
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Message: "m", Writes: []storage.Write{
		{Rel: "main/notes/p/q/m.png", Body: fails, Size: 5, MayFail: true}, {Rel: "main/a.md", Text: storagetest.Text("a")}}})
	if err != nil || !slices.Equal(d.Written, []string{"main/a.md"}) || len(d.Failed) != 1 {
		t.Errorf("%+v, %v: want a.md written, the Body failed", d, err)
	}
	if during != nil {
		t.Errorf("the Body's folder gone before the lock: %v", during)
	}
	for f := range gitLandFiles(t, st) {
		if strings.HasPrefix(f, "main/notes") {
			t.Errorf("left: %s", f)
		}
	}
}
