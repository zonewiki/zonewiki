package store

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// zoneIgnoreStarted: a new wiki, its stores started and its session key and
// .zone/.gitignore made, and that file's path.
func zoneIgnoreStarted(t *testing.T) (*Store, string) {
	t.Helper()
	st := initFolderStore(t)
	st.Cfg.Init = false
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	st.IgnoreState()
	secretKeyOf(t, st.Cfg.Data)
	return st, st.StatePath(StateIgnoreName)
}

// zoneIgnoreAdded: the paths of .zone/ a git add . in top takes, in a
// repository made there now, which goes again.
func zoneIgnoreAdded(t *testing.T, top string) (added []string) {
	t.Helper()
	startFolderGitInit(t, top)
	defer os.RemoveAll(filepath.Join(top, ".git"))
	if out, err := exec.Command("git", "-C", top, "add", ".").CombinedOutput(); err != nil {
		t.Fatalf("git add: %v %s", err, out)
	}
	out, err := exec.Command("git", "-C", top, "ls-files").Output()
	if err != nil || !strings.Contains(string(out), "main") {
		t.Fatalf("git ls-files: %v, %q; want main/ in it", err, out)
	}
	for _, rel := range strings.Fields(string(out)) {
		if strings.Contains("/"+rel, "/.zone/") {
			added = append(added, rel)
		}
	}
	return added
}

// A repository somebody makes in the wiki's folder or above it, after a
// start, takes nothing of .zone/ (the session key, the password hashes)
// with a git add.
func TestIgnoreStateKeepsZoneOutOfARepositoryAround(t *testing.T) {
	t.Parallel()
	st, _ := zoneIgnoreStarted(t)
	for _, top := range []string{st.Cfg.Data, filepath.Dir(st.Cfg.Data)} {
		if added := zoneIgnoreAdded(t, top); len(added) > 0 {
			t.Errorf("git add . in %s took %v", top, added)
		}
	}
}

// What lies at .zone/.gitignore already stays as it is, a link neither
// followed nor replaced.
func TestIgnoreStateLeavesWhatIsThere(t *testing.T) {
	t.Parallel()
	st, ignore := zoneIgnoreStarted(t)
	away := filepath.Join(t.TempDir(), "away")
	for what, put := range map[string]func() error{
		"other rules":       func() error { return os.WriteFile(ignore, []byte("!config\n"), 0o600) },
		"an empty file":     func() error { return os.WriteFile(ignore, nil, 0o600) },
		"a link to no file": func() error { return os.Symlink(away, ignore) },
		"a folder":          func() error { return os.Mkdir(ignore, 0o700) },
	} {
		if err := os.RemoveAll(ignore); err != nil {
			t.Fatal(err)
		}
		if err := put(); err != nil {
			t.Fatal(err)
		}
		was, err := os.Lstat(ignore)
		if err != nil {
			t.Fatal(err)
		}
		st.IgnoreState()
		if is, err := os.Lstat(ignore); err != nil || !os.SameFile(was, is) || is.Mode() != was.Mode() || is.Size() != was.Size() {
			t.Errorf("%s: changed by the start: %v, %v; was %v", what, is, err, was)
		}
		if _, err := os.Lstat(away); err == nil {
			t.Fatalf("%s: written through the link", what)
		}
	}
}

// Where it can't be written, or looked at, the log says so.
func TestIgnoreStateSaysWhereItCantWrite(t *testing.T) {
	st, ignore := zoneIgnoreStarted(t)
	if err := os.Remove(ignore); err != nil {
		t.Fatal(err)
	}
	zone := filepath.Dir(ignore)
	t.Cleanup(func() { _ = os.Chmod(zone, 0o700) })
	for _, mode := range []os.FileMode{0o500, 0} {
		if err := os.Chmod(zone, mode); err != nil {
			t.Fatal(err)
		}
		if log := finishStderr(t, st.IgnoreState); !strings.Contains(log, ignore+" can't be written") {
			t.Errorf("mode %o: not said in the log: %q", mode, log)
		}
	}
}

// The settings lock, under which the commands before a first start and an
// import write secrets, writes it where it makes .zone/, never in one that
// is there: that is the start's.
func TestSettingsLockIgnoresTheZoneItMakes(t *testing.T) {
	t.Parallel()
	st := initFolderStore(t)
	zone := StateDirIn(st.Cfg.Data)
	if err := os.RemoveAll(zone); err != nil {
		t.Fatal(err)
	}
	for _, makes := range []bool{true, false} {
		h, err := st.LockSettings()
		if err != nil {
			t.Fatal(err)
		}
		h.Unlock()
		if _, err := os.Lstat(st.StatePath(StateIgnoreName)); (err == nil) != makes {
			t.Errorf("the lock made .zone/ %v: its .gitignore: %v", makes, err)
		}
		if makes {
			if err := os.Remove(st.StatePath(StateIgnoreName)); err != nil {
				t.Fatal(err)
			}
		}
	}
}
