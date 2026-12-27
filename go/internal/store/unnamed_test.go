package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
)

// startUnnamedText: what st's format file holds, "" where there is none.
func startUnnamedText(t *testing.T, st *Store) string {
	t.Helper()
	b, err := os.ReadFile(st.FormatPath())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return string(b)
}

// startUnnamedNext: the next start of st's folder by another process, with
// alice in its settings where users: the folder taken, --init's part where
// init (no question expected), its stores' start; the store and the error
// of the first that refused.
func startUnnamedNext(t *testing.T, st *Store, init, users bool) (*Store, error) {
	t.Helper()
	// A raw store: not started, it takes st's folder as the next start does.
	next, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(next) })
	cfg := *st.Cfg
	cfg.Init = init
	next.Cfg = &cfg
	if users {
		withUsers(t, next, "alice")
	}
	if init {
		if err := next.InitFolder(func(q string) (bool, bool) { t.Errorf("asked: %s", q); return false, true }); err != nil {
			return next, err
		}
	}
	if err := next.TakeFolder(next.Cfg); err != nil {
		return next, err
	}
	if err := next.StartFolderError(); err != nil {
		return next, err
	}
	return next, next.StartFolder(next.Settings())
}

// startUnnamedKept: st's folder is as a refused start leaves it: the
// format file's text as it was, no .git in main/.
func startUnnamedKept(t *testing.T, st *Store, what, format string) {
	t.Helper()
	if got := startUnnamedText(t, st); got != format {
		t.Errorf("%s: the format file %q, was %q", what, got, format)
	}
	if git, err := history.HasGitDir(filepath.Join(st.Cfg.Data, "main")); git || err != nil {
		t.Errorf("%s: main/.git made: %v, %v", what, git, err)
	}
}

// What a format file says, number and word in one read: "4 unnamed" is
// format 4 not named yet; the word with a lower number, in the root's old
// file, or any other text is an error, never an answer; a number above 4
// is a newer Zonewiki's, whatever follows as the word.
func TestFormatFileSaysUnnamed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		file, text string
		n          int
		unnamed    bool
		fails      bool
	}{
		{FormatFileName, "4\n", 4, false, false},
		{FormatFileName, "4 unnamed\n", 4, true, false},
		{FormatFileName, "4 unnamed", 4, true, false},
		{FormatFileName, "5 unnamed\n", 5, false, false},
		{FormatFileName, "3 unnamed\n", 0, false, true},
		{FormatFileName, "0 unnamed\n", 0, false, true},
		{FormatFileName, "4 unn\n", 0, false, true},
		{FormatFileName, "4  unnamed\n", 0, false, true},
		{FormatFileName, "4\nunnamed\n", 0, false, true},
		{FormatFileName, "4 Unnamed\n", 0, false, true},
		{FormatFileName, "unnamed\n", 0, false, true},
		{FormatFileName, "", 0, false, true},
		{OldFormatFileName, "4 unnamed\n", 0, false, true},
		{OldFormatFileName, "3 unnamed\n", 0, false, true},
	} {
		dir := t.TempDir()
		if err := os.MkdirAll(StateDirIn(dir), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(c.file)), []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		n, err := ReadFormatIn(dir)
		unnamed, uerr := UnnamedIn(dir)
		if n != c.n || unnamed != c.unnamed || (err != nil) != c.fails || (uerr != nil) != c.fails {
			t.Errorf("%s %q: %d (%v), not named %v (%v); want %d, %v, an error %v", c.file, c.text, n, err, unnamed, uerr, c.n, c.unnamed, c.fails)
		}
	}
	both := t.TempDir()
	if err := WriteUnnamedIn(both); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(both, OldFormatFileName), []byte("4 unnamed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := UnnamedIn(both); err == nil {
		t.Error("the word in the root's old file beside the format file: taken, want an error")
	}
	if unnamed, err := UnnamedIn(t.TempDir()); unnamed || err != nil {
		t.Errorf("no file: %v, %v; want not said", unnamed, err)
	}
}

