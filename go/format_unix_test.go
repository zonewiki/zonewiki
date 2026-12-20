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
	"strings"
	"syscall"
	"testing"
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
	for rel, text := range map[string]string{"a.md": "# A\n", "spaces/dev/b.md": "# B\n", ".gitignore": ".zone/\n", store.FormatFileName: "3\n"} {
		formatFrameWrite(t, dir, rel, text)
	}
	formatFrameGit(t, dir, "init", "-q")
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

// formatFrameGit runs git in dir.
func formatFrameGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=T", "-c", "user.email=t@x"}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// formatFrameCommit commits everything in dir.
func formatFrameCommit(t *testing.T, dir string) {
	t.Helper()
	formatFrameGit(t, dir, "add", "-A")
	formatFrameGit(t, dir, "commit", "-q", "-m", "x")
}

// formatFrameRun runs zonewiki format with args (free space as free
// says; nil: the disk's), its exit code, stdout and stderr.
func formatFrameRun(t *testing.T, getenv func(string) string, free func(string) (uint64, error), args ...string) (int, string, string) {
	t.Helper()
	return formatFrameRunLocked(t, getenv, free, nil, args...)
}

// formatFrameRunLocked: formatFrameRun with the folder's lock taken as
// lock says (nil: LockFolder).
func formatFrameRunLocked(t *testing.T, getenv func(string) string, free func(string) (uint64, error), lock func(string) (*os.File, error), args ...string) (int, string, string) {
	t.Helper()
	var out, errs bytes.Buffer
	r, code := formatOptions(args, &out, &errs)
	if r == nil {
		return code, out.String(), errs.String()
	}
	if free != nil {
		r.free = free
	}
	if lock != nil {
		r.lock = lock
	}
	code = r.main(wiki.NewWiki(), getenv)
	return code, out.String(), errs.String()
}

// formatFrameNotRoot skips where the test runs as root, whom no mode
// keeps from a file.
func formatFrameNotRoot(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
}

// Every reason of design-6c 6.1 refuses a run before it writes, exit 3,
// with its word on a line of its own: refused: <word>: <text>.
func TestFormatRefusesEachReason(t *testing.T) {
	noRoom := func(string) (uint64, error) { return 10, nil }
	cantTell := func(string) (uint64, error) { return 0, errors.New("no statfs") }
	for _, c := range []struct {
		name, word string
		setup      func(t *testing.T, dir string)
		args       []string
		free       func(string) (uint64, error)
	}{
		{"running", "running", func(t *testing.T, dir string) {
			lock, err := store.LockFolder(dir)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { lock.Close() })
		}, nil, nil},
		{"sqlite's database", "store", func(t *testing.T, dir string) { formatFrameWrite(t, dir, store.DBName, "") }, nil, nil},
		{"format 2", "format", func(t *testing.T, dir string) { formatFrameWrite(t, dir, store.FormatFileName, "2\n") }, nil, nil},
		{"format 5", "format", func(t *testing.T, dir string) { formatFrameWrite(t, dir, store.FormatFileName, "5\n") }, nil, nil},
		{"format unreadable", "format", func(t *testing.T, dir string) { formatFrameWrite(t, dir, store.FormatFileName, "three\n") }, nil, nil},
		{"0.8's journal", "format", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".zone/spaces-move.json", "{}") }, nil, nil},
		{"format 4 cut off", "format", func(t *testing.T, dir string) {
			formatFrameWrite(t, dir, store.FormatFileName, "4\n")
			formatFrameWrite(t, dir, ".zone/format.json", `{"step":"switch"}`)
		}, nil, nil},
		{"journal unreadable", "format", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".zone/format.json", `{`) }, nil, nil},
		{"no .git", "git", func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, ".git"), filepath.Join(dir, ".zone", "git")); err != nil {
				t.Fatal(err)
			}
		}, nil, nil},
		{"mid-merge", "git", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".git/MERGE_HEAD", "0000\n") }, nil, nil},
		{"git broken", "git", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".git/HEAD", "nonsense\n") }, nil, nil},
		{"kept aside", "aside", func(t *testing.T, dir string) { formatFrameWrite(t, dir, ".zone/aside/kept-1/a.md", "# A\n") }, nil, nil},
		{"reserved", "reserved", func(t *testing.T, dir string) {
			if code := spaceMain(wiki.NewWiki(), []string{"add", "groups", "+alice:owns"}, func(k string) string {
				if k == "ZONE_DATA" {
					return dir
				}
				return ""
			}, io.Discard, io.Discard); code != 0 {
				t.Fatal("space add groups")
			}
		}, nil, nil},
		{"rename of no space", "rename", nil, []string{"--rename", "nosuch=x"}, nil},
		{"rename onto a root entry", "collision", func(t *testing.T, dir string) { formatFrameWrite(t, dir, "Docs/c.md", "# C\n") }, []string{"--rename", "dev=docs"}, nil},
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
		{"another user's folder", "owner", func(t *testing.T, dir string) {
			if err := os.Lchown(dir, 54321, -1); err != nil {
				t.Skipf("can't give a file to another user: %v", err)
			}
			t.Cleanup(func() { _ = os.Lchown(dir, os.Geteuid(), -1) })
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
			code, out, errs := formatFrameRun(t, getenv, c.free, append([]string{"--dry-run"}, c.args...)...)
			if code != formatExitRefused || !strings.Contains("\n"+errs, "\nrefused: "+c.word+": ") || !strings.Contains(out, "refused") {
				t.Errorf("exit %d, want 3 with the word %s:\nstdout: %s\nstderr: %s", code, c.word, out, errs)
			}
		})
	}
}

