//go:build unix

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/modetest"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// formatFrameWiki: a stopped wiki in format 3 with the user alice, the
// space dev (spaces/dev/b.md) and a main space's page a.md, all
// committed; its folder and environment.
func formatFrameWiki(t *testing.T) (string, func(string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	getenv := func(k string) string {
		if k == "ZONE_DATA" {
			return dir
		}
		return ""
	}
	if code := userMain(wiki.NewWiki(), []string{"add", "alice"}, getenv, strings.NewReader("password\npassword\n"), io.Discard, io.Discard); code != 0 {
		t.Fatal("user add alice")
	}
	if code := spaceMain(wiki.NewWiki(), []string{"add", "dev", "+alice:owns"}, getenv, io.Discard, io.Discard); code != 0 {
		t.Fatal("space add dev")
	}
	if err := os.Remove(filepath.Join(dir, ".zone", store.StateIgnoreName)); err != nil { // no build of format 3 wrote one
		t.Fatal(err)
	}
	for rel, text := range map[string]string{"a.md": "# A\n", "spaces/dev/b.md": "# B\n", ".gitignore": ".zone/\n", store.OldFormatFileName: "3\n"} {
		formatFrameWrite(t, dir, rel, text)
	}
	formatFrameGit(t, dir, "init", "-q")
	history.ExcludeState(dir) // as every start leaves it
	formatFrameCommit(t, dir)
	return dir, getenv
}

// formatFrameWrite writes text to rel in dir, its folders made.
func formatFrameWrite(t *testing.T, dir, rel, text string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// formatFrameSpace: the made space name, alice's, with its file as
// a build of format 3's space add writes it (this release's refuses an older
// wiki).
func formatFrameSpace(t *testing.T, dir, name string) {
	t.Helper()
	formatFrameWrite(t, dir, ".zone/spaces/"+name, "members = alice:owns\n")
}

// formatFrameFormat: the frame's wiki says format text where a wiki in
// it does: a number below 4, or none, in the old root file
// (store.OldFormatFileName), as the builds of that format write it; 4 or more in
// .zone/format, the root file gone, as the switch leaves it.
func formatFrameFormat(t *testing.T, dir, text string) {
	t.Helper()
	if n, err := strconv.Atoi(strings.TrimSpace(text)); err != nil || n < store.ReposFormat {
		formatFrameWrite(t, dir, store.OldFormatFileName, text)
		return
	}
	if err := os.Remove(filepath.Join(dir, store.OldFormatFileName)); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	formatFrameWrite(t, dir, store.FormatFileName, text)
}

// formatFrameLink: the root format file of the wiki in dir made a link to to.
func formatFrameLink(t *testing.T, dir, to string) {
	t.Helper()
	p := filepath.Join(dir, store.OldFormatFileName)
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if err := os.Symlink(to, p); err != nil {
		t.Fatal(err)
	}
}

// formatFrameGit runs git in dir, without its automatic maintenance: after
// a commit, git 2.56's default maintenance strategy (geometric) runs tasks
// that take objects/maintenance.lock, there or gone a moment later, which
// made a snapshot of the wiki differ.
func formatFrameGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	pre := []string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@x", "-c", "maintenance.auto=false", "-c", "gc.auto=0"}
	if out, err := exec.Command("git", append(pre, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// formatFrameCommit commits everything in dir.
func formatFrameCommit(t *testing.T, dir string) {
	t.Helper()
	formatFrameGit(t, dir, "add", "-A")
	formatFrameGit(t, dir, "commit", "-q", "-m", "x")
}

// formatFrameRun runs zonewiki format with args, the system answering
// as sys changes it (nil: the system's own), its exit code, stdout and
// stderr.
func formatFrameRun(t *testing.T, getenv func(string) string, sys func(*formatSystem), args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	r, code := formatOptions(args, &out, &errs)
	if r == nil {
		return code, out.String(), errs.String()
	}
	if sys != nil {
		sys(&r.sys)
	}
	code = r.main(wiki.NewWiki(), getenv)
	return code, out.String(), errs.String()
}

// formatFrameDenied: a system answer for a path (by its last names, as
// spaces/dev), which a mode can't make fail for root: the tests run as
// root and as a user, so what can't be read or written is the system's
// answer, not a mode.
func formatFrameDenied(p, rel string) error {
	if strings.HasSuffix(filepath.ToSlash(p), "/"+rel) {
		return &fs.PathError{Op: "open", Path: p, Err: fs.ErrPermission}
	}
	return nil
}

// formatFrameOtherOwner gives dir to another user, as root can, or else
// points its .git at a folder root owns (as git's gitdir file may), which
// the owner check reads as another user's: the tests run as root and as a
// user alike.
func formatFrameOtherOwner(t *testing.T, dir string) {
	t.Helper()
	if os.Geteuid() == 0 {
		if err := os.Lchown(dir, 54321, -1); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Lchown(dir, 0, -1) })
		return
	}
	if err := os.Rename(filepath.Join(dir, ".git"), filepath.Join(dir, ".zone", "git")); err != nil {
		t.Fatal(err)
	}
	formatFrameWrite(t, dir, ".git", "gitdir: /\n")
}

// Every reason of design-6c 6.1 refuses a run before it writes, exit 3,
// with its word on a line of its own: refused: <word>: <text>.
func TestFormatRefusesEachReason(t *testing.T) {
	noRoom := func(s *formatSystem) { s.free = func(string) (uint64, error) { return 10, nil } }
	cantTell := func(s *formatSystem) { s.free = func(string) (uint64, error) { return 0, errors.New("no statfs") } }
	unreadable := func(rel string) func(*formatSystem) {
		return func(s *formatSystem) {
			open := s.open
			s.open = func(p string) (*os.File, error) {
				if err := formatFrameDenied(p, rel); err != nil {
					return nil, err
				}
				return open(p)
			}
		}
	}
	unwritable := func(rel string) func(*formatSystem) {
		return func(s *formatSystem) {
			s.canWrite = func(p string) error {
				if err := formatFrameDenied(p, rel); err != nil {
					return err
				}
				return store.CanWrite(p)
			}
		}
	}
	elsewhere := func(rel string) func(*formatSystem) {
		return func(s *formatSystem) {
			s.device = func(a, b string) (bool, error) {
				if formatFrameDenied(a, rel) != nil {
					return false, nil
				}
				return store.SameMount(a, b)
			}
		}
	}
	mountUnknown := func(rel string) func(*formatSystem) {
		return func(s *formatSystem) {
			s.device = func(a, b string) (bool, error) {
				if err := formatFrameDenied(a, rel); err != nil {
					return false, err
				}
				return store.SameMount(a, b)
			}
		}
	}
	unlistableDir := func(rel string) func(*formatSystem) { // rel "": the wiki's root, the folder with .git
		return func(s *formatSystem) {
			s.readDir = func(p string) ([]os.DirEntry, error) {
				if _, err := os.Lstat(filepath.Join(p, ".git")); rel == "" && err == nil {
					return nil, &fs.PathError{Op: "open", Path: p, Err: fs.ErrPermission}
				}
				if err := formatFrameDenied(p, rel); rel != "" && err != nil {
					return nil, err
				}
				return os.ReadDir(p)
			}
		}
	}
	spaceEntry := func(rel string, folder bool) func(t *testing.T, dir string) {
		return func(t *testing.T, dir string) {
			p := filepath.Join(dir, ".zone", "spaces", filepath.FromSlash(rel))
			if !folder {
				formatFrameWrite(t, dir, ".zone/spaces/"+rel, "title = X\n")
				return
			}
			if err := os.MkdirAll(p, 0o777); err != nil {
				t.Fatal(err)
			}
		}
	}
	unlistable := func(s *formatSystem) { // git's answer to a folder it can't open: a warning, exit 0
		git := s.git
		s.git = func(dir string, args ...string) store.GitResult {
			res := git(dir, args...)
			if args[0] == "ls-files" {
				res.Stderr += "warning: could not open directory 'spaces/dev/new/': Permission denied\n"
			}
			return res
		}
	}
	for _, c := range []struct {
		name, word string
		setup      func(t *testing.T, dir string)
		args       []string
		sys        func(*formatSystem)
	}{
		{"running", "running", func(t *testing.T, dir string) {
			lock, err := store.LockFolder(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { lock.Close() })
		}, nil, nil},
		{"sqlite's database", "store", func(t *testing.T, dir string) { formatFrameWrite(t, dir, store.DBName, "") }, nil, nil},
		{"an unfinished import", "import", func(t *testing.T, dir string) { formatFrameWrite(t, dir, store.ImportDirName+"/a.md", "# A\n") }, nil, nil},
		{"format 2", "format", func(t *testing.T, dir string) { formatFrameFormat(t, dir, "2\n") }, nil, nil},
		{"format 5", "format", func(t *testing.T, dir string) { formatFrameFormat(t, dir, "5\n") }, nil, nil},
		{"format unreadable", "format", func(t *testing.T, dir string) { formatFrameFormat(t, dir, "three\n") }, nil, nil},
		{"a root format file that is a link", "format", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, "fmt.txt", "3\n")
			formatFrameLink(t, dir, "fmt.txt")
		}, nil, nil},
		{"format 3 in .zone/format alone", "format", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, store.FormatFileName, "3\n")
			if err := os.Remove(filepath.Join(dir, store.OldFormatFileName)); err != nil {
				t.Fatal(err)
			}
		}, nil, nil},
		{"format 3 in both files", "format", func(t *testing.T, dir string) { formatFrameWrite(t, dir, store.FormatFileName, "3\n") }, nil, nil},
		{"0.8's journal", "format", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".zone/spaces-move.json", "{}") }, nil, nil},
		{"format 4 cut off", "format", func(t *testing.T, dir string) {
			formatFrameFormat(t, dir, "4\n")
			formatFrameWrite(t, dir, ".zone/format-journal.json", `{"step":"switch"}`)
		}, nil, nil},
		{"journal unreadable", "format", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".zone/format-journal.json", `{`) }, nil, nil},
		{"no .git", "git", func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, ".git"), filepath.Join(dir, ".zone", "git")); err != nil {
				t.Fatal(err)
			}
		}, nil, nil},
		{"mid-merge", "git", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".git/MERGE_HEAD", "0000\n") }, nil, nil},
		{"git broken", "git", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".git/HEAD", "nonsense\n") }, nil, nil},
		{"kept aside", "aside", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".zone/aside/kept-1/a.md", "# A\n") }, nil, nil},
		{"reserved", "reserved", func(t *testing.T, dir string) {
			formatFrameSpace(t, dir, "groups")
		}, nil, nil},
		{"rename of no space", "rename", nil, []string{"--rename", "nosuch=x"}, nil},
		{"rename onto a space", "collision", func(t *testing.T, dir string) {
			formatFrameSpace(t, dir, "docs")
		}, []string{"--rename", "dev=docs"}, nil},
		{"no users", "no-users", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".zone/config", "") }, nil, nil},
		{"settings unreadable", "settings", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".zone/config", "[user\n") }, nil, nil},
		{"link leaving the wiki", "owner", func(t *testing.T, dir string) {
			if err := os.Symlink("/etc/passwd", filepath.Join(dir, "out.md")); err != nil {
				t.Fatal(err)
			}
		}, nil, nil},
		{"link leading nowhere", "owner", func(t *testing.T, dir string) {
			if err := os.Symlink("gone.md", filepath.Join(dir, "nowhere.md")); err != nil {
				t.Fatal(err)
			}
		}, nil, nil},
		{"a path through a file", "owner", func(t *testing.T, dir string) {
			if err := os.RemoveAll(filepath.Join(dir, "spaces", "dev")); err != nil {
				t.Fatal(err)
			}
			formatFrameWrite(t, dir, "spaces/dev", "a file where a folder was")
		}, nil, nil},
		{"another user's folder", "owner", formatFrameOtherOwner, nil, nil},
		{"a page unreadable", "owner", nil, nil, unreadable("a.md")},
		{"a folder of untracked files unlistable", "owner", nil, nil, unlistable},
		{"a root folder unwritable", "owner", nil, nil, unwritable("spaces")},
		{"a root folder on another file system", "disk", nil, nil, elsewhere("spaces")},
		{"a root file on another mount", "disk", nil, nil, elsewhere("a.md")},
		{"a root entry's mount unknown", "disk", nil, nil, mountUnknown("a.md")},
		{".zone's mount unknown", "disk", nil, nil, mountUnknown(".zone")},
		{"the root unlistable", "owner", nil, nil, unlistableDir("")},
		{".zone/spaces unlistable", "space", nil, nil, unlistableDir(".zone/spaces")},
		{"a user's folder of space files unlistable", "space", spaceEntry("~alice/x", false), nil, unlistableDir(".zone/spaces/~alice")},
		{"a folder of space files not a user's", "space", spaceEntry("other", true), nil, nil},
		{"a folder in a user's folder of space files", "space", spaceEntry("~alice/sub", true), nil, nil},
		{"a fifo where a page was", "special", func(t *testing.T, dir string) { // git lists it as the page's, tracked
			if err := os.Remove(filepath.Join(dir, "a.md")); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(filepath.Join(dir, "a.md"), 0o666); err != nil {
				t.Fatal(err)
			}
		}, nil, nil},
		{"a space's file unreadable", "space", func(t *testing.T, dir string) {
			p := filepath.Join(dir, ".zone", "spaces", "dev")
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("dev", p); err != nil { // a loop: unreadable for root too
				t.Fatal(err)
			}
		}, nil, nil},
		{"aside unreadable", "aside", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".zone/aside", "a file") }, nil, nil},
		{"no room", "disk", nil, nil, noRoom},
		{"free space unknown", "disk", nil, nil, cantTell},
		{".zone unreadable", "disk", func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, ".zone"), filepath.Join(dir, "zone-gone")); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink("nowhere", filepath.Join(dir, ".zone")); err != nil {
				t.Fatal(err)
			}
		}, nil, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, getenv := formatFrameWiki(t)
			if c.setup != nil {
				c.setup(t, dir)
			}
			code, out, errs := formatFrameRun(t, getenv, c.sys, append([]string{"--dry-run"}, c.args...)...)
			if code != formatExitRefused || !strings.Contains("\n"+errs, "\nrefused: "+c.word+": ") || !strings.Contains(out, "refused") {
				t.Errorf("exit %d, want 3 with the word %s:\nstdout: %s\nstderr: %s", code, c.word, out, errs)
			}
		})
	}
}

