package store

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/history"
)

// initFolderStore: a store of its own under --init on a folder holding
// the files (wiki rels, "x" each) and nothing else but .zone, git on;
// skipped without git.
func initFolderStore(t *testing.T, files ...string) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	// Never started: --init takes the folder before its start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	st.Cfg.Caps.History = true
	st.Cfg.Init = true
	for _, e := range startFolderRoot(t, st) {
		if e != ".zone" {
			if err := os.RemoveAll(filepath.Join(st.Cfg.Data, e)); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, rel := range files {
		p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return st
}

// initFolderGit: git's output in dir of st's folder, failing the test
// where git fails.
func initFolderGit(t *testing.T, st *Store, dir string, args ...string) string {
	t.Helper()
	res := st.initGit(filepath.Join(st.Cfg.Data, dir), args...)
	if res.Code != 0 {
		t.Fatalf("git %v in %s: %s", args, dir, res.Stderr)
	}
	return strings.TrimSpace(res.Stdout)
}

// initFolderMade: st's folder is a wiki in format 4 with main/ its one
// repository, on .zone/repos: Zonewiki's first commit holding the files (rels in main/),
// as many commits as want, nothing else at the top but the guard, taken as a store per
// space.
func initFolderMade(t *testing.T, st *Store, commits string, files ...string) {
	t.Helper()
	if got := startFolderRoot(t, st); !slices.Equal(got, []string{".zone", ".zone-format", "main"}) {
		t.Errorf("the top: %v", got)
	}
	if n, err := st.ReadWikiFormat(); err != nil || n != ReposFormat {
		t.Errorf("format %d (%v), want %d", n, err, ReposFormat)
	}
	if got := initFolderGit(t, st, "main", "log", "--format=%an %(trailers:key="+history.SpaceTrailerKey+",valueonly,separator=)"); got != strings.TrimSpace(strings.Repeat("Zonewiki main\n", len(commits))) {
		t.Errorf("main's history: %q", got)
	}
	tracked := strings.Split(initFolderGit(t, st, "main", "ls-files"), "\n")
	for _, f := range files {
		if !slices.Contains(tracked, f) {
			t.Errorf("%s not in main's first commit: %v", f, tracked)
		}
	}
	first := initFolderGit(t, st, "main", "rev-list", "--max-parents=0", "HEAD")
	if got := reposListOf(t, st)["main"]; got != (RepoMade{Key: "main", How: repoByStart, Sha: first}) {
		t.Errorf("main listed %+v, want by start at %s: a store off .zone/repos is never opened", got, first)
	}
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Errorf("taken: %v", err)
	}
}

// initFolderAsk: an InitAsk answering yes (asked), its question kept.
func initFolderAsk(question *string) InitAsk {
	return func(q string) (bool, bool) { *question = q; return true, true }
}

// A copy of a wiki that lost its .zone/ and its histories: garden/, a
// space's folder by the _tasks/ in it, is never moved into main/, whose
// members would read it: refused, not asked, nothing moved. Taken out
// of the folder, the pages beside it are asked for as ever.
func TestInitRefusesALostWikisSpace(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "main/index.md", "garden/plan.md", "garden/_tasks/lists.json", "notes/a.md")
	asked := false
	err := st.InitFolder(func(string) (bool, bool) { asked = true; return true, true })
	if err == nil || asked || !strings.Contains(err.Error(), "holds garden/_tasks") {
		t.Errorf("asked %v: %v, want refused naming garden/_tasks", asked, err)
	}
	if got := startFolderRoot(t, st); !slices.Contains(got, "garden") || !slices.Contains(got, "notes") {
		t.Errorf("the top after the refusal: %v", got)
	}
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, "garden")); err != nil {
		t.Fatal(err)
	}
	var question string
	if err := st.InitFolder(initFolderAsk(&question)); err != nil || !strings.Contains(question, "notes/") {
		t.Errorf("without it: %v, asked %q", err, question)
	}
}