// A new wiki's start killed at each of its steps (the format file
// written; main/ made, no line beside it yet; not listed; listed and not in place; in place;
// done) is finished by the next start, with git or without, --init or
// not: main/ made once and listed, and the wiki not named yet, or named
// now where it has users, again at each start until its naming ends
// (NoteFormat).
func TestUnnamedStopFinishedByTheNextStart(t *testing.T) {
	t.Parallel()
	for _, at := range []string{"file", "no line", string(stepMakeStore), string(stepListStore), string(stepSyncStore), "done"} {
		for _, git := range []bool{true, false} {
			for _, init := range []bool{false, true} {
				for _, users := range []bool{false, true} {
					unnamedStopFinished(t, at, git, init, users)
				}
			}
		}
	}
}

func unnamedStopFinished(t *testing.T, at string, git, init, users bool) {
	t.Helper()
	what := fmt.Sprintf("%s, git %v, --init %v", at, git, init)
	st := initFolderStore(t)
	st.Cfg.Init, st.Cfg.Caps.History = false, git
	switch at {
	case "file":
		if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
			t.Fatal(err)
		}
	case "done":
		if err := st.StartFolder(st.Settings()); err != nil {
			t.Fatal(err)
		}
	case "no line":
		start := func() error { return st.StartFolder(st.Settings()) }
		finishTempsKilled(t, st, stepMakeStore, start)
		lines, err := filepath.Glob(st.StatePath("tmp", storeTempPrefix+"*", storeTempLine))
		if err != nil || len(lines) != 1 {
			t.Fatalf("%s: lines %v, %v", what, lines, err)
		}
		if err := os.Remove(lines[0]); err != nil {
			t.Fatal(err)
		}
	default:
		finishTempsKilled(t, st, Step(at), func() error { return st.StartFolder(st.Settings()) })
	}
	want := NotNamed
	if users {
		want = NameNow
	}
	for _, start := range []string{"the next start", "the one after"} {
		next, err := startUnnamedNext(t, st, init, users)
		if err != nil {
			t.Fatalf("%s: %s: %v", what, start, err)
		}
		if kind, err := next.StartKind(); kind != want || err != nil {
			t.Errorf("%s: %s: %v, %v; want %v", what, start, kind, err, want)
		}
		if err := next.HadUsersBefore(); err != nil { // as /setup asks it
			t.Errorf("%s: %s: can't be named: %v", what, start, err)
		}
		if m := reposListOf(t, next)["main"]; m.How != repoByStart || (m.Sha != "") != git || !slices.Contains(takeFolderKeys(next), "main") {
			t.Errorf("%s: %s: main listed %+v, keys %v", what, start, m, takeFolderKeys(next))
		}
		tmpEmpty(t, next)
	}
}

// On a wiki not named yet whose main/ isn't made, files put at the top
// are judged as in a folder without a format file: refused without
// --init, nothing made; with it asked for and moved into main/. Once
// main/ is made, one is only logged.
func TestUnnamedTopFilesBeforeMain(t *testing.T) {
	st := initFolderStore(t, "x.md")
	if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if _, err := startUnnamedNext(t, st, false, false); err == nil || !strings.Contains(err.Error(), "x.md") || !strings.Contains(err.Error(), "--init") {
		t.Errorf("without --init: %v, want refused naming x.md and --init", err)
	}
	startUnnamedKept(t, st, "without --init", "4 unnamed\n")
	if err := st.InitFolder(func(string) (bool, bool) { return false, true }); err == nil {
		t.Error("--init, a no: not refused")
	}
	startUnnamedKept(t, st, "--init, a no", "4 unnamed\n")
	var q string
	if err := st.InitFolder(initFolderAsk(&q)); err != nil || !strings.Contains(q, "x.md") {
		t.Fatalf("--init: %v, asked %q", err, q)
	}
	initFolderMade(t, st, "1", "x.md")
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "late.md"), []byte("x\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, init := range []bool{false, true} {
		log := finishStderr(t, func() {
			if _, err := startUnnamedNext(t, st, init, false); err != nil {
				t.Errorf("a late file, --init %v: %v", init, err)
			}
		})
		if !strings.Contains(log, "late.md") {
			t.Errorf("a late file, --init %v: not said in the log: %q", init, log)
		}
	}
}