// Beside a guard that is a link, wherever it leads, a formatted wiki is
// neither "formatted already" nor well by --status: an older Zonewiki
// would serve it once the link leads nowhere.
func TestFormatLinkedGuardIsNoGuard(t *testing.T) {
	for _, to := range []string{"nowhere", store.FormatFileName} {
		dir, getenv := formatFrameWiki(t)
		formatFrameFormat(t, dir, "4\n")
		formatFrameLink(t, dir, to)
		for _, args := range [][]string{nil, {"--status"}} {
			code, out, errs := formatFrameRun(t, getenv, nil, args...)
			if code == 0 || !strings.Contains(errs, "put a plain file saying 4 in the place of") {
				t.Errorf("a link to %s, %v: exit %d: %s %s", to, args, code, out, errs)
			}
		}
	}
}

// An old wiki's root format file that is none is refused as the format,
// never told to be removed as another file of the wiki's is: without it
// an older Zonewiki would serve the wiki as one from before the file.
func TestFormatNeverAdvisesRemovingTheFormatFile(t *testing.T) {
	for name, put := range map[string]func(p string) error{
		"a link leading nowhere": func(p string) error { return os.Symlink("nowhere", p) },
		"a pipe":                 func(p string) error { return syscall.Mkfifo(p, 0o666) },
		"unreadable":             func(p string) error { return os.WriteFile(p, []byte("3\n"), 0) },
	} {
		t.Run(name, func(t *testing.T) {
			dir, getenv := formatFrameWiki(t)
			if name == "unreadable" && !modetest.FolderModeHolds(t) {
				t.Skip("a file's mode keeps nobody out here")
			}
			p := filepath.Join(dir, store.OldFormatFileName)
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			if err := put(p); err != nil {
				t.Fatal(err)
			}
			code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run")
			if code != formatExitRefused || !strings.Contains(errs, "refused: format: .zone-format") || strings.Contains(errs, "remove it") {
				t.Errorf("exit %d: %s", code, errs)
			}
		})
	}
}