// A plain start on such a copy answers with --init's refusal, never with
// the words that send its files into main/ by hand; main/'s own _tasks/
// is no reason to refuse it so, nor is a folder of pages alone.
func TestAPlainStartRefusesALostWikisSpaceAsInitDoes(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "main/_tasks/lists.json", "garden/plan.md", "garden/_tasks/lists.json", "a.md")
	want := st.InitFolder(func(string) (bool, bool) { return true, true })
	st.Cfg.Init = false
	if got := st.NewWikiError(); got == nil || want == nil || got.Error() != want.Error() {
		t.Errorf("the plain start says %v, want --init's %v", got, want)
	}
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, "garden", "_tasks")); err != nil {
		t.Fatal(err)
	}
	if got := st.NewWikiError(); got == nil || !strings.Contains(got.Error(), "isn't a wiki yet") {
		t.Errorf("with pages alone: %v", got)
	}
}

// A plain start doesn't send into main/ what --init names or refuses
// there: with a folder that may be a space's (an _assets/) its words say
// who would read it, and with an older wiki's folders at the top they
// don't speak of a move into main/ at all.
func TestAPlainStartSendsNoOnesPagesIntoMain(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "garden/plan.md", "garden/_assets/a.png", "a.md", "main/_assets/b.png")
	st.Cfg.Init = false
	if err := st.NewWikiError(); err == nil || !strings.Contains(err.Error(), " garden/ may be a space's") {
		t.Errorf("a folder with an _assets/: %v, want garden/ named", err)
	}
	for _, old := range []string{"spaces/~/alice/diary.md", "private/alice/diary.md", "groups/dev/plan.md"} {
		st := initFolderStore(t, "home.md", old)
		st.Cfg.Init = false
		err := st.NewWikiError()
		if err == nil || strings.Contains(err.Error(), "into main/ yourself") || !strings.Contains(err.Error(), runsOn08) || strings.Contains(err.Error(), "Zonewiki 0.9") {
			t.Errorf("%s: %v, want Zonewiki 0.8 said to run it on and no move into main/", old, err)
		}
	}
}

// A folder with an _assets/ may be a space's that never kept a task, or
// a folder of notes: --init asks, naming it apart from the others and
// saying that main's members read it after a yes; where no one can be
// asked, the refusal says so too. A folder without one gets no such words.
func TestInitNamesAFolderThatMayBeASpaces(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "garden/plan.md", "garden/_assets/a.png", "notes/a.md")
	const said = "garden/ may be a space's"
	var question string
	if err := st.InitFolder(func(q string) (bool, bool) { question = q; return false, true }); err == nil {
		t.Error("moved on a no")
	}
	if !strings.Contains(question, said) || !strings.Contains(question, "every member of the main space reads") || strings.Contains(question, "notes/ may be") {
		t.Errorf("asked %q, want garden/ alone named as possibly a space's", question)
	}
	if err := st.InitFolder(func(string) (bool, bool) { return false, false }); err == nil || !strings.Contains(err.Error(), said) {
		t.Errorf("no one to ask: %v, want garden/ named", err)
	}
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, "garden", "_assets")); err != nil {
		t.Fatal(err)
	}
	if err := st.InitFolder(initFolderAsk(&question)); err != nil || strings.Contains(question, "may be") {
		t.Errorf("without _assets/: %v, asked %q", err, question)
	}
}

// --init on a folder whose files are all in main/: no question, main/
// made the main space's repository in place, its files Zonewiki's first
// commit, then the format file: a wiki of one store per space.
func TestInitMainWithFilesFirstCommit(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "main/a.md", "main/notes/b.md")
	if err := st.InitFolder(func(string) (bool, bool) { t.Error("asked, with nothing at the top"); return false, true }); err != nil {
		t.Fatal(err)
	}
	initFolderMade(t, st, "1", "a.md", "notes/b.md")
}