// What can't be read refuses (fail closed): a page's file, a folder of
// pages, a space's file. Never read as "nothing there".
func TestFormatRefusesWhatCantBeRead(t *testing.T) {
	formatFrameNotRoot(t)
	for _, c := range []struct{ name, rel, word string }{
		{"a page", "a.md", "owner"},
		{"a folder", "spaces/dev", "owner"},
		{"a space's file", ".zone/spaces/dev", "space"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, getenv := formatFrameWiki(t)
			p := filepath.Join(dir, c.rel)
			if err := os.Chmod(p, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(p, 0o777) })
			code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run")
			if code != formatExitRefused || !strings.Contains("\n"+errs, "\nrefused: "+c.word+": ") {
				t.Errorf("exit %d, want 3 with %s: %s", code, c.word, errs)
			}
		})
	}
}

// Any error of the folder's lock refuses, not only another holding it (a
// file system without locks): refused as running.
func TestFormatRefusesAnyLockError(t *testing.T) {
	_, getenv := formatFrameWiki(t)
	noLocks := func(string) (*os.File, error) { return nil, syscall.ENOLCK }
	code, _, errs := formatFrameRunLocked(t, getenv, nil, noLocks, "--dry-run")
	if code != formatExitRefused || !strings.Contains(errs, "refused: running: the folder's lock can't be had") {
		t.Errorf("exit %d, want 3, running: %s", code, errs)
	}
}

