package gitstore

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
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

// gitLandDrafts: the drafts a test's store notes, by rel.
type gitLandDrafts struct {
	mu sync.Mutex
	by map[string]string
}

func (d *gitLandDrafts) DraftAuthor(rel string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.by[rel]
}

func (d *gitLandDrafts) NoteDraft(rel, user string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.by[rel] = user
}

func (d *gitLandDrafts) ForgetDrafts(rels ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, rel := range rels {
		delete(d.by, rel)
	}
}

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
	drafts := &gitLandDrafts{by: map[string]string{}}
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
		return st
	}, func(t *testing.T, st storage.Pages, rel string) { gitstoreUnlistable(t, st.(*Store), rel) })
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

// A Landing of three new pages in new folders whose second placing fails
// leaves none of them, and none of the folders made for them: a page the
// Landing made is taken back as well as one it changed.
func TestGitstoreLandTakesBackWhatItMade(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n"})
	was := gitLandFiles(t, st)
	n := 0
	st.failAt = func(what, _ string) error {
		if n++; what == "write" && n == 2 {
			return errors.New("the disk refused")
		}
		return nil
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "a/x/1.md", Text: storagetest.Text("1")}, {Rel: "b/2.md", Text: storagetest.Text("2")}, {Rel: "index.md", Text: storagetest.Text("3")},
	}})
	if err == nil || pagefiles.WrittenAnyway(err) || len(d.Written) != 0 {
		t.Errorf("%+v, %v: want the write's error, nothing written", d, err)
	}
	if now := gitLandFiles(t, st); !maps.Equal(now, was) {
		t.Errorf("left after the failure: %q, was %q", now, was)
	}
	if len(drafts.by) != 0 {
		t.Errorf("drafts noted for nothing written: %v", drafts.by)
	}
}

// An overwrite of two pages whose second placing fails and whose take-back
// of the first fails too: ErrTakeBack, written anyway (not "nothing
// written"), the first page in Written, uncommitted and alice's draft.
func TestGitstoreLandSaysWhatAFailedTakeBackLeft(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"a.md": "# A\n", "b.md": "# B\n"})
	st.failAt = func(what, path string) error {
		if what == "back" || filepath.Base(path) == "b.md" {
			return errors.New("the disk refused " + what)
		}
		return nil
	}
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "a.md", Text: storagetest.Text("A2")}, {Rel: "b.md", Text: storagetest.Text("B2")},
	}})
	if !errors.Is(err, storage.ErrTakeBack) || !pagefiles.WrittenAnyway(err) || !slices.Equal(d.Written, []string{"a.md"}) || d.Version != "" {
		t.Errorf("%+v, %v: want ErrTakeBack, written anyway, a.md written", d, err)
	}
	if drafts.DraftAuthor("a.md") != "alice" || drafts.DraftAuthor("b.md") != "" {
		t.Errorf("drafts %v: want a.md alice's alone", drafts.by)
	}
	if b, _ := os.ReadFile(filepath.Join(st.root, "a.md")); string(b) != "A2" {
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

// An Expect whose stat the disk refuses (a folder it may not search)
// refuses the Landing with that error, not "not there": nothing written.
func TestGitstoreLandRefusesAnExpectItCantStat(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "locked/p.md": "# P\n"})
	was := gitLandFiles(t, st)
	gitLandUnreadable(t, filepath.Join(st.root, "locked"), 0)
	d, err := st.Land(context.Background(), storage.Landing{User: "alice",
		Writes: []storage.Write{{Rel: "index.md", Text: storagetest.Text("x")}}, Expect: []storage.Expect{{Rel: "locked/p.md"}}})
	if !errors.Is(err, fs.ErrPermission) || len(d.Written) != 0 {
		t.Errorf("%+v, %v: want the stat's error", d, err)
	}
	os.Chmod(filepath.Join(st.root, "locked"), 0o755)
	if now := gitLandFiles(t, st); !maps.Equal(now, was) {
		t.Errorf("written though refused: %q, was %q", now, was)
	}
}

// An overwrite of a file that can't be read refuses the Landing before
// anything is placed: what it held could never be put back.
func TestGitstoreLandRefusesAnOldFileItCantRead(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n", "p.md": "# P\n"})
	gitLandUnreadable(t, filepath.Join(st.root, "p.md"), 0o200)
	d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "index.md", Text: storagetest.Text("x")}, {Rel: "p.md", Text: storagetest.Text("y")},
	}})
	if !errors.Is(err, fs.ErrPermission) || len(d.Written) != 0 {
		t.Errorf("%+v, %v: want the read's error", d, err)
	}
	os.Chmod(filepath.Join(st.root, "p.md"), 0o644)
	if now := gitLandFiles(t, st); now["index.md"] != "# Home\n" || now["p.md"] != "# P\n" {
		t.Errorf("written though refused: %q", now)
	}
}

