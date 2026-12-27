package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/people"
	"zonewiki/internal/spacerepo"
)

// startKindStore: a store with git and a first commit by Zonewiki, whose
// format file says format ("": none) and whose settings are text (a missing file
// for ""), as a start takes them.
func startKindStore(t *testing.T, format, text string) *Store {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	// A folder before its start, as StartKind reads it.
	st := mainByHand(t)
	if format == "" { // an old wiki's: its repository at the top
		if r := st.repoOf("").RunGit("init", "-q"); r.Code != 0 {
			t.Fatal(r.Stderr)
		}
		_ = os.Remove(filepath.Join(st.Cfg.Data, "main"))
	} else {
		oneWaySetUp(t, st)
	}
	if format != "" {
		if err := errors.Join(os.MkdirAll(StateDirIn(st.Cfg.Data), 0o777), os.WriteFile(formatSaidPath(st.Cfg.Data, format), []byte(format), 0o666)); err != nil {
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
	commitFiles(t, st, user, "By "+user, filepath.Join(st.Cfg.Data, rel))
}

// namingStartError: why a start on st, its format file saying it isn't
// named yet and its settings naming a user, doesn't name it; nil where it
// does. For the tests of what the history says (HadUsersBefore).
func namingStartError(t *testing.T, st *Store) error {
	t.Helper()
	if err := WriteUnnamedIn(st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(mustParse(t, startKindUsers(t)))
	if err != nil {
		t.Fatal(err)
	}
	st.StartSettings(s)
	kind, err := st.StartKind()
	if err == nil && kind != NameNow {
		return fmt.Errorf("users, not named yet: answered %v", kind)
	}
	return err
}

// startKindUsers: a settings file with one user.
func startKindUsers(t *testing.T) string {
	t.Helper()
	return "[user alice]\npassword = " + people.HashPassword("alice-pw") + "\n"
}

// The number alone means named: with users it starts without git asked;
// without any (a file lost, emptied, the last user removed, a wiki
// password or an old no-login line left in their place) it is refused,
// with both ways out.
func TestStartKindOfANamedWiki(t *testing.T) {
	users := startKindUsers(t)
	st := startKindStore(t, "4\n", users)
	t.Setenv("PATH", t.TempDir()) // git asked would fail
	st.Cfg.Caps.History = false
	if kind, err := st.StartKind(); err != nil || kind != Named {
		t.Errorf("with users: %v %v", kind, err)
	}
	for name, text := range map[string]string{"missing": "", "comments only": "# notes\n", "other keys": "locale = de\n", "no-login": "no-login = yes\n",
		"a password": "password = " + people.HashPassword("pw") + "\n"} {
		startKindSettings(t, st, text)
		_, err := st.StartKind()
		if err == nil || !strings.Contains(err.Error(), "names no user") || !strings.Contains(err.Error(), "zonewiki user add") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A wiki in any other format, or in none, is neither named nor new to a
// start that got past the folder's checks: an error, in the words of
// those, with users in its settings or without.
func TestStartKindRefusesEveryOtherFormat(t *testing.T) {
	t.Parallel()
	users := startKindUsers(t)
	for format, says := range map[string]string{"": "there is no upgrade", "1\n": "there is no upgrade", "2\n": "there is no upgrade",
		"3\n": "run Zonewiki 0.9's zonewiki format", "5\n": "a newer Zonewiki wrote"} {
		for _, text := range []string{"", users} {
			st := startKindStore(t, format, text)
			if kind, err := st.StartKind(); err == nil || kind != NotNamed || !strings.Contains(err.Error(), says) {
				t.Errorf("format %q, users %v: %v %v, want %q", format, text != "", kind, err, says)
			}
			if notNamed, err := st.NotNamedYet(); format != "" && (err == nil || notNamed || !strings.Contains(err.Error(), says)) {
				t.Errorf("format %q: not named yet: %v %v, want %q", format, notNamed, err, says)
			}
		}
	}
}

// A wiki not named yet with users is named now where nothing says it had
// users before (the CLI named it, or a naming was cut off): not when the
// history has a user's commit, reachable or not, nor when private/ or
// groups/ hold a folder.
func TestStartKindOfAnUnnamedWikiWithUsers(t *testing.T) {
	t.Parallel()
	users := startKindUsers(t)
	st := startKindStore(t, "4 unnamed\n", users)
	if kind, err := st.StartKind(); err != nil || kind != NameNow {
		t.Errorf("no commit: %v %v", kind, err)
	}
	startKindCommit(t, st, "", "main/p.md")
	startKindCommit(t, st, "", "main/groups/x.md") // a page, not a folder
	if kind, err := st.StartKind(); err != nil || kind != NameNow {
		t.Errorf("Zonewiki's commits: %v %v", kind, err)
	}
	startKindCommit(t, st, "maria", "main/q.md")
	startKindRefusedHadUsers(t, st, "a user's commit")
	if r := gitStoreMain(st).RunGit("reset", "-q", "--hard", "HEAD~1"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	startKindRefusedHadUsers(t, st, "a user's commit no branch reaches")
	for _, dir := range []string{"private/bob", "groups/dev"} {
		st := startKindStore(t, "4 unnamed\n", users)
		if err := os.MkdirAll(filepath.Join(st.Cfg.Data, dir), 0o777); err != nil {
			t.Fatal(err)
		}
		if kind, err := st.StartKind(); err != nil || kind != NameNow {
			t.Errorf("%s empty: %v %v", dir, kind, err)
		}
		writePage(t, st, dir+"/p.md")
		startKindRefusedHadUsers(t, st, dir)
		st.Cfg.Caps.History = false
		_ = os.RemoveAll(filepath.Join(st.Cfg.Data, "main", ".git"))
		startKindRefusedHadUsers(t, st, dir+", no .git")
	}
}

// startKindRefusedHadUsers: StartKind refuses to name st, as it had users
// before, and names a backup.
func startKindRefusedHadUsers(t *testing.T, st *Store, what string) {
	t.Helper()
	kind, err := st.StartKind()
	if err == nil || !strings.Contains(err.Error(), "doesn't say that") || !strings.Contains(err.Error(), "from one backup") {
		t.Errorf("%s: %v %v", what, kind, err)
	}
}

// What can't be read is an error, never no users: a private/ that can't be
// listed, a format file that says no number, a history git can't read
// beside users in the file.
func TestStartKindWhenItCantSay(t *testing.T) {
	users := startKindUsers(t)
	st := startKindStore(t, "4 unnamed\n", users)
	loop := filepath.Join(st.Cfg.Data, "private")
	if err := os.Symlink(loop, loop); err != nil {
		t.Fatal(err)
	}
	if kind, err := st.StartKind(); err == nil {
		t.Errorf("private/ can't be listed: %v", kind)
	}
	_ = os.Remove(loop)
	if err := os.WriteFile(st.FormatPath(), []byte("two\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if kind, err := st.StartKind(); err == nil {
		t.Errorf("a format file without a number: %v", kind)
	}
	st = startKindStore(t, "4 unnamed\n", users)
	startKindCommit(t, st, "", "main/p.md")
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

// An old folder counts only where it holds a file outside a dot-named file
// or folder: an empty private/x/, a dot-folder (private/.cache/), a folder
// holding only folders or a .DS_Store held no one's pages, and a wiki with
// users in the settings is named. A folder in it that can't be listed
// refuses, as do a link and a file at any depth.
func TestStartKindCountsOnlyAFolderThatHoldsAFile(t *testing.T) {
	t.Parallel()
	users := startKindUsers(t)
	st := startKindStore(t, "4 unnamed\n", users)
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
	startKindRefusedHadUsers(t, st, "a link deep in private/x/")
	_ = os.Remove(filepath.Join(locked, "link"))
	writePage(t, st, "private/x/y/deep.md")
	startKindRefusedHadUsers(t, st, "a page deep in private/x/")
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
	t.Parallel()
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
	t.Parallel()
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
	if r := gitStoreMain(st).RunGit("repack", "-adq"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	idx, _ := filepath.Glob(filepath.Join(st.Cfg.Data, "main", ".git", "objects", "pack", "*.idx"))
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
	t.Parallel()
	st := startKindStore(t, "4\n", startKindUsers(t))
	startKindCommit(t, st, "alice", "main/a.md")
	idx := startKindLonePack(t, st)
	if kind, err := st.StartKind(); err != nil || kind != Named {
		t.Errorf("a named wiki with a lone pack: %v, %v", kind, err)
	}
	if !pagedisk.Exists(idx) {
		t.Error("the start didn't index the lone pack")
	}
}

// startKindTempPack: the lone pack whose index was idx named as a repack
// names one before its rename (.tmp-*); its index's path then.
func startKindTempPack(t *testing.T, idx string) string {
	t.Helper()
	to := filepath.Join(filepath.Dir(idx), ".tmp-1-"+filepath.Base(idx))
	if err := os.Rename(strings.TrimSuffix(idx, ".idx")+".pack", strings.TrimSuffix(to, ".idx")+".pack"); err != nil {
		t.Fatal(err)
	}
	return to
}

// A pack without its index beside loose copies a power cut emptied (git
// syncs a pack, not the loose objects it is made from): the start indexes
// it, whether it has its final name or a cut repack's, and the commit is
// read from it. What a start stopped half way left of the index is
// written over.
func TestStartKindIndexesALonePackBesideEmptyLooseCopies(t *testing.T) {
	t.Parallel()
	for _, temp := range []bool{false, true} {
		st := startKindStore(t, "4\n", startKindUsers(t))
		startKindCommit(t, st, "alice", "main/a.md")
		head := strings.TrimSpace(gitStoreMain(st).RunGit("rev-parse", "HEAD").Stdout)
		idx := startKindLonePack(t, st)
		if temp {
			idx = startKindTempPack(t, idx)
		}
		loose := filepath.Join(st.Cfg.Data, "main", ".git", "objects", head[:2], head[2:])
		if err := errors.Join(os.MkdirAll(filepath.Dir(loose), 0o777), os.WriteFile(loose, nil, 0o444),
			os.WriteFile(filepath.Join(filepath.Dir(idx), "tmp_idx_zonewiki"), []byte("cut"), 0o444)); err != nil {
			t.Fatal(err)
		}
		if kind, err := st.StartKind(); err != nil || kind != Named {
			t.Errorf("a cut repack's %v: %v, %v", temp, kind, err)
		}
		if !pagedisk.Exists(idx) {
			t.Errorf("a cut repack's %v: the start didn't index the lone pack", temp)
		}
		if r := gitStoreMain(st).RunGit("cat-file", "commit", head); r.Code != 0 {
			t.Errorf("a cut repack's %v: the commit isn't read from the pack: %s", temp, r.Stderr)
		}
		if left, _ := filepath.Glob(filepath.Join(filepath.Dir(idx), "tmp_*")); len(left) != 0 {
			t.Errorf("a cut repack's %v: left %v", temp, left)
		}
	}
}

// A cut repack's pack that is cut short itself took nothing away: a naming
// and a start pass over it, the start naming it in the log.
func TestStartKindPassesOverACutRepacksPack(t *testing.T) {
	st := startKindStore(t, "4 unnamed\n", "")
	startKindCommit(t, st, "", "main/a.md")
	idx := startKindLonePack(t, st)
	pack := strings.TrimSuffix(idx, ".idx") + ".pack"
	whole, err := os.ReadFile(pack)
	if err != nil {
		t.Fatal(err)
	}
	if r := gitStoreMain(st).RunGit("index-pack", pack); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	cut := filepath.Join(filepath.Dir(pack), ".tmp-1-pack-cut.pack")
	if err := os.WriteFile(cut, whole[:len(whole)/2], 0o444); err != nil {
		t.Fatal(err)
	}
	if err := st.HadUsersBefore(); err != nil {
		t.Errorf("a naming beside a cut repack's pack: %v", err)
	}
	said := finishStderr(t, func() {
		if kind, err := st.StartKind(); err != nil || kind != NotNamed {
			t.Errorf("a start beside a cut repack's pack: %v, %v", kind, err)
		}
	})
	if !strings.Contains(said, cut+") that is cut short") {
		t.Errorf("the log doesn't name the pack passed over: %s", said)
	}
	if !pagedisk.Exists(cut) {
		t.Error("the start took the pack away")
	}
}

// A named wiki's start is refused for a pack it can't index: one cut short
// under its final name, whose objects are lost, and a whole one, a cut
// repack's too, where git fails for another reason (here: a folder where
// it writes the index), which no backup helps.
func TestStartKindRefusesAPackItCantIndex(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ temp, cut bool }{{false, true}, {false, false}, {true, false}} {
		st := startKindStore(t, "4\n", startKindUsers(t))
		startKindCommit(t, st, "alice", "main/a.md")
		idx := startKindLonePack(t, st)
		if c.temp {
			idx = startKindTempPack(t, idx)
		}
		pack, says := strings.TrimSuffix(idx, ".idx")+".pack", "start again"
		if c.cut {
			says = "from a backup"
			startKindCut(t, pack)
		} else if err := os.Mkdir(filepath.Join(filepath.Dir(idx), "tmp_idx_zonewiki"), 0o777); err != nil {
			t.Fatal(err)
		}
		if _, err := st.StartKind(); err == nil || !strings.Contains(err.Error(), pack) || !strings.Contains(err.Error(), says) ||
			strings.Contains(err.Error(), "backup") != c.cut {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

// startKindCut: the pack cut in half.
func startKindCut(t *testing.T, pack string) {
	t.Helper()
	info, err := os.Stat(pack)
	if err := errors.Join(err, os.Chmod(pack, 0o644)); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(pack, info.Size()/2); err != nil {
		t.Fatal(err)
	}
}

// packCut goes by the checksum of the repository's object format, SHA-1's
// or SHA-256's; a pack shorter than one is cut short, and one that can't
// be read (here: a folder) is an error, never cut short.
func TestPackCutGoesByThePacksChecksum(t *testing.T) {
	t.Parallel()
	sha256, _ := sha256Repo(t)
	for name, st := range map[string]*Store{"sha1": startKindStore(t, "4\n", startKindUsers(t)), "sha256": sha256} {
		startKindCommit(t, st, "alice", "main/a.md")
		pack := strings.TrimSuffix(startKindLonePack(t, st), ".idx") + ".pack"
		r := Repo{gitStoreMain(st).gitRepo()}
		git, err := spacerepo.HistoryGit(r.Dir)
		if err != nil {
			t.Fatal(err)
		}
		is := func(what string, want bool) {
			t.Helper()
			if cut, err := r.packCut(git, pack); err != nil || cut != want {
				t.Errorf("%s, %s: cut short %v, %v", name, what, cut, err)
			}
		}
		is("whole", false)
		startKindCut(t, pack)
		is("half", true)
		if err := os.Truncate(pack, 10); err != nil {
			t.Fatal(err)
		}
		is("10 bytes", true)
		if cut, err := r.packCut(git, filepath.Dir(pack)); err == nil || cut {
			t.Errorf("%s, a folder: cut short %v, %v", name, cut, err)
		}
	}
}

// A naming (zonewiki user add, /setup), which may run beside a running
// Zonewiki's bulk add, writes nothing: a lone pack refuses it, a whole one
// of a repack's too, its index not written.
func TestHadUsersBeforeWritesNoPackIndex(t *testing.T) {
	t.Parallel()
	for _, temp := range []bool{false, true} {
		st := startKindStore(t, "4 unnamed\n", "")
		startKindCommit(t, st, "", "main/a.md")
		idx := startKindLonePack(t, st)
		if temp {
			idx = startKindTempPack(t, idx)
		}
		if err := st.HadUsersBefore(); err == nil || !strings.Contains(err.Error(), "without its index") {
			t.Errorf("a naming beside a lone pack, a repack's %v: %v", temp, err)
		}
		if pagedisk.Exists(idx) {
			t.Errorf("the naming wrote the pack's index, a repack's %v", temp)
		}
	}
}