// --init stopped between the format file and main's repository leaves the
// files in main/ without a history: the next --init makes them its first
// commit without asking again; without --init the start is refused,
// naming it, and begins no history. A history there not on the list is
// refused both ways.
func TestUnnamedMainWithFilesNeedsInit(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "main/a.md")
	if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if _, err := startUnnamedNext(t, st, false, true); err == nil || !strings.Contains(err.Error(), "--init") {
		t.Errorf("without --init: %v, want refused naming it", err)
	}
	startUnnamedKept(t, st, "without --init", "4 unnamed\n")
	if _, err := startUnnamedNext(t, st, true, true); err != nil {
		t.Fatalf("--init: %v", err)
	}
	initFolderMade(t, st, "1", "a.md")

	foreign := initFolderStore(t, "main/a.md")
	initFolderGit(t, foreign, "main", "init", "-q")
	if err := WriteUnnamedIn(foreign.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	for _, init := range []bool{false, true} {
		if _, err := startUnnamedNext(t, foreign, init, true); err == nil || !strings.Contains(err.Error(), "isn't on .zone/repos") {
			t.Errorf("a history not on the list, --init %v: %v, want refused", init, err)
		}
	}
}

// main/ on .zone/repos and gone, or without its history (a volume not
// mounted, a restore cut short), is lost: refused, --init too, on a wiki
// not named yet and on one without its format file; nothing is made in
// its place.
func TestUnnamedMainListedAndGoneRefused(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"4 unnamed\n", ""} {
		for _, files := range [][]string{nil, {"main/a.md"}} {
			for _, init := range []bool{false, true} {
				st := initFolderStore(t, files...)
				reposListedIn(t, st.Cfg.Data, "main")
				if format != "" {
					if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
						t.Fatal(err)
					}
				}
				before := startFolderRoot(t, st)
				_, err := startUnnamedNext(t, st, init, true)
				if err == nil || (init || format != "") && !strings.Contains(strings.ToLower(err.Error()), "take main/ back") {
					t.Errorf("format %q, %v, --init %v: %v, want refused as lost", format, files, init, err)
				}
				// Only a main/ still there, on a wiki not named yet, may never have had a history.
				if err != nil && strings.Contains(err.Error(), "never had one") != (format != "" && files != nil) {
					t.Errorf("format %q, %v, --init %v: %v; the way out of a wiki made without git at the wrong place", format, files, init, err)
				}
				startUnnamedKept(t, st, "refused", format)
				if got := startFolderRoot(t, st); !slices.Equal(got, before) {
					t.Errorf("format %q, %v, --init %v: the top %v, was %v", format, files, init, got, before)
				}
			}
		}
	}
}

// A main/ on .zone/repos by its first commit had a history: where it has
// none now, the refusal names the backup alone, never the way that would
// begin another.
func TestUnnamedMainThatHadAHistoryNamesTheBackupAlone(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t)
	st.Cfg.Init = false
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, "main", ".git")); err != nil {
		t.Fatal(err)
	}
	for _, init := range []bool{false, true} {
		_, err := startUnnamedNext(t, st, init, false)
		if err == nil || !strings.Contains(err.Error(), "Take main/ back") || strings.Contains(err.Error(), "never had one") {
			t.Errorf("--init %v: %v, want refused naming the backup alone", init, err)
		}
	}
	startUnnamedKept(t, st, "refused", "4 unnamed\n")
}