// Files at the top are listed in the question and moved into main/ on a
// yes, beside what main/ held, then committed there.
// Synced (Config.Sync) too.
func TestInitRootFilesMovedOnYes(t *testing.T) {
	t.Parallel()
	for _, sync := range []bool{false, true} {
		st := initFolderStore(t, "x.md", "notes/y.md", "main/a.md")
		st.Cfg.Sync = sync
		var q string
		if err := st.InitFolder(initFolderAsk(&q)); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(q, "notes/, x.md") || !strings.Contains(q, "[y/N]") {
			t.Errorf("the question: %q", q)
		}
		initFolderMade(t, st, "1", "a.md", "x.md", "notes/y.md")
	}
}

// A no, or no one to ask (no terminal), refuses and leaves the folder as
// it was: the files named, nothing moved, no main/, no format file.
// Without --init nothing is looked at.
func TestInitRootFilesRefused(t *testing.T) {
	t.Parallel()
	for name, ask := range map[string]InitAsk{
		"no":          func(string) (bool, bool) { return false, true },
		"no terminal": func(string) (bool, bool) { return true, false },
	} {
		st := initFolderStore(t, "x.md", "notes/y.md")
		err := st.InitFolder(ask)
		if err == nil || !strings.Contains(err.Error(), "nothing moved") ||
			name == "no terminal" && !strings.Contains(err.Error(), "notes/, x.md") {
			t.Errorf("%s: %v", name, err)
		}
		if got := startFolderRoot(t, st); !slices.Equal(got, []string{".zone", "notes", "x.md"}) {
			t.Errorf("%s: the top %v", name, got)
		}
	}
	st := initFolderStore(t, "x.md")
	st.Cfg.Init = false
	if err := st.InitFolder(func(string) (bool, bool) { t.Error("asked without --init"); return true, true }); err != nil {
		t.Error(err)
	}
}

// A history at the top or in a folder to move, the users' folder, an
// entry in main/ of a name at the top too, main as a file and a history
// in main/ Zonewiki didn't begin each refuse before anything is moved.
func TestInitRefusesWhatItWouldMoveOver(t *testing.T) {
	t.Parallel()
	for name, files := range map[string][]string{
		"root .git":    {"x.md", ".git/HEAD"},
		"folder .git":  {"x.md", "code/.git/HEAD"},
		"users folder": {"x.md", "~/alice/home/a.md"},
		"clash":        {"x.md", "main/x.md"},
		"main a file":  {"x.md", "main"},
		"foreign main": {"main/a.md"},
		"deep .git":    {"x.md", "notes/code/.git/HEAD"},
		"deep gitfile": {"x.md", "notes/code/.git"},
		"private":      {"x.md", "private/alice/a.md"},
		"groups":       {"x.md", "groups/team/a.md"},
		"spaces":       {"x.md", "spaces/s/a.md"},
		"database":     {"x.md", DBName},
		"format cut":   {"x.md", ".zone/" + formatArchiveName + "/x"},
	} {
		st := initFolderStore(t, files...)
		if name == "foreign main" {
			initFolderGit(t, st, "main", "init", "-q")
			initFolderGit(t, st, "main", "-c", "user.name=someone", "-c", "user.email=s@x", "add", "-A")
			initFolderGit(t, st, "main", "-c", "user.name=someone", "-c", "user.email=s@x", "commit", "-q", "-m", "mine")
		}
		before := startFolderRoot(t, st)
		err := st.InitFolder(func(string) (bool, bool) { return true, true })
		switch {
		case err == nil:
			t.Errorf("%s: not refused", name)
		case strings.HasPrefix(name, "deep") && !strings.Contains(err.Error(), "notes/code/.git"),
			(name == "private" || name == "groups" || name == "spaces" || name == "users folder") && !strings.Contains(err.Error(), runsOn08):
			t.Errorf("%s: %v", name, err)
		}
		if got := startFolderRoot(t, st); !slices.Equal(got, before) {
			t.Errorf("%s: the top %v, was %v", name, got, before)
		}
	}
}