// Any error of the folder's lock refuses, not only another holding it (a
// file system without locks): refused as running.
func TestFormatRefusesAnyLockError(t *testing.T) {
	_, getenv := formatFrameWiki(t)
	noLocks := func(s *formatSystem) { s.lock = func(string) (*os.File, error) { return nil, syscall.ENOLCK } }
	code, _, errs := formatFrameRun(t, getenv, noLocks, "--dry-run")
	if code != formatExitRefused || !strings.Contains(errs, "refused: running: the folder's lock can't be had") {
		t.Errorf("exit %d, want 3, running: %s", code, errs)
	}
}

// The disk check counts all the stage writes: room for the files and a
// tenth more, enough before, refuses, since the first commits' objects
// and .zone's copy come on top; the refusal names each part.
func TestFormatDiskNeedCountsTheStage(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "dev/upload.bin", strings.Repeat("x", 1<<20)) // left uncommitted: P1 commits it into the old .git first
	code, out, errs := formatFrameRun(t, getenv, nil, "--dry-run", "--json")
	s := formatSummary{formatCounts: &formatCounts{}}
	if err := json.Unmarshal([]byte(out), &s); code != 0 || err != nil || s.Bytes == 0 {
		t.Fatalf("exit %d, %v: %s %s", code, err, out, errs)
	}
	var zone uint64 // all of .zone, more than the stage keeps of it, and less than the upload
	_ = filepath.WalkDir(filepath.Join(dir, ".zone"), func(_ string, d fs.DirEntry, err error) error {
		if st, e := d.Info(); err == nil && e == nil && d.Type().IsRegular() {
			zone += uint64(st.Size())
		}
		return err
	})
	for _, free := range []uint64{uint64(s.Bytes) + uint64(s.Bytes)/10, (2*uint64(s.Bytes) + zone) * 11 / 10} {
		room := func(sys *formatSystem) { sys.free = func(string) (uint64, error) { return free, nil } }
		code, _, errs = formatFrameRun(t, getenv, room, "--dry-run")
		if code != formatExitRefused || !strings.Contains(errs, "refused: disk: ") {
			t.Fatalf("free %d: exit %d, want 3, disk: %s", free, code, errs)
		}
		for _, part := range []string{"the files", "their first commits", ".zone's files", "left uncommitted", "a tenth more"} {
			if !strings.Contains(errs, part) {
				t.Errorf("the refusal doesn't name %q: %s", part, errs)
			}
		}
	}
}