// .zone on another file system than the wiki's root refuses: the switch
// moves between them by renames (EXDEV). Skipped where no other file
// system can be written to.
func TestFormatRefusesZoneOnOtherDevice(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	var other string
	for _, c := range []string{"/dev/shm", "/var/tmp", os.TempDir(), fmt.Sprintf("/run/user/%d", os.Getuid())} {
		if same, err := store.SameDevice(dir, c); err == nil && !same {
			if d, err := os.MkdirTemp(c, "format-device-"); err == nil {
				other = d
				t.Cleanup(func() { _ = os.RemoveAll(d) })
				break
			}
		}
	}
	if other == "" {
		t.Skip("no other file system to write to")
	}
	zone := filepath.Join(dir, ".zone")
	if out, err := exec.Command("cp", "-a", zone+"/.", other).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
	if err := os.Rename(zone, filepath.Join(dir, "zone-was")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(other, zone); err != nil {
		t.Fatal(err)
	}
	code, _, errs := formatFrameRun(t, getenv, nil, "--dry-run")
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

// A dry run reports the plan (its spaces, pages, files no space keeps,
// renames) and changes nothing in the folder.
func TestFormatDryRunChangesNothing(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, "spaces/x.md", "# Nobody's\n")
	formatFrameWrite(t, dir, "left.md", "# Left uncommitted\n")
	formatFrameGit(t, dir, "add", "spaces/x.md")
	formatFrameGit(t, dir, "commit", "-q", "-m", "orphan")
	if err := os.Remove(filepath.Join(dir, "a.md")); err != nil { // a removal P1 commits
		t.Fatal(err)
	}
	before := formatFrameSnapshot(t, dir)
	code, out, errs := formatFrameRun(t, getenv, nil, "--dry-run", "--json", "--rename", "dev=garden")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errs)
	}
	formatFrameSame(t, before, formatFrameSnapshot(t, dir))
	var s formatSummary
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
// match; 1 where the journal can't be read.
func TestFormatStatusJSON(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	for _, c := range []struct {
		journal, want string
		code          int
	}{
		{"", `{"format":3,"journal":"none"}`, 0},
		{`{"step":"stage"}`, `{"format":3,"journal":"stage"}`, formatExitStaged},
		{`{"step":"switch"}`, `{"format":3,"journal":"switch"}`, formatExitSwitch},
		{`{"step":"done"}`, `{"format":3,"journal":"done"}`, 0},
		{`{"step":"halfway"}`, "", formatExitFailed},
	} {
		journal := filepath.Join(dir, ".zone", "format.json")
		_ = os.Remove(journal)
		if c.journal != "" {
			formatFrameWrite(t, dir, ".zone/format.json", c.journal)
		}
		code, out, errs := formatFrameRun(t, getenv, nil, "--status", "--json")
		if code != c.code || strings.TrimSpace(out) != c.want {
			t.Errorf("journal %s: exit %d, %q (%s); want %d, %s", c.journal, code, out, errs, c.code, c.want)
		}
	}
	if code, out, _ := formatFrameRun(t, getenv, nil, "--status"); code != formatExitFailed || out != "" {
		t.Errorf("unknown step as text: exit %d, %q", code, out)
	}
}

// A wiki in format 4 with no format's journal is formatted already: exit
// 0, said so, nothing else checked.
func TestFormatAlreadyFourExitsZero(t *testing.T) {
	dir, getenv := formatFrameWiki(t)
	formatFrameWrite(t, dir, store.FormatFileName, "4\n")
	code, out, errs := formatFrameRun(t, getenv, nil, "--unserved", "--json")
	if code != 0 || !strings.Contains(out, `"result":"already"`) {
		t.Errorf("exit %d, %s %s", code, out, errs)
	}
	code, out, _ = formatFrameRun(t, getenv, nil, "--dry-run")
	if code != 0 || !strings.Contains(out, "format 4 already") {
		t.Errorf("text: exit %d, %s", code, out)
	}
}

// The usage: help exit 0; flags it doesn't take, a --rename that isn't
// OLD=NEW or names a space twice, --status with other flags and a real run
// without --unserved exit 2. A real run that nothing refuses stops after
// its checks, the stage not built yet: exit 1, nothing changed.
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
		{nil, formatExitUsage},
		{[]string{"--unserved", "--max-time", "10m"}, formatExitFailed},
	} {
		before := formatFrameSnapshot(t, dir)
		if code, out, errs := formatFrameRun(t, getenv, nil, c.args...); code != c.code {
			t.Errorf("%v: exit %d, want %d: %s %s", c.args, code, c.code, out, errs)
		}
		formatFrameSame(t, before, formatFrameSnapshot(t, dir))
	}
	if code := formatMain(wiki.NewWiki(), []string{"--status"}, getenv, io.Discard, io.Discard); code != 0 {
		t.Errorf("formatMain --status: exit %d", code)
	}
}