// A stop after any step leaves what the next start with --init finishes:
// after one entry moved (the rest asked for again and moved), after
// main's first commit, listed (made: the start goes on without --init
// too, and with it nothing is asked and nothing committed again).
func TestInitCutOffFinishedByNextStart(t *testing.T) {
	t.Parallel()
	stop := errors.New("killed")
	for _, at := range []Step{stepInitMoved, stepInitMade} {
		st := initFolderStore(t, "x.md", "z.md", "main/a.md")
		st.Steps = func(step Step, _ Landing) error {
			if step == at {
				return stop
			}
			return nil
		}
		var q string
		if err := st.InitFolder(initFolderAsk(&q)); !errors.Is(err, stop) {
			t.Fatalf("%s: %v", at, err)
		}
		st.Steps = nil
		if at == stepInitMade {
			if unnamed, err := UnnamedIn(st.Cfg.Data); !unnamed || err != nil {
				t.Errorf("main made, the format file says not named yet: %v, %v", unnamed, err)
			}
		}
		q = ""
		if err := st.InitFolder(initFolderAsk(&q)); err != nil {
			t.Fatalf("%s: the next start: %v", at, err)
		}
		if at == stepInitMoved && (!strings.Contains(q, "z.md") || strings.Contains(q, "x.md")) {
			t.Errorf("asked again: %q", q)
		}
		initFolderMade(t, st, "1", "a.md", "x.md", "z.md")
	}
}

// initFolderRepos: st's .zone/repos as it is ("" where there is none).
func initFolderRepos(t *testing.T, st *Store) string {
	t.Helper()
	b, err := os.ReadFile(reposListPath(st.Cfg.Data))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// A main/.git --init didn't make and list is refused, never listed:
// one whose first commit says Zonewiki made it for main (anyone can
// write that), and one without a commit (a git init, a stop inside
// MakeSpaceRepo's, or a .git with its own config planted): the refusal
// says how to go on, and .zone/repos, main/.git and the format file
// are as they were.
func TestInitRefusesAMainHistoryItDidntList(t *testing.T) {
	t.Parallel()
	for _, forged := range []bool{true, false} {
		st := initFolderStore(t, "main/a.md")
		if forged {
			main := filepath.Join(st.Cfg.Data, "main")
			run := SpaceRepoRun{Git: func(env []string, args ...string) GitResult { return st.initGitEnv(main, env, args...) }}
			if _, err := MakeSpaceRepo(main, "main", time.Now().Unix(), run); err != nil {
				t.Fatal(err)
			}
		} else {
			initFolderGit(t, st, "main", "init", "-q")
		}
		before := initFolderRepos(t, st)
		err := st.InitFolder(initFolderAsk(new(string)))
		if err == nil || !strings.Contains(err.Error(), "isn't on .zone/repos") || !strings.Contains(err.Error(), "main/.git") ||
			!strings.Contains(err.Error(), "zonewiki space adopt") {
			t.Errorf("forged %v: %v", forged, err)
		}
		if err != nil && (strings.Contains(err.Error(), "remove") || !strings.Contains(err.Error(), "main/.git out of the wiki's folder")) {
			t.Errorf("forged %v: the history may be the person's own, so it is moved out, never removed: %v", forged, err)
		}
		if got := initFolderRepos(t, st); got != before {
			t.Errorf("forged %v: .zone/repos %q, was %q", forged, got, before)
		}
		if _, err := os.Lstat(st.FormatPath()); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("forged %v: the format file: %v", forged, err)
		}
		if ok, err := history.HasGitDir(filepath.Join(st.Cfg.Data, "main")); !ok || err != nil {
			t.Errorf("forged %v: main/.git gone (%v)", forged, err)
		}
	}
}