// A wiki in a format below 4 beside the archive a switch leaves is one
// whose tombstone was lost: the advice is to write 4 into .zone/format,
// never to start Zonewiki on it (which would make the root a repository
// over the spaces' own).
func TestFormatAdvisesTheTombstoneBesideTheArchive(t *testing.T) {
	for _, format := range []string{"", "3\n"} {
		dir, getenv := formatFrameWiki(t)
		if format == "" {
			if err := os.Remove(filepath.Join(dir, store.OldFormatFileName)); err != nil {
				t.Fatal(err)
			}
		} else {
			formatFrameFormat(t, dir, format)
		}
		formatFrameWrite(t, dir, ".zone/archive/before-format-4/git/HEAD", "ref: refs/heads/main\n")
		code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run")
		if code != formatExitRefused || !strings.Contains(errs, "write 4 into "+store.FormatFileName) || strings.Contains(errs, "start Zonewiki once") || strings.Contains(errs, "move it away first") {
			t.Errorf("format %q: exit %d, want 3 saying to write 4: %s", format, code, errs)
		}
	}
}

// .zone on another file system than the wiki's root refuses: the switch
// moves between them by renames (EXDEV). Where no other file system can
// be written to, the system says .zone is on one.
func TestFormatRefusesZoneOnOtherDevice(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	var other string
	for _, c := range []string{"/dev/shm", "/var/tmp", os.TempDir(), fmt.Sprintf("/run/user/%d", os.Getuid())} {
		if same, err := store.SameMount(dir, c); err == nil && !same {
			if d, err := os.MkdirTemp(c, "format-device-"); err == nil {
				other = d
				t.Cleanup(func() { _ = os.RemoveAll(d) })
				break
			}
		}
	}
	var sys func(*formatSystem)
	zone := filepath.Join(dir, ".zone")
	if other == "" {
		sys = func(s *formatSystem) {
			s.device = func(a, b string) (bool, error) {
				real, err := filepath.EvalSymlinks(other)
				return a != real, err
			}
		}
		other = t.TempDir()
	}
	if out, err := exec.Command("cp", "-a", zone+"/.", other).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	if err := os.Rename(zone, filepath.Join(dir, "zone-was")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, zone); err != nil {
		t.Fatal(err)
	}
	code, _, errs := formatFrameRun(t, getenv, sys, "--dry-run")
	if code != formatExitRefused || !strings.Contains(errs, "refused: disk: ") || !strings.Contains(errs, "another file system") {
		t.Errorf("exit %d, want 3, disk: %s", code, errs)
	}
}