// A space Zonewiki made a repository for that lost it, the folder too or
// not, may have held users' commits: a wiki not named yet with users in
// its settings isn't named by a start then, and the error names the space
// and the way on.
func TestUnnamedLostSpaceIsNotNamed(t *testing.T) {
	t.Parallel()
	for lost, says := range map[string]string{"dev/.git": "Restore it from a backup", "dev": "mount it again"} {
		st, err := startFolderStore(t, "4 unnamed\n", "main/.git", "dev/.git", "dev/a.md")
		if err != nil {
			t.Fatal(err)
		}
		next, err := startUnnamedNext(t, st, false, true)
		if err != nil {
			t.Fatal(err)
		}
		if kind, err := next.StartKind(); kind != NameNow || err != nil {
			t.Fatalf("nothing lost: %v, %v", kind, err)
		}
		if err := os.RemoveAll(filepath.Join(st.Cfg.Data, lost)); err != nil {
			t.Fatal(err)
		}
		if next, err = startUnnamedNext(t, st, false, true); err != nil {
			t.Fatal(err)
		}
		if _, err := next.StartKind(); err == nil || !strings.Contains(err.Error(), "dev") || !strings.Contains(err.Error(), says) {
			t.Errorf("%s lost: %v, want it to say %q", lost, err, says)
		}
	}
}

// A folder at a space's place that by the list of the repositories never
// had one refuses the naming too, as the list may be older than the space
// (.zone put back), whose lost history looks the same; the folder moved
// away, as the error says, the wiki is named.
func TestUnnamedFolderMadeByHandIsNotNamed(t *testing.T) {
	t.Parallel()
	st, err := startFolderStore(t, "4 unnamed\n", "main/.git", "dev/a.md")
	if err != nil {
		t.Fatal(err)
	}
	next, err := startUnnamedNext(t, st, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := next.StartKind(); err == nil || !strings.Contains(err.Error(), `"dev"`) || !strings.Contains(err.Error(), "Move the folder away") {
		t.Errorf("dev/ made by hand: %v", err)
	}
	if err := os.Rename(filepath.Join(st.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "away")); err != nil {
		t.Fatal(err)
	}
	if next, err = startUnnamedNext(t, st, false, true); err != nil {
		t.Fatal(err)
	}
	if kind, err := next.StartKind(); kind != NameNow || err != nil {
		t.Errorf("dev/ moved away: %v, %v", kind, err)
	}
}

// The main space's .git gone while Zonewiki runs, no call having met that
// yet, refuses the naming (/setup); once it is back, the wiki can be named.
func TestUnnamedMainLostWhileRunningIsNotNamed(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t)
	st.Cfg.Init = false
	if err := errors.Join(st.StartFolder(st.Settings()), st.GitSetup(), st.HadUsersBefore()); err != nil {
		t.Fatal(err)
	}
	git, away := filepath.Join(st.Cfg.Data, "main", ".git"), filepath.Join(t.TempDir(), "away")
	if err := os.Rename(git, away); err != nil {
		t.Fatal(err)
	}
	for _, asked := range []string{"first", "again"} {
		if err := st.HadUsersBefore(); err == nil || !strings.Contains(err.Error(), "Take main/ back") {
			t.Errorf("main/.git gone, asked %s: %v", asked, err)
		}
	}
	if err := os.Rename(away, git); err != nil {
		t.Fatal(err)
	}
	if err := st.HadUsersBefore(); err != nil {
		t.Errorf("main/.git back: %v", err)
	}
}