// A store opened without git, and not as keeping no history (one opened
// to be read), lands nothing: never a write placed and left uncommitted.
func TestGitstoreLandRefusesWithoutGitOrNoHistory(t *testing.T) {
	t.Parallel()
	st := gitstoreWith(t, storagetest.Rules(), map[string]string{"index.md": "# Home\n"})
	if d, err := st.Land(context.Background(), storage.Landing{Writes: []storage.Write{{Rel: "p.md", Text: storagetest.Text("x")}}}); err == nil || len(d.Written) != 0 {
		t.Errorf("%+v, %v; want refused", d, err)
	}
	if _, err := os.Stat(filepath.Join(st.root, "p.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("p.md: %v", err)
	}
	if _, err := LandPaths(&Options{}, st.root, storage.Landing{}, []string{"index.md"}); err == nil {
		t.Error("LandPaths without git or NoHistory: no error")
	}
}

// A write through a link on the way (a folder that is a link out of the
// wiki) is a name refused, before anything is staged there.
func TestGitstoreLandRefusesAWriteThroughALink(t *testing.T) {
	t.Parallel()
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"index.md": "# Home\n"})
	out := t.TempDir()
	if err := os.Symlink(out, filepath.Join(st.root, "notes")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"notes/p.md", "notes/deep/q.md"} {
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
	st, _ := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"a.md": "# A\n", "m.md": "# M\n", "b.md": "# B\n"})
	was := gitLandFiles(t, st)
	st.failAt = func(what, path string) error {
		if what == "write" && filepath.Base(path) == "b.md" {
			return errors.New("the disk refused")
		}
		return nil
	}
	_, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "a.md", Text: storagetest.Text("A2")}, {Rel: "d/m.md", From: "m.md", Text: storagetest.Text("M2")}, {Rel: "b.md", Text: storagetest.Text("B2")},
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
		st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"a.md": "# A\n"})
		st = st.With(Options{Hooks: hooks, Git: st.opts.Git, Drafts: drafts, Sync: true})
		d, err := st.Land(context.Background(), storage.Landing{User: "alice", Writes: []storage.Write{{Rel: "n/b.md", Text: storagetest.Text("# B\n")}}})
		switch {
		case stop == "" && (err != nil || len(told) != 1 || told[0].Version != d.Version || !slices.Equal(steps, []storage.Step{storage.StepSync, storage.StepCommit})):
			t.Errorf("no stop: %+v, %v; steps %q, told %+v", d, err, steps, told)
		case stop != "" && (err == nil || !slices.Equal(d.Written, []string{"n/b.md"}) || drafts.DraftAuthor("n/b.md") != "alice" || len(told) != 0):
			t.Errorf("stopped at %s: %+v, %v; drafts %v, told %+v", stop, d, err, drafts.by, told)
		}
	}
}

// Files written above the store (LandPaths): without history, the hook
// told with no version and the files as changed; with git, committed; a
// stop at sync an error, the files the writer's drafts.
func TestGitstoreLandsPathsWrittenAbove(t *testing.T) {
	t.Parallel()
	st, drafts := gitLandStore(t, storagetest.Rules(), storage.Hooks{}, map[string]string{"a.md": "# A\n"})
	if err := os.WriteFile(filepath.Join(st.root, "b.md"), []byte("# B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var told []storage.Landed
	o := Options{NoHistory: true, Sync: true, Hooks: storage.Hooks{Landed: func(_ storage.Landing, d storage.Landed) { told = append(told, d) }}}
	if d, err := LandPaths(&o, st.root, storage.Landing{Message: "b"}, []string{"b.md"}); err != nil || d.Version != "" ||
		len(told) != 1 || !slices.Equal(told[0].Changed, []string{"b.md"}) {
		t.Errorf("without history: %+v, %v, told %+v", d, err, told)
	}
	o = st.opts
	o.Hooks.Step = func(s storage.Step, _ storage.Landing) error { return errors.New("stopped at " + string(s)) }
	if _, err := LandPaths(&o, st.root, storage.Landing{User: "bob", Message: "b"}, []string{"b.md"}); err == nil || drafts.DraftAuthor("b.md") != "bob" {
		t.Errorf("stopped: %v, drafts %v", err, drafts.by)
	}
	o.Hooks.Step = nil
	if d, err := LandPaths(&o, st.root, storage.Landing{User: "bob", Message: "b"}, []string{"b.md", "gone.md"}); err != nil || len(d.Version) != 40 ||
		!slices.Equal(d.Changed, []string{"b.md"}) || drafts.DraftAuthor("b.md") != "" {
		t.Errorf("with git: %+v, %v, drafts %v", d, err, drafts.by)
	}
	if _, err := LandPaths(&o, st.root, storage.Landing{Message: "out"}, []string{"../x.md"}); err == nil {
		t.Error("a path outside the wiki: no error")
	}
}