// formatFrameSnapshot: every entry under dir (.git and .zone too), each
// with its mode, time and content, and dir's own.
func formatFrameSnapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		st, err := os.Lstat(p)
		if err != nil {
			return err
		}
		sum := ""
		if st.Mode().IsRegular() {
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			sum = fmt.Sprintf("%x", sha256.Sum256(b))
		}
		snap[p] = fmt.Sprint(st.Mode(), st.ModTime().UnixNano(), st.Size(), sum)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

// formatFrameSame fails where after differs from before, naming each.
func formatFrameSame(t *testing.T, before, after map[string]string) {
	t.Helper()
	for p, was := range before {
		if after[p] != was {
			t.Errorf("%s changed: %q, now %q", p, was, after[p])
		}
	}
	for p := range after {
		if _, ok := before[p]; !ok {
			t.Errorf("%s is new", p)
		}
	}
}

// A refused run changes nothing in the folder: not a file, not a time.
func TestFormatRefusedRunChangesNothing(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "left.md", "# Left uncommitted\n")
	before := formatFrameSnapshot(t, dir)
	if code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run", "--rename", "nosuch=x"); code != formatExitRefused {
		t.Fatalf("exit %d, want 3: %s", code, errs)
	}
	formatFrameSame(t, before, formatFrameSnapshot(t, dir))
}

