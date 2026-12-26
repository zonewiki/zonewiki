package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// namedWordsNever: what usersLost adds where nothing shows that the wiki
// ever had a user.
const namedWordsNever = `write "4 unnamed" into ` + FormatFileName

// namedWordsWrite: text in the file rel of st's folder.
func namedWordsWrite(t *testing.T, st *Store, rel, text string) {
	t.Helper()
	p := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// namedWordsCommit: a commit by who (a mail address) in main of st.
func namedWordsCommit(t *testing.T, st *Store, who string) {
	t.Helper()
	if out, err := exec.Command("git", "-C", filepath.Join(st.Cfg.Data, "main"), "-c", "user.name="+strings.Split(who, "@")[0],
		"-c", "user.email="+who, "commit", "-q", "--allow-empty", "-m", "x").CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
}

// Settings that name no user on a wiki whose format file says 4: the
// words say that a wiki which never had a user is said so in the format
// file only where the main space has no file, no user's or made space's
// folder is there or listed as made, .zone holds nothing only a wiki with
// users gets, and the history was read and names no user. They open
// the first-run page to whoever comes first, so anything lost, unread or
// not there to read leaves them out.
func TestNamedWordsNeverHadAUser(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	mainFile := people.StateDirName + "/" + people.SpaceFilesDir + "/" + place.MainSpaceFile
	for name, c := range map[string]struct {
		entries []string
		set     func(t *testing.T, st *Store)
		never   bool
	}{
		"main alone":        {[]string{"main/.git"}, func(t *testing.T, st *Store) { namedWordsCommit(t, st, "zonewiki@localhost") }, true},
		"a user's commit":   {[]string{"main/.git"}, func(t *testing.T, st *Store) { namedWordsCommit(t, st, "alice@zone") }, false},
		"main's file there": {[]string{"main/.git"}, func(t *testing.T, st *Store) { namedWordsWrite(t, st, mainFile, "") }, false},
		"main's file can't be looked for": {[]string{"main/.git"}, func(t *testing.T, st *Store) {
			namedWordsWrite(t, st, people.StateDirName+"/"+people.SpaceFilesDir, "no folder")
		}, false},
		"the users' folder": {[]string{"main/.git", "~/alice/home/.git"}, nil, false},
		"a made space":      {[]string{"main/.git", "dev/.git"}, nil, false},
		"a group's folder":  {[]string{"main/.git"}, func(t *testing.T, st *Store) { namedWordsWrite(t, st, "groups/dev/a.md", "x") }, false},
		"the spaces' log": {[]string{"main/.git"}, func(t *testing.T, st *Store) {
			namedWordsWrite(t, st, people.StateDirName+"/"+people.SpacesLogName, "{}\n")
		}, false},
		"connections": {[]string{"main/.git"}, func(t *testing.T, st *Store) { namedWordsWrite(t, st, people.StateDirName+"/grants", "[]\n") }, false},
		"links":       {[]string{"main/.git"}, func(t *testing.T, st *Store) { namedWordsWrite(t, st, people.StateDirName+"/links", "[]\n") }, false},
		"a made space's file": {[]string{"main/.git"}, func(t *testing.T, st *Store) {
			namedWordsWrite(t, st, people.SpaceFileName("dev"), "members = alice:owns\n")
		}, false},
		"the spaces' files a link to nowhere": {[]string{"main/.git"}, func(t *testing.T, st *Store) {
			if err := os.Symlink("gone", st.StatePath(people.SpaceFilesDir)); err != nil {
				t.Fatal(err)
			}
		}, false},
		"a removed user's name": {[]string{"main/.git"}, func(t *testing.T, st *Store) {
			namedWordsWrite(t, st, people.StateDirName+"/removed-users", "[\"bob\"]\n")
		}, false},
		"a user's repository listed": {[]string{"main/.git"}, func(t *testing.T, st *Store) { reposListedIn(t, st.Cfg.Data, "~/alice/home") }, false},
		"a list of repositories that can't be read": {[]string{"main/.git"}, func(t *testing.T, st *Store) {
			namedWordsWrite(t, st, people.StateDirName+"/"+ReposListName, "no line of it\n")
		}, false},
		"no git to read it": {[]string{"main/.git"}, func(t *testing.T, st *Store) { st.Cfg.Caps.History = false }, false},
	} {
		t.Run(name, func(t *testing.T) {
			st, err := startFolderStore(t, "4\n", c.entries...)
			if err != nil {
				t.Fatal(err)
			}
			if err := st.StartFolder(st.Settings()); err != nil {
				t.Fatal(err)
			}
			if err := os.RemoveAll(st.StatePath(people.SpaceFilesDir)); err != nil { // the fixture's file of dev: a new wiki has none
				t.Fatal(err)
			}
			if c.set != nil {
				c.set(t, st)
			}
			err = st.usersLost()
			if err == nil || !strings.Contains(err.Error(), "the users' file is lost") || !strings.Contains(err.Error(), "zonewiki user add NAME") {
				t.Fatalf("%v, want the users' file said lost", err)
			}
			if got := strings.Contains(err.Error(), namedWordsNever); got != c.never {
				t.Errorf("the way of a wiki that never had a user named: %v, want %v: %v", got, c.never, err)
			}
		})
	}
	st, err := startFolderStore(t, "4\n", "main/a.md") // made without git: no history to read
	if err != nil {
		t.Fatal(err)
	}
	st.Cfg.Caps.History = false
	reposListedIn(t, st.Cfg.Data, "main")
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	if err := st.HadUsersBefore(); err != nil {
		t.Fatalf("no history: %v", err)
	}
	if err := os.RemoveAll(st.StatePath(people.SpaceFilesDir)); err != nil {
		t.Fatal(err)
	}
	if err := st.usersLost(); err == nil || strings.Contains(err.Error(), namedWordsNever) {
		t.Errorf("without a history: %v", err)
	}
}

// A naming refused for users the wiki had before says what works in the
// wiki's format, its .zone whole from a backup, never an older Zonewiki.
// A user's commit and a folder of the older layout alike, and one start's
// words with the other doors'; with no format file (user add before the
// first start) nothing is said of what it says.
func TestNamedWordsHadUsersBefore(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for name, c := range map[string]struct {
		format string
		folder bool
		says   string
	}{
		"4, a commit":    {"4 unnamed\n", false, "this wiki had users before (alice made changes in its history), but .zone/format doesn't say that it is named"},
		"none, a commit": {"", false, "this wiki had users before (alice made changes in its history), but .zone/format doesn't say that it is named"},
		"4, a folder":    {"4 unnamed\n", true, "groups/dev holds a folder"},
	} {
		st, err := startFolderStore(t, "4 unnamed\n", "main/.git")
		if err != nil {
			t.Fatal(err)
		}
		if err := st.StartFolder(st.Settings()); err != nil {
			t.Fatal(err)
		}
		if c.folder {
			namedWordsWrite(t, st, "groups/dev/a.md", "x")
		} else {
			namedWordsCommit(t, st, "alice@zone")
		}
		namedWordsWrite(t, st, FormatFileName, c.format)
		if c.format == "" {
			if err := os.Remove(st.FormatPath()); err != nil {
				t.Fatal(err)
			}
		}
		err = st.HadUsersBefore()
		if err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s: %v, want %q", name, err, c.says)
			continue
		}
		if strings.Contains(err.Error(), "Zonewiki 0.8") {
			t.Errorf("%s: Zonewiki 0.8 named: %v", name, err)
		}
		if !strings.Contains(err.Error(), "from one backup") {
			t.Errorf("%s: no backup named: %v", name, err)
		}
	}
}

