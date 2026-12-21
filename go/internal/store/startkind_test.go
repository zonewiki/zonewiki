package store

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
)

// startKindStore: a store with git and a first commit by Zonewiki, at
// format (0: no .zone-format), whose settings are text (a missing file
// for ""), as a start takes them.
func startKindStore(t *testing.T, format int, text string) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	st := testStore(t, nil)
	st.Cfg.Caps.History = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if format != 0 {
		if _, err := st.WriteWikiFormat(format); err != nil {
			t.Fatal(err)
		}
	}
	startKindSettings(t, st, text)
	return st
}

// startKindSettings: the settings file text ("": none) taken as a start
// takes it.
func startKindSettings(t *testing.T, st *Store, text string) {
	t.Helper()
	_ = os.Remove(st.ConfigPath())
	if text != "" {
		if err := os.WriteFile(st.ConfigPath(), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := people.ReadConfigFile(st.ConfigPath())
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	st.StartSettings(s)
}

// startKindCommit: a page committed by user.
func startKindCommit(t *testing.T, st *Store, user, rel string) {
	t.Helper()
	writePage(t, st, rel)
	if err := st.GitCommit(user, "By "+user, filepath.Join(st.Cfg.Data, rel)); err != nil {
		t.Fatal(err)
	}
}

// startKindError: StartKind's error alone, for the tests of the history
// scan (no users, no login: never an answer but NotNamed or an error).
func startKindError(st *Store) error {
	kind, err := st.StartKind()
	if err == nil && kind != NotNamed {
		return fmt.Errorf("no users, answered %v", kind)
	}
	return err
}

// startKindUsers: a settings file with one user.
func startKindUsers(t *testing.T) string {
	t.Helper()
	return "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n"
}

// Format 2 means named: with users it starts without git asked; without
// any (a file lost, emptied, the last user removed, a wiki password or
// an old no-login line left in their place) it is refused, with both ways out.
func TestStartKindOfFormat2(t *testing.T) {
	users := startKindUsers(t)
	st := startKindStore(t, 2, users)
	t.Setenv("PATH", t.TempDir()) // git asked would fail
	st.Cfg.Caps.History = false
	if kind, err := st.StartKind(); err != nil || kind != Named {
		t.Errorf("format 2 with users: %v %v", kind, err)
	}
	for name, text := range map[string]string{"missing": "", "other keys": "locale = de\n", "no-login": "no-login = yes\n",
		"a password": "password = " + people.HashPassword("pw") + "\n"} {
		startKindSettings(t, st, text)
		_, err := st.StartKind()
		if err == nil || !strings.Contains(err.Error(), "name no user") || !strings.Contains(err.Error(), "zonewiki user add") {
			t.Errorf("format 2, %s: %v", name, err)
		}
	}
}

// Format 0 or 1 with users is named now where nothing says it had users
// before (the CLI named it, or a naming was cut off): not when the
// history has a user's commit, reachable or not, nor when private/ or
// groups/ hold a folder. Those are refused, sent to Zonewiki 0.8.
func TestStartKindOfFormat1WithUsers(t *testing.T) {
	users := startKindUsers(t)
	for _, format := range []int{0, 1} {
		st := startKindStore(t, format, users)
		if kind, err := st.StartKind(); err != nil || kind != NameNow {
			t.Errorf("format %d, no commit: %v %v", format, kind, err)
		}
		startKindCommit(t, st, "", "p.md")
		startKindCommit(t, st, "", "groups/x.md") // a page, not a folder
		if kind, err := st.StartKind(); err != nil || kind != NameNow {
			t.Errorf("format %d, Zonewiki's commits: %v %v", format, kind, err)
		}
		startKindCommit(t, st, "maria", "q.md")
		startKindRefusedToOld(t, st, "a user's commit")
		if r := st.RunGit("reset", "-q", "--hard", "HEAD~1"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		startKindRefusedToOld(t, st, "a user's commit no branch reaches")
	}
	for _, dir := range []string{"private/bob", "groups/dev"} {
		st := startKindStore(t, 1, users)
		if err := os.MkdirAll(filepath.Join(st.Cfg.Data, dir), 0o777); err != nil {
			t.Fatal(err)
		}
		if kind, err := st.StartKind(); err != nil || kind != NameNow {
			t.Errorf("%s empty: %v %v", dir, kind, err)
		}
		writePage(t, st, dir+"/p.md")
		startKindRefusedToOld(t, st, dir)
		st.Cfg.Caps.History = false
		_ = os.RemoveAll(filepath.Join(st.Cfg.Data, ".git"))
		startKindRefusedToOld(t, st, dir+", no .git")
	}
}

// startKindRefusedToOld: StartKind refuses st and sends it to 0.8.
func startKindRefusedToOld(t *testing.T, st *Store, what string) {
	t.Helper()
	kind, err := st.StartKind()
	if err == nil || !strings.Contains(err.Error(), "Zonewiki 0.8") || strings.Contains(err.Error(), "0.7") {
		t.Errorf("%s: %v %v", what, kind, err)
	}
}

// Format 0 or 1 without users isn't named yet, unless its users' file was
// lost: a user's commit, or with no .git old folders. A wiki password or
// an old no-login line doesn't say the file wasn't lost: such a wiki is
// refused too, as its naming would be (HadUsersBefore).
func TestStartKindOfFormat1WithoutUsers(t *testing.T) {
	st := startKindStore(t, 1, "")
	startKindCommit(t, st, "", "private/x/p.md") // a 0.8 wiki's own pages there
	if kind, err := st.StartKind(); err != nil || kind != NotNamed {
		t.Errorf("Zonewiki's commits, old folders: %v %v", kind, err)
	}
	startKindCommit(t, st, "maria", "q.md")
	if _, err := st.StartKind(); err == nil || !strings.Contains(err.Error(), "maria made changes") {
		t.Errorf("a user's commit: %v", err)
	}
	for _, text := range []string{"no-login = yes\n", "password = " + people.HashPassword("pw") + "\n"} {
		startKindSettings(t, st, text)
		if _, err := st.StartKind(); err == nil || !strings.Contains(err.Error(), "maria made changes") ||
			strings.Contains(err.Error(), "no-login") {
			t.Errorf("%q, a user's commit: %v", text, err)
		}
	}
	bare := testStore(t, nil)
	startKindSettings(t, bare, "")
	if kind, err := bare.StartKind(); err != nil || kind != NotNamed {
		t.Errorf("no .git, no old folders: %v %v", kind, err)
	}
	writePage(t, bare, "groups/dev/p.md")
	if _, err := bare.StartKind(); err == nil || !strings.Contains(err.Error(), "settings file") {
		t.Errorf("no .git, old folders: %v", err)
	}
	startKindSettings(t, bare, "no-login = yes\n")
	if _, err := bare.StartKind(); err == nil || !strings.Contains(err.Error(), "settings file") {
		t.Errorf("no .git, old folders, no-login: %v", err)
	}
}

// What can't be read is an error, never no users: a private/ that can't be
// listed, a format file that says no number, a history git can't read
// beside users in the file.
func TestStartKindWhenItCantSay(t *testing.T) {
	users := startKindUsers(t)
	st := startKindStore(t, 1, users)
	loop := filepath.Join(st.Cfg.Data, "private")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	if kind, err := st.StartKind(); err == nil {
		t.Errorf("private/ can't be listed: %v", kind)
	}
	startKindSettings(t, st, "")
	if kind, err := st.StartKind(); err == nil {
		t.Errorf("private/ can't be listed, no users: %v", kind)
	}
	_ = os.Remove(loop)
	if err := os.WriteFile(st.FormatPath(), []byte("two\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if kind, err := st.StartKind(); err == nil {
		t.Errorf("a format file without a number: %v", kind)
	}
	st = startKindStore(t, 1, users)
	startKindCommit(t, st, "", "p.md")
	st.Cfg.Caps.History = false // a .git, no git on the PATH
	if kind, err := st.StartKind(); err == nil {
		t.Errorf("users, a history and no git: %v", kind)
	}
	st.Cfg.Caps.History = true
	t.Setenv("PATH", t.TempDir())
	if kind, err := st.StartKind(); err == nil {
		t.Errorf("users, a git that can't start: %v", kind)
	}
}

// A wiki copied without its dot-files (no .git, no .zone-format, no
// settings) that holds a folder in spaces/ had users: a made space's
// (spaces/team/) or a user's (spaces/~/alice/). It is refused, saying what
// to do, else their pages were everyone's; so is a wiki never named run
// without git that holds one, with an old no-login line too. A spaces/
// that can't be listed is refused too. So is a copy of a wiki on a space's
// paths (format 4): a user's folder (~/alice/) or a space's at its top
// (garden/).
func TestStartKindOfACopyWithUsersFolders(t *testing.T) {
	st := testStore(t, nil)
	startKindSettings(t, st, "")
	writePage(t, st, "spaces/team/plan.md") // the old layout, as a copy without its dot-files keeps it
	kind, err := st.StartKind()
	if err == nil || !strings.Contains(err.Error(), "spaces/team holds a folder") {
		t.Errorf("no .git, a made space's folder: %v %v", kind, err)
	}
	for _, says := range []string{"copy it again with its hidden files (.git, .zone/, .zone-format)", "rename or remove the other folders at its top and in spaces/",
		"if it really is a new wiki, not named yet", "a copy of a named wiki"} {
		if err != nil && !strings.Contains(err.Error(), says) {
			t.Errorf("the refusal doesn't say %q: %v", says, err)
		}
	}
	if err := os.RemoveAll(filepath.Join(st.Cfg.Data, "spaces", "team")); err != nil {
		t.Fatal(err)
	}
	writePage(t, st, "spaces/~/alice/diary.md")
	if kind, err := st.StartKind(); err == nil || !strings.Contains(err.Error(), "spaces/~") {
		t.Errorf("no .git, a user's folder: %v %v", kind, err)
	}
	startKindSettings(t, st, "no-login = yes\n")
	if _, err := st.StartKind(); err == nil || !strings.Contains(err.Error(), "spaces/~") {
		t.Errorf("no .git, a user's folder, no-login: %v", err)
	}
	for _, c := range []struct{ rel, says string }{
		{"~/alice/home/diary.md", "~ holds a folder"},
		{"garden/plan.md", "garden holds a folder"},
		{"garden/deep/plan.md", "garden holds a folder"},
	} {
		st := testStore(t, nil)
		startKindSettings(t, st, "")
		writePage(t, st, c.rel)
		if kind, err := st.StartKind(); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("no .git, %s: %v %v, want refused, naming %s", c.rel, kind, err, c.says)
		}
	}
	st = testStore(t, nil)
	startKindSettings(t, st, "")
	loop := filepath.Join(st.Cfg.Data, "spaces")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	if kind, err := st.StartKind(); err == nil {
		t.Errorf("spaces/ can't be listed: %v", kind)
	}
}

// A wiki never named whose start hasn't made it format 4 yet holds only
// what Zonewiki or --init puts there (main/ with its pages, .zone/,
// _assets/): never named, though no folder of it has a history. A top
// folder that can't be listed, or the top, refuses.
func TestStartKindOfANewWikiBeforeItsFormat(t *testing.T) {
	st := testStore(t, nil)
	startKindSettings(t, st, "")
	for _, rel := range []string{"main/index.md", "main/notes/a.md", "_assets/logo.png", ".zone/secret"} {
		writePage(t, st, rel)
	}
	if kind, err := st.StartKind(); err != nil || kind != NotNamed {
		t.Errorf("a new wiki's folders: %v %v, want never named", kind, err)
	}
	wiki := startKindFailingFS{os.DirFS(st.Cfg.Data), "garden/deep"}
	writePage(t, st, "garden/deep/plan.md")
	if folder, err := firstFolder(wiki, "."); err == nil || !strings.Contains(err.Error(), "garden/ can't be listed") {
		t.Errorf("a top folder that can't be listed: %q %v, want refused", folder, err)
	}
	if folder, err := firstFolder(startKindFailingFS{os.DirFS(st.Cfg.Data), "."}, "."); err == nil {
		t.Errorf("the top that can't be listed: %q, want refused", folder)
	}
}

// An old folder counts only where it holds a file outside a dot-named file
// or folder: an empty private/x/, a dot-folder (private/.cache/), a folder
// holding only folders or a .DS_Store held no one's pages, and a wiki with
// users in the settings is named. A folder in it that can't be listed
// refuses, as do a link and a file at any depth.
func TestStartKindCountsOnlyAFolderThatHoldsAFile(t *testing.T) {
	users := startKindUsers(t)
	st := startKindStore(t, 1, users)
	for _, dir := range []string{"private/x/y", "private/.cache/z", "groups/dev"} {
		if err := os.MkdirAll(filepath.Join(st.Cfg.Data, filepath.FromSlash(dir)), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range []string{"private/.cache/z/p.md", "private/x/.DS_Store", "groups/dev/.git/HEAD"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(st.Cfg.Data, filepath.FromSlash(file))), 0o777); err != nil ||
			os.WriteFile(filepath.Join(st.Cfg.Data, filepath.FromSlash(file)), nil, 0o666) != nil {
			t.Fatal(file)
		}
	}
	if kind, err := st.StartKind(); err != nil || kind != NameNow {
		t.Errorf("empty and dot-named only: %v %v", kind, err)
	}
	locked := filepath.Join(st.Cfg.Data, "private", "x", "y")
	if modetest.FolderModeHolds(t) {
		if err := os.Chmod(locked, 0); err != nil {
			t.Fatal(err)
		}
		if kind, err := st.StartKind(); err == nil || !strings.Contains(err.Error(), "private/x/ can't be listed") {
			t.Errorf("a folder that can't be listed: %v %v", kind, err)
		}
		_ = os.Chmod(locked, 0o777)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(locked, "link")); err != nil {
		t.Fatal(err)
	}
	startKindRefusedToOld(t, st, "a link deep in private/x/")
	_ = os.Remove(filepath.Join(locked, "link"))
	writePage(t, st, "private/x/y/deep.md")
	startKindRefusedToOld(t, st, "a page deep in private/x/")
}

// startKindFailingFS: the wiki's folder, where listing the folder failing
// fails (as one without permission does, which root reads anyway).
type startKindFailingFS struct {
	fs.FS
	failing string
}

func (f startKindFailingFS) ReadDir(name string) ([]fs.DirEntry, error) {
	if name == f.failing {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: syscall.EACCES}
	}
	return fs.ReadDir(f.FS, name)
}

// A folder deep in private/ that can't be listed refuses, never reads as
// one without a page: for root too (the fault is the listing's own).
func TestStartKindFolderThatCantBeListedRefuses(t *testing.T) {
	data := t.TempDir()
	for _, dir := range []string{"private/x/y", "groups/dev"} {
		if err := os.MkdirAll(filepath.Join(data, filepath.FromSlash(dir)), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	wiki := startKindFailingFS{os.DirFS(data), "private/x/y"}
	if held, err := heldFile(wiki, "private/x"); err == nil || held {
		t.Errorf("heldFile: %v %v", held, err)
	}
	if folder, err := firstFolder(wiki, "private"); err == nil || !strings.Contains(err.Error(), "private/x/ can't be listed") {
		t.Errorf("firstFolder: %q %v", folder, err)
	}
	if folder, err := firstFolder(os.DirFS(data), "private"); err != nil || folder != "" {
		t.Errorf("without the fault: %q %v", folder, err)
	}
}

// A reload that takes the users or the wiki's password away is refused,
// each saying what the operator can do (loginTakenAway): a named wiki
// keeps a user; one not named yet keeps its password until it is named.
func TestLoginTakenAwaySaysWhatToDo(t *testing.T) {
	users := &Settings{Users: map[string]*people.User{"alice": {}}}
	if err := loginTakenAway(users, &Settings{}); err == nil || !strings.Contains(err.Error(), "names no user now") ||
		!strings.Contains(err.Error(), "zonewiki user add NAME") {
		t.Errorf("users taken away: %v", err)
	}
	password := &Settings{PasswordHash: "x"}
	if err := loginTakenAway(password, &Settings{}); err == nil || !strings.Contains(err.Error(), "takes the wiki's password away") ||
		!strings.Contains(err.Error(), "setup page") || !strings.Contains(err.Error(), "zonewiki user add NAME") ||
		strings.Contains(err.Error(), "without a login") {
		t.Errorf("password taken away: %v", err)
	}
	if err := loginTakenAway(password, &Settings{Users: users.Users}); err != nil {
		t.Errorf("named: %v", err)
	}
}

// startKindLonePack: st's history repacked into one pack, whose index is
// then taken away; the index's path.
func startKindLonePack(t *testing.T, st *Store) string {
	t.Helper()
	if r := st.RunGit("repack", "-adq"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	idx, _ := filepath.Glob(filepath.Join(st.Cfg.Data, ".git", "objects", "pack", "*.idx"))
	if len(idx) != 1 {
		t.Fatalf("packs: %v", idx)
	}
	if err := os.Remove(idx[0]); err != nil {
		t.Fatal(err)
	}
	return idx[0]
}

// Every start mends a pack that lost its index (a bulk add or a repack
// stopped between the two renames), a named wiki's too: git indexes it
// again, and the start goes on.
func TestStartKindIndexesALonePackOfANamedWiki(t *testing.T) {
	st := startKindStore(t, SpacesFormat, startKindUsers(t))
	startKindCommit(t, st, "alice", "a.md")
	idx := startKindLonePack(t, st)
	if kind, err := st.StartKind(); err != nil || kind != Named {
		t.Errorf("a named wiki with a lone pack: %v, %v", kind, err)
	}
	if !pagefiles.Exists(idx) {
		t.Error("the start didn't index the lone pack")
	}
}

// A naming (zonewiki user add, /setup), which may run beside a running
// Zonewiki's bulk add, writes nothing: a lone pack refuses it, its index
// not written.
func TestHadUsersBeforeWritesNoPackIndex(t *testing.T) {
	st := startKindStore(t, 1, "")
	startKindCommit(t, st, "", "a.md")
	idx := startKindLonePack(t, st)
	if err := st.HadUsersBefore(); err == nil || !strings.Contains(err.Error(), "without its index") {
		t.Errorf("a naming beside a lone pack: %v", err)
	}
	if pagefiles.Exists(idx) {
		t.Error("the naming wrote the pack's index")
	}
}