// A wiki an import didn't finish in is part of one: the format refuses it in
// the start's words before it writes anything, so what lies in .zone-import/,
// private pages among it, gets into no commit.
func TestFormatOfAnUnfinishedImportChangesNothing(t *testing.T) {
	for _, args := range [][]string{nil, {"--dry-run"}} {
		dir, getenv := formatFrameWiki(t)
		formatFrameWrite(t, dir, store.ImportDirName+"/spaces/~/alice/diary.md", "# Diary\n")
		before := formatStageSnapshot(t, dir)
		code, _, errs := formatFrameRun(t, getenv, nil, args...)
		if code != formatExitRefused || !strings.Contains(errs, "refused: import: an import didn't finish in "+dir) || !strings.Contains(errs, "Run zonewiki import again") {
			t.Errorf("%v: exit %d, want 3 with the word import: %s", args, code, errs)
		}
		formatFrameSame(t, before, formatStageSnapshot(t, dir))
	}
}

// A dry run reports the plan (its spaces, pages, files no space keeps,
// renames) and changes nothing in the folder but its own locks.
func TestFormatDryRunChangesNothing(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "spaces/x.md", "# Nobody's\n")
	formatFrameWrite(t, dir, "left.md", "# Left uncommitted\n")
	formatFrameGit(t, dir, "add", "spaces/x.md")
	formatFrameGit(t, dir, "commit", "-q", "-m", "orphan")
	if err := os.Remove(filepath.Join(dir, "a.md")); err != nil { // a removal P1 commits
		t.Fatal(err)
	}
	before := formatStageSnapshot(t, dir)
	code, out, errs := formatFrameRun(t, getenv, nil, "--dry-run", "--json", "--rename", "dev=garden")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatStageSnapshot(t, dir))
	s := formatSummary{formatCounts: &formatCounts{}}
	if err := json.Unmarshal([]byte(out), &s); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if s.Result != "dry-run" || s.Pages != 2 || len(s.Orphans) != 1 || s.Orphans[0].Path != "spaces/x.md" || s.Renamed["spaces/dev"] != "garden" {
		t.Errorf("summary %+v", s)
	}
	code, out, _ = formatFrameRun(t, getenv, nil, "--dry-run")
	if code != 0 || !strings.Contains(out, "nothing refuses") || !strings.Contains(out, "spaces/dev -> dev") {
		t.Errorf("exit %d, text summary: %s", code, out)
	}
}

// --status says the format and how far a format got, exit 0, 4 or 5 to
// match (5, with what to run, for every state a start refuses as a switch
// cut off, a journal "done" too); 1 where the journal can't be read.
func TestFormatStatusJSON(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	for _, c := range []struct {
		journal, want string
		code          int
	}{
		{"", `{"format":3,"journal":"none"}`, 0},
		{`{"step":"stage"}`, `{"format":3,"journal":"stage"}`, formatExitStaged},
		{`{"step":"switch"}`, `{"format":3,"journal":"switch"}`, formatExitSwitch},
		{`{"step":"done"}`, `{"format":3,"journal":"done"}`, formatExitSwitch},
		{`{"step":"halfway"}`, "", formatExitFailed},
	} {
		journal := filepath.Join(dir, ".zone", "format-journal.json")
		_ = os.Remove(journal)
		if c.journal != "" {
			formatFrameWrite(t, dir, ".zone/format-journal.json", c.journal)
		}
		code, out, errs := formatFrameRun(t, getenv, nil, "--status", "--json")
		if code != c.code || strings.TrimSpace(out) != c.want {
			t.Errorf("journal %s: exit %d, %q (%s); want %d, %s", c.journal, code, out, errs, c.code, c.want)
		}
	}
	if code, out, _ := formatFrameRun(t, getenv, nil, "--status"); code != formatExitFailed || out != "" {
		t.Errorf("unknown step as text: exit %d, %q", code, out)
	}
	formatFrameWrite(t, dir, ".zone/format-journal.json", `{"step":"done"}`)
	if code, _, errs := formatFrameRun(t, getenv, nil, "--status"); code != formatExitSwitch || !strings.Contains(errs, "run zonewiki format again") {
		t.Errorf("done as text: exit %d, want 5 saying what to run: %s", code, errs)
	}
	formatFrameWrite(t, dir, ".zone/format-journal.json", `{"step":"stage"}`)
	formatFrameWrite(t, dir, ".zone/archive/before-format-4/git/HEAD", "ref: refs/heads/main\n")
	if code, _, errs := formatFrameRun(t, getenv, nil, "--status"); code != formatExitSwitch || !strings.Contains(errs, "write 4 into") {
		t.Errorf("a stage beside the archive: exit %d, want 5 as the start refuses: %s", code, errs)
	}
	newer, getenv := formatFrameWiki(t)
	formatFrameFormat(t, newer, "5\n")
	if code, _, errs := formatFrameRun(t, getenv, nil, "--status"); code != formatExitSwitch || !strings.Contains(errs, "newer Zonewiki") {
		t.Errorf("format 5: exit %d, want 5 as the start refuses: %s", code, errs)
	}
}