// A wiki made without git, not named yet, is refused once git is there,
// and the way out its words name works: main's line out of .zone/repos,
// then --init, which asks nothing and makes main's files its first
// commit; the starts after open main without it.
func TestUnnamedMadeWithoutGitGoesOnWithGit(t *testing.T) {
	t.Parallel()
	for _, users := range []bool{false, true} {
		st := initFolderStore(t)
		st.Cfg.Caps.History = false
		if _, err := startUnnamedNext(t, st, false, users); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(st.Cfg.Data, "main", "a.md"), []byte("x\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		st.Cfg.Caps.History = true
		for _, init := range []bool{false, true} {
			next, err := startUnnamedNext(t, st, init, users)
			if err == nil {
				t.Fatalf("--init %v: main/ without a history: the start goes on", init)
			}
			if !init { // zonewiki user add, asked before a start with git, says the same
				if _, err := next.StartStores(next.Settings()); err != nil {
					t.Fatal(err)
				}
				if named := next.HadUsersBefore(); named == nil || named.Error() != err.Error() {
					t.Errorf("the naming says %v, the start %v", named, err)
				}
			}
			for _, says := range []string{"never had one", "take the line of main out of .zone/repos", "--init", "from a backup"} {
				if !strings.Contains(err.Error(), says) {
					t.Errorf("--init %v: %v, want it to say %q", init, err, says)
				}
			}
			startUnnamedKept(t, st, "refused", "4 unnamed\n")
		}
		list, kept := reposListPath(st.Cfg.Data), ""
		for line := range strings.Lines(initFolderRepos(t, st)) {
			if !strings.HasPrefix(line, "main\t") {
				kept += line
			}
		}
		if err := os.WriteFile(list, []byte(kept), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, init := range []bool{true, false} {
			next, err := startUnnamedNext(t, st, init, users)
			if err != nil {
				t.Fatalf("the line out, --init %v: %v", init, err)
			}
			if !slices.Contains(takeFolderKeys(next), "main") || next.unopenableErr("main") != nil {
				t.Errorf("the line out, --init %v: main doesn't open: keys %v, %v", init, takeFolderKeys(next), next.unopenableErr("main"))
			}
			if kind, err := next.StartKind(); err != nil || (kind == NameNow) != users {
				t.Errorf("the line out, --init %v: %v, %v", init, kind, err)
			}
		}
		initFolderMade(t, st, "1", "a.md")
	}
}

// On a wiki not named yet without main/, the users' folder (~/) at the
// top says it had users: the start says what was lost, and never names
// --init, which moves no one's pages into main/.
func TestUnnamedUsersFolderWithoutMainIsALoss(t *testing.T) {
	t.Parallel()
	for _, users := range []bool{false, true} {
		st := initFolderStore(t, "~/alice/home/a.md", "x.md")
		if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
			t.Fatal(err)
		}
		says := "the users' file is lost"
		if users {
			says = "take main/ back"
		}
		if _, err := startUnnamedNext(t, st, false, users); err == nil || !strings.Contains(err.Error(), says) || strings.Contains(err.Error(), "--init") {
			t.Errorf("users %v: %v, want refused saying %q, not --init", users, err, says)
		}
		if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "main")); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("users %v: main/ made (%v)", users, err)
		}
	}
}

// An empty main/ (a mount point) isn't said to hold files; --init, which
// the refusal names on a wiki not named yet, makes it the main space's.
func TestUnnamedEmptyMainIsNotSaidToHoldFiles(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"4 unnamed\n", ""} {
		st := initFolderStore(t)
		st.Cfg.Init = false
		if err := os.Mkdir(filepath.Join(st.Cfg.Data, "main"), 0o777); err != nil {
			t.Fatal(err)
		}
		if format != "" {
			if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
				t.Fatal(err)
			}
		}
		err := st.StartFolder(st.Settings())
		if err == nil || strings.Contains(err.Error(), "holds files") || format != "" && !strings.Contains(err.Error(), "--init") {
			t.Errorf("format %q: %v, want refused, no files said", format, err)
		}
		if _, err := startUnnamedNext(t, st, true, false); err != nil {
			t.Errorf("format %q, --init: %v", format, err)
		}
		initFolderMade(t, st, "1")
	}
}