// A main/.git made while --init waits for its answer (by something else
// beside it) is never taken over: refused before git runs in it, and
// neither committed into nor listed.
func TestInitTakesNoMainHistoryMadeAfterTheQuestion(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "x.md")
	err := st.InitFolder(func(string) (bool, bool) {
		if err := os.MkdirAll(filepath.Join(st.Cfg.Data, "main"), 0o777); err != nil {
			t.Fatal(err)
		}
		initFolderGit(t, st, "main", "init", "-q")
		return true, true
	})
	if err == nil || !strings.Contains(err.Error(), "isn't on .zone/repos") {
		t.Errorf("not refused: %v", err)
	}
	if got := initFolderRepos(t, st); strings.Contains(got, "main\t") {
		t.Errorf("listed: %q", got)
	}
	if res := st.initGit(filepath.Join(st.Cfg.Data, "main"), "rev-parse", "--verify", "-q", "HEAD"); res.Code == 0 {
		t.Errorf("committed into: %s", res.Stdout)
	}
}

// Where main/ can't be put on .zone/repos (a list no line of which can be
// read, damaged while --init waits for its answer; before, it stops
// --init at once), --init refuses, naming the list, with main/.git made
// and the format file saying the wiki isn't named yet; the next --init refuses so too, never taking the history
// on, while the list stays as it is, then main/.git unlisted; once the
// list is mended and that main/.git removed, as the refusal said, it
// finishes the wiki.
func TestInitListingMainFailsRefusedOnRerun(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "x.md")
	list := reposListPath(st.Cfg.Data)
	err := st.InitFolder(func(string) (bool, bool) {
		if err := os.WriteFile(list, []byte("no line\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		return true, true
	})
	if err == nil || !strings.Contains(err.Error(), "can't be put on .zone/repos") {
		t.Fatalf("not refused: %v", err)
	}
	main := filepath.Join(st.Cfg.Data, "main")
	if ok, _ := history.HasGitDir(main); !ok {
		t.Error("no main/.git made")
	}
	if unnamed, err := UnnamedIn(st.Cfg.Data); !unnamed || err != nil {
		t.Errorf("the format file says not named yet: %v, %v", unnamed, err)
	}
	if err := st.InitFolder(initFolderAsk(new(string))); err == nil || !strings.Contains(err.Error(), "mend it") {
		t.Errorf("the list still damaged: %v", err)
	}
	if err := os.Remove(list); err != nil {
		t.Fatal(err)
	}
	if err := st.InitFolder(initFolderAsk(new(string))); err == nil || !strings.Contains(err.Error(), "isn't on .zone/repos") {
		t.Errorf("main/.git unlisted: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(main, ".git")); err != nil {
		t.Fatal(err)
	}
	if err := st.InitFolder(initFolderAsk(new(string))); err != nil {
		t.Fatal(err)
	}
	initFolderMade(t, st, "1", "x.md")
}

// A name main/ gets after the question (made by something else while the
// person answered) is never moved over: refused, both kept as they were.
func TestInitMovesOverNothingMadeAfterTheQuestion(t *testing.T) {
	t.Parallel()
	for _, theirs := range []string{"x.md", "notes/keep.md"} {
		st := initFolderStore(t, "x.md", "notes/y.md")
		in := filepath.Join(st.Cfg.Data, "main", filepath.FromSlash(theirs))
		err := st.InitFolder(func(string) (bool, bool) {
			if err := os.MkdirAll(filepath.Dir(in), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(in, []byte("theirs\n"), 0o666); err != nil {
				t.Fatal(err)
			}
			return true, true
		})
		if err == nil {
			t.Errorf("%s: not refused", theirs)
		}
		if b, _ := os.ReadFile(in); string(b) != "theirs\n" {
			t.Errorf("%s in main/: %q", theirs, b)
		}
		if _, err := os.Lstat(filepath.Join(st.Cfg.Data, strings.Split(theirs, "/")[0])); err != nil {
			t.Errorf("%s at the top: %v", theirs, err)
		}
	}
}

// A stop inside a move leaves what the next --init finishes: a file
// linked into main/ and not yet taken from the top.
func TestInitCutOffInAMoveFinished(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "x.md", "notes/y.md")
	if err := os.MkdirAll(filepath.Join(st.Cfg.Data, "main"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(st.Cfg.Data, "x.md"), filepath.Join(st.Cfg.Data, "main", "x.md")); err != nil {
		t.Fatal(err)
	}
	if err := st.InitFolder(initFolderAsk(new(string))); err != nil {
		t.Fatal(err)
	}
	initFolderMade(t, st, "1", "x.md", "notes/y.md")
}

// A kill while the format file is written (its temp in .zone, the files
// in main/, no history there yet) is finished by the next --init: the
// temp dropped, never moved. Once main/ is made, a file put at the top is
// neither refused nor moved nor asked for: it is no one's (logNoOnes).
func TestInitFormatTempCutOffFinished(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "main/x.md")
	temp := filepath.Join(StateDirIn(st.Cfg.Data), "."+filepath.Base(FormatFileName)+".tmp-12")
	late := filepath.Join(st.Cfg.Data, "late.md")
	if err := os.WriteFile(temp, []byte("4 unn"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := st.InitFolder(initFolderAsk(new(string))); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(temp); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the temp file: %v, want dropped", err)
	}
	initFolderMade(t, st, "1", "x.md")
	if err := os.WriteFile(late, []byte("x\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	var q string
	if err := st.InitFolder(initFolderAsk(&q)); err != nil || q != "" {
		t.Errorf("a file at the top of a made wiki: %v, asked %q", err, q)
	}
	if _, err := os.Lstat(late); err != nil {
		t.Errorf("the file at the top: %v, want left", err)
	}
}

// Entries part moved and a start without --init: refused plainly, the
// files and --init named, nothing written.
func TestInitPartMovedWithoutInitRefused(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "x.md", "z.md")
	stop := errors.New("killed")
	st.Steps = func(step Step, _ Landing) error {
		if step == stepInitMoved {
			return stop
		}
		return nil
	}
	if err := st.InitFolder(initFolderAsk(new(string))); !errors.Is(err, stop) {
		t.Fatal(err)
	}
	st.Steps = nil
	st.Cfg.Init = false
	before := startFolderRoot(t, st)
	err := st.TakeFolder(st.Cfg)
	if err == nil {
		err = st.StartFolderError()
	}
	if err == nil || !strings.Contains(err.Error(), "--init") || !strings.Contains(err.Error(), "z.md") {
		t.Errorf("without --init: %v", err)
	}
	if got := startFolderRoot(t, st); !slices.Equal(got, before) {
		t.Errorf("the top %v, was %v", got, before)
	}
}

// A folder with a git repository at its top and no format file, files
// in it or none, isn't made a wiki, nor is the repository committed
// into: the start says so once, adopt named, and that an older wiki
// has no upgrade.
func TestNewWikiErrorNamesAdoptForARepository(t *testing.T) {
	t.Parallel()
	for _, files := range [][]string{{"x.md", ".git/HEAD"}, {".git/HEAD"}} {
		st := initFolderStore(t, files...)
		st.Cfg.Init = false
		err := st.StartFolderError()
		if err == nil || !strings.Contains(err.Error(), "zonewiki space adopt") || !strings.Contains(err.Error(), runsOn08) {
			t.Errorf("%v: %v", files, err)
		}
	}
}

// A folder is moved onto no entry of its name in main/, an empty folder
// (made in the moment before the move) or a file: refused, both kept.
func TestInitMoveOneOntoNothing(t *testing.T) {
	t.Parallel()
	for _, made := range []string{"folder", "file"} {
		dir := t.TempDir()
		from, to := filepath.Join(dir, "notes"), filepath.Join(dir, "main", "notes")
		if err := os.MkdirAll(from, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
			t.Fatal(err)
		}
		var err error
		if made == "folder" {
			err = os.Mkdir(to, 0o777)
		} else {
			err = os.WriteFile(to, nil, 0o666)
		}
		if err != nil {
			t.Fatal(err)
		}
		if err := initMoveOne(from, to); err == nil {
			t.Errorf("%s: moved over", made)
		}
		if _, err := os.Lstat(from); err != nil {
			t.Errorf("%s: the top's folder: %v", made, err)
		}
	}
}