// A wiki in format 4 with no format's journal is formatted already: exit
// 0, said so, nothing else checked.
func TestFormatAlreadyFourExitsZero(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameFormat(t, dir, "4\n")
	code, out, errs := formatFrameRun(t, getenv, nil, "--json")
	if code != 0 || !strings.Contains(out, `"result":"already"`) {
		t.Errorf("exit %d, %s %s", code, out, errs)
	}
	code, out, _ = formatFrameRun(t, getenv, nil, "--dry-run")
	if code != 0 || !strings.Contains(out, "format 4 already") {
		t.Errorf("text: exit %d, %s", code, out)
	}
}

// The usage: help exit 0; flags it doesn't take, a --rename that isn't
// OLD=NEW or names a space twice, --status with other flags, --abort with
// another flag exit 2; none changes
// anything. A real run that nothing refuses formats (exit 0), after which
// --status says format 4, exit 0.
func TestFormatUsage(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	for _, c := range []struct {
		args []string
		code int
	}{
		{[]string{"--help"}, 0},
		{[]string{"--bogus"}, formatExitUsage},
		{[]string{"--dry-run", "extra"}, formatExitUsage},
		{[]string{"--dry-run", "--rename", "dev"}, formatExitUsage},
		{[]string{"--dry-run", "--rename", "dev=a", "--rename", "dev=b"}, formatExitUsage},
		{[]string{"--status", "--dry-run"}, formatExitUsage},
		{[]string{"--dry-run", "--max-time", "-1m"}, formatExitUsage},
		{[]string{"--abort", "--dry-run"}, formatExitUsage},
	} {
		before := formatStageSnapshot(t, dir)
		if code, out, errs := formatFrameRun(t, getenv, nil, c.args...); code != c.code {
			t.Errorf("%v: exit %d, want %d: %s %s", c.args, code, c.code, out, errs)
		}
		formatFrameSame(t, before, formatStageSnapshot(t, dir))
	}
	if code, out, errs := formatFrameRun(t, getenv, nil, "--max-time", "10m"); code != 0 || !strings.Contains(out, "formatted:") {
		t.Errorf("--max-time 10m: exit %d, want 0: %s %s", code, out, errs)
	}
	if code := formatMain(wiki.NewWiki(), []string{"--status"}, getenv, io.Discard, io.Discard); code != 0 {
		t.Errorf("formatMain --status: exit %d", code)
	}
}

// A store's new key beside a folder of the main space's of its name
// refuses nothing, renamed or not: the switch moves the main space's
// folders into the archive before it puts the stores at the root.
func TestFormatKeyBesideAMainFolder(t *testing.T) {
	for _, c := range []struct {
		name, folder string
		args         []string
	}{
		{"renamed", "Docs", []string{"--rename", "dev=docs"}},
		{"not renamed", "dev", nil},
		{"not renamed, other case", "DEV", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, getenv := formatFrameWiki(t)
			formatFrameWrite(t, dir, c.folder+"/c.md", "# C\n")
			if code, out, errs := formatFrameRun(t, getenv, nil, append([]string{"--dry-run"}, c.args...)...); code != 0 {
				t.Errorf("exit %d, want 0:\n%s%s", code, out, errs)
			}
		})
	}
}

