package store

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/people"
)

// startKindStore: a store with git and a first commit by Zonewiki, main on
// the list of the repositories it made, whose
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
		reposListedIn(t, st.Cfg.Data, "main")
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
// without any (a file lost, emptied, the last user removed, an old
// no-login line left in their place) it is refused,
// with both ways out.
func TestStartKindOfANamedWiki(t *testing.T) {
	users := startKindUsers(t)
	st := startKindStore(t, "4\n", users)
	t.Setenv("PATH", t.TempDir()) // git asked would fail
	st.Cfg.Caps.History = false
	if kind, err := st.StartKind(); err != nil || kind != Named {
		t.Errorf("with users: %v %v", kind, err)
	}
	for name, text := range map[string]string{"missing": "", "comments only": "# notes\n", "other keys": "locale = de\n", "no-login": "no-login = yes\n"} {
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
	for format, says := range map[string]string{"": GoUp, "1\n": GoUp, "2\n": GoUp, "3\n": GoUp, "5\n": "a newer Zonewiki wrote"} {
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
// history has a user's commit, reachable or not. Pages in private/ or
// groups/ at the top say nothing.
func TestStartKindOfAnUnnamedWikiWithUsers(t *testing.T) {
	t.Parallel()
	users := startKindUsers(t)
	st := startKindStore(t, "4 unnamed\n", users)
	if kind, err := st.StartKind(); err != nil || kind != NameNow {
		t.Errorf("no commit: %v %v", kind, err)
	}
	startKindCommit(t, st, "", "main/p.md")
	if kind, err := st.StartKind(); err != nil || kind != NameNow {
		t.Errorf("Zonewiki's commits: %v %v", kind, err)
	}
	startKindCommit(t, st, "maria", "main/q.md")
	startKindRefusedHadUsers(t, st, "a user's commit")
	if r := gitStoreMain(st).RunGit("reset", "-q", "--hard", "HEAD~1"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	startKindRefusedHadUsers(t, st, "a user's commit no branch reaches")
	st = startKindStore(t, "4 unnamed\n", users)
	writePage(t, st, "private/alice/x.md")
	writePage(t, st, "groups/dev/p.md")
	if kind, err := st.StartKind(); err != nil || kind != NameNow {
		t.Errorf("pages in private/ and groups/: %v %v", kind, err)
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

// What can't be read is an error, never no users: a format file that says no number, a history git can't read
// beside users in the file.
func TestStartKindWhenItCantSay(t *testing.T) {
	users := startKindUsers(t)
	st := startKindStore(t, "4 unnamed\n", users)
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

// A reload that takes the users away is refused, saying what the operator
// can do (loginTakenAway): a named wiki keeps a user.
func TestLoginTakenAwaySaysWhatToDo(t *testing.T) {
	t.Parallel()
	users := &Settings{Users: map[string]*people.User{"alice": {}}}
	if err := loginTakenAway(users, &Settings{}); err == nil || !strings.Contains(err.Error(), "names no user now") ||
		!strings.Contains(err.Error(), "zonewiki user add NAME") {
		t.Errorf("users taken away: %v", err)
	}
	if err := loginTakenAway(&Settings{}, users); err != nil {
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