// Without git, a main/ that is there and not listed is refused without
// --init, whatever it holds: a stop leaves none so (it is listed first).
func TestUnnamedWithoutGitMainUnlistedNeedsInit(t *testing.T) {
	t.Parallel()
	for _, files := range []map[string]string{
		{place.StoreIgnoreFile: ""},
		{place.StoreIgnoreFile: "", "a.md": "x\n"},
		{"a.md": ""},
		{place.StoreIgnoreFile: "drafts/\n"},
	} {
		st := initFolderStore(t)
		st.Cfg.Caps.History = false
		if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(st.Cfg.Data, "main"), 0o777); err != nil {
			t.Fatal(err)
		}
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(st.Cfg.Data, "main", name), []byte(text), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		_, err := startUnnamedNext(t, st, false, true)
		if _, listed := reposListOf(t, st)["main"]; err == nil || !strings.Contains(err.Error(), "--init") || listed {
			t.Errorf("%v: %v, listed %v; want refused naming --init", files, err, listed)
		}
	}
}

// A format file or a list of repositories that can't be read stops the
// start and --init: never read as a wiki not named yet, nor as named.
func TestUnnamedUnreadableIsAnError(t *testing.T) {
	t.Parallel()
	for _, what := range []string{"format", "list"} {
		for _, init := range []bool{false, true} {
			st := initFolderStore(t)
			if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
				t.Fatal(err)
			}
			path, says := reposListPath(st.Cfg.Data), ".zone/"+ReposListName+" can't be read"
			if what == "format" {
				path, says = st.FormatPath(), FormatFileName+" can't be read"
			}
			if err := os.RemoveAll(path); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Base(path), path); err != nil { // a link to itself: there, and no read opens it
				t.Fatal(err)
			}
			next, err := startUnnamedNext(t, st, init, true)
			if err == nil || !strings.Contains(err.Error(), says) {
				t.Errorf("%s unreadable, --init %v: %v, want refused saying %q", what, init, err, says)
			}
			if what == "format" { // StartKind, past the start's refusal, names nobody either
				if _, err := next.StartKind(); err == nil {
					t.Error("format unreadable: StartKind answered")
				}
				if _, err := next.NotNamedYet(); err == nil || !strings.Contains(err.Error(), says) {
					t.Errorf("format unreadable: NotNamedYet: %v, want an error saying %q", err, says)
				}
			}
			if _, err := os.Lstat(filepath.Join(st.Cfg.Data, "main")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s unreadable, --init %v: main/ made (%v)", what, init, err)
			}
		}
	}
}

// A main/.git that can't be looked at (a link to nothing) stops the start
// and --init in its own words, on the list or not: never read as none
// there, which would name --init or a loss.
func TestUnnamedMainGitUnreadableIsAnError(t *testing.T) {
	t.Parallel()
	for _, listed := range []bool{false, true} {
		for _, init := range []bool{false, true} {
			st := initFolderStore(t, "main/a.md")
			if err := os.Symlink("gone", filepath.Join(st.Cfg.Data, "main", ".git")); err != nil {
				t.Fatal(err)
			}
			if listed {
				reposListedIn(t, st.Cfg.Data, "main")
			}
			if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
				t.Fatal(err)
			}
			if _, err := startUnnamedNext(t, st, init, false); err == nil || !strings.Contains(err.Error(), "is there but can't be read") {
				t.Errorf("listed %v, --init %v: %v, want main/.git said unreadable", listed, init, err)
			}
			if state, err := st.mainStateNow(); err == nil {
				t.Errorf("listed %v: main/ judged %v without its .git", listed, state)
			}
		}
	}
}

// --init stops where .zone/tmp, which may hold a store a stop left in
// place, can't be read, before it makes a history in main/.
func TestUnnamedInitTempsUnreadableIsAnError(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t, "main/a.md")
	if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(st.StatePath("tmp"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.InitFolder(initFolderAsk(new(string))); err == nil || !strings.Contains(err.Error(), "isn't a folder") {
		t.Errorf("--init: %v, want refused: .zone/tmp isn't a folder", err)
	}
	startUnnamedKept(t, st, "refused", "4 unnamed\n")
}