// A wiki whose git still tracks files of .zone/ (of a Zonewiki before
// they were kept out, or added by hand), there on disk or not, refuses
// with what to do, nothing changed: not one of them may get into a
// space's first commit. The commands it names take them out of git and
// leave them on the disk, after which the wiki is formatted.
func TestFormatTrackedStateRefused(t *testing.T) {
	for name, gone := range map[string]bool{"there": false, "gone from the disk": true} {
		t.Run(name, func(t *testing.T) {
			dir, getenv := formatFrameWiki(t)
			formatFrameWrite(t, dir, ".zone/oldconfig", "[user alice]\n")
			formatFrameGit(t, dir, "add", "-f", ".zone/oldconfig", ".zone/config")
			formatFrameGit(t, dir, "-c", "user.name=x", "-c", "user.email=x@x", "commit", "-q", "-m", "By hand")
			if gone {
				if err := os.Remove(filepath.Join(dir, ".zone", "oldconfig")); err != nil {
					t.Fatal(err)
				}
			}
			before := formatFrameSnapshot(t, dir)
			for _, args := range [][]string{{"--dry-run"}, nil} {
				code, _, errs := formatFrameRun(t, getenv, nil, args...)
				if code != formatExitRefused || !strings.Contains(errs, "refused: git: the wiki's git keeps .zone/config, .zone/oldconfig") ||
					!strings.Contains(errs, "git rm -r -q --cached .zone, then git commit") || strings.Contains(errs, "Zonewiki 0.9") {
					t.Errorf("%v: exit %d: %s", args, code, errs)
				}
			}
			formatFrameSame(t, before, formatFrameSnapshot(t, dir))
			formatFrameGit(t, dir, "rm", "-r", "-q", "--cached", ".zone") // as the refusal says
			formatFrameGit(t, dir, "commit", "-q", "-m", "Take .zone out of git")
			if _, err := os.Stat(filepath.Join(dir, ".zone", "config")); err != nil {
				t.Fatalf("the settings file went from the disk: %v", err)
			}
			if code, _, errs := formatStageRun(t, getenv, nil); code != 0 {
				t.Errorf("after the commands: exit %d: %s", code, errs)
			}
		})
	}
}

// A wiki in a format before 3, or without one, is refused in the start's
// words (no upgrade, it runs on with Zonewiki 0.8), never told to be
// started or formatted, by adopt too; a folder that holds no wiki is said
// to hold none. A move into spaces/ that 0.8 began is 0.8's to finish, and
// beside format 3, where 0.8 opens nothing, a backup's.
func TestFormatOfAnOlderWikiNamesNoWayThatIsNotThere(t *testing.T) {
	for _, c := range []struct {
		name, format, journal string
		want                  string
	}{
		{"format 2", "2\n", "", "there is no upgrade"},
		{"format 1", "1\n", "", "there is no upgrade"},
		{"none", "", "", "there is no upgrade"},
		{"a move cut off", "2\n", "{}", "only Zonewiki 0.8 finishes it"},
		{"a move's journal beside format 3", "3\n", "{}", "from one backup"},
	} {
		dir, getenv := formatFrameWiki(t)
		formatFrameFormat(t, dir, c.format)
		if c.format == "" {
			if err := os.Remove(filepath.Join(dir, store.OldFormatFileName)); err != nil {
				t.Fatal(err)
			}
		}
		if c.journal != "" {
			formatFrameWrite(t, dir, ".zone/spaces-move.json", c.journal)
		}
		formatFrameGit(t, dir, "add", "-A")
		formatFrameGit(t, dir, "commit", "-q", "--allow-empty", "-m", "x")
		before := formatFrameSnapshot(t, dir)
		for _, args := range [][]string{{"--dry-run"}, nil} {
			code, _, errs := formatFrameRun(t, getenv, nil, args...)
			if code != formatExitRefused || !strings.Contains(errs, c.want) || strings.Contains(errs, "start Zonewiki once") || strings.Contains(errs, "Zonewiki 0.9") {
				t.Errorf("%s, format %v: exit %d: %s", c.name, args, code, errs)
			}
		}
		if c.journal == "" {
			code, _, errs := adoptFrameRun(getenv, "SRC", "dev", "+alice:owns", "--dry-run")
			if code != 3 || !strings.Contains(errs, c.want) || strings.Contains(errs, "zonewiki format") {
				t.Errorf("%s, adopt: exit %d: %s", c.name, code, errs)
			}
		}
		formatFrameSame(t, before, formatFrameSnapshot(t, dir))
	}
	empty := t.TempDir()
	code, _, errs := formatFrameRun(t, func(name string) string { return map[string]string{"ZONE_DATA": empty}[name] }, nil)
	if code != formatExitRefused || !strings.Contains(errs, "holds no wiki yet") {
		t.Errorf("an empty folder: exit %d: %s", code, errs)
	}
}