// Whether a wiki has yet to be named: by the format file's word, or
// by no file (before the first start); a file that can't be read, or says
// a format not served, is an error, never an answer.
func TestNamedWordsNotNamedYet(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		text  string
		want  bool
		fails bool
	}{{"", true, false}, {"1\n", false, true}, {"2\n", false, true}, {"3\n", false, true}, {"4\n", false, false}, {"4 unnamed\n", true, false}, {"4 un\n", false, true}} {
		// Never started: the subject is the folder before its start.
		st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { settleStore(st) })
		if c.text != "" {
			namedWordsWrite(t, st, FormatFileName, c.text)
		}
		if got, err := st.NotNamedYet(); got != c.want || (err != nil) != c.fails {
			t.Errorf("%q: %v, %v; want %v, an error %v", c.text, got, err, c.want, c.fails)
		}
	}
}

// A folder with a .git at its root and files, no wiki: the start's check,
// the commands' and TakeFolder's say one thing, which names what works
// (adopt in a wiki elsewhere; an old wiki's clone runs on with Zonewiki 0.8) and
// never --init, which refuses such a folder. A .git alone gets it from
// the root's own check; one that can't be looked at is an error.
func TestNamedWordsRootRepositoryNamesNoInit(t *testing.T) {
	t.Parallel()
	// Never started: the subject is the folder before its start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	if err := os.RemoveAll(st.Cfg.Data); err != nil || os.Mkdir(st.Cfg.Data, 0o777) != nil {
		t.Fatal("the folder isn't empty")
	}
	namedWordsWrite(t, st, ".git/HEAD", "ref: refs/heads/main\n")
	alone := st.RootRepoError()
	namedWordsWrite(t, st, "a.md", "# A\n")
	files := FormatRefusalIn(st.Cfg.Data)
	for what, err := range map[string]error{"a .git alone": alone, "with files": files} {
		if err == nil {
			t.Fatalf("%s: not refused", what)
		}
		for _, want := range []string{"has a git repository at its root and isn't a wiki yet", "zonewiki space adopt THIS-FOLDER dev", runsOn08} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: %v, want %q", what, err, want)
			}
		}
		if strings.Contains(err.Error(), "--init") {
			t.Errorf("%s: --init named: %v", what, err)
		}
	}
	if !strings.Contains(files.Error(), "it holds files (a.md)") {
		t.Errorf("the files aren't named: %v", files)
	}
	st.FormatRefusal = FormatRefusalIn
	cfg := *st.Cfg
	if err := st.TakeFolder(&cfg); !formatRefusalSame(err, files) {
		t.Errorf("TakeFolder: %v, want %v", err, files)
	}
	if err := st.NewWikiError(); !formatRefusalSame(err, files) {
		t.Errorf("NewWikiError: %v, want %v", err, files)
	}
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, ".git")); err != nil || os.Symlink("gone", filepath.Join(st.Cfg.Data, ".git")) != nil {
		t.Fatal("no .git to nothing")
	}
	if err := FormatRefusalIn(st.Cfg.Data); err == nil || strings.Contains(err.Error(), "--init") {
		t.Errorf("a .git that can't be looked at: %v", err)
	}
}
