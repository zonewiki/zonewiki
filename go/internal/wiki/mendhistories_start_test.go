package wiki_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/people"
)

// restartGit: a git on PATH that notes what it is asked in the file asked
// of its folder bin, and fails once, as one out of time, when it is asked
// for a repository's folder with a file once there.
func restartGit(t *testing.T) (bin string) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	bin = t.TempDir()
	script := "#!/bin/sh\necho \"$*\" >>" + bin + "/asked\ncase \"$*\" in *is-bare*) rm " + bin + "/once 2>/dev/null && exit 124;; esac\n" +
		"exec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return bin
}

// A wiki's second start in the same boot asks git for no history's check
// (git fsck): nothing of a whole start takes the first one's mark away.
// Without the mark it does.
func TestARestartChecksNoHistory(t *testing.T) {
	dir, bin := t.TempDir(), restartGit(t)
	asked := filepath.Join(bin, "asked")
	for _, c := range []struct {
		start string
		fsck  bool
	}{{"first", true}, {"second", false}, {"after a boot", true}} {
		if c.start == "after a boot" {
			if err := os.Remove(filepath.Join(dir, ".zone", "booted")); err != nil {
				t.Fatal(err)
			}
		}
		_ = os.Remove(asked)
		if out, err := spacesAwayStart(dir, "git"); err != nil {
			t.Fatalf("the %s start: %v\n%s", c.start, err, out)
		}
		if b, err := os.ReadFile(asked); err != nil || strings.Contains(string(b), " fsck ") != c.fsck {
			t.Errorf("the %s start: %v, a check asked for: want %v\n%s", c.start, err, c.fsck, b)
		}
	}
}

// restartGits: the gits asked at a restart, in the same boot, of a wiki with
// users, each with a task file: at the third start, as the second checks the
// repositories the first made. Not the look for what to pack, which runs
// behind the start.
func restartGits(t *testing.T, users ...string) (asked []string) {
	t.Helper()
	dir, bin := t.TempDir(), restartGit(t)
	config := ""
	for _, u := range users {
		config += "[user " + u + "]\npassword = " + people.HashPassword("pw") + "\nrole = admin\n"
	}
	if err := errors.Join(os.Mkdir(filepath.Join(dir, ".zone"), 0o700), os.WriteFile(filepath.Join(dir, ".zone", "config"), []byte(config), 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, start := range []string{"first", "second", "third"} {
		_ = os.Remove(filepath.Join(bin, "asked"))
		if out, err := spacesAwayStart(dir, "git"); err != nil {
			t.Fatalf("the %s start: %v\n%s", start, err, out)
		}
		if start != "first" {
			continue
		}
		for _, u := range users {
			tasks := filepath.Join(dir, "~", u, "home", "_tasks")
			err := errors.Join(os.MkdirAll(tasks, 0o777), os.WriteFile(filepath.Join(tasks, "tasks.json"), []byte("[]\n"), 0o666))
			if r := exec.Command("git", "-C", filepath.Dir(tasks), "add", "-A"); err != nil || r.Run() != nil {
				t.Fatalf("%s's task file: %v", u, err)
			}
			if out, err := exec.Command("git", "-C", filepath.Dir(tasks), "commit", "-qm", "By hand").CombinedOutput(); err != nil {
				t.Fatalf("%s's task file: %v\n%s", u, err, out)
			}
		}
	}
	b, err := os.ReadFile(filepath.Join(bin, "asked"))
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(strings.Split(strings.TrimSpace(string(b)), "\n"), func(line string) bool { return line == "count-objects" })
}

// A restart runs three gits for each user more, in the repository of their
// home: whether git takes it, its committer, its task files not committed.
// With a thousand users each more is a thousand processes.
func TestARestartRunsThreeGitsPerUser(t *testing.T) {
	one, three := restartGits(t, "alice"), restartGits(t, "alice", "bob", "carol")
	if got := len(three) - len(one); got != 2*3 {
		t.Errorf("two users more: %d gits more, want %d:\n%s", got, 2*3, strings.Join(three, "\n"))
	}
}

// A repository the start can't tell of stops that start, also where the
// same git would answer a moment later: no wiki is served whose histories
// weren't checked.
func TestAStartThatCantTellARepositoryIsRefused(t *testing.T) {
	dir, bin := t.TempDir(), restartGit(t)
	if out, err := spacesAwayStart(dir, "git"); err != nil {
		t.Fatalf("the first start: %v\n%s", err, out)
	}
	mark := filepath.Join(dir, ".zone", "booted")
	if err := os.Remove(mark); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "once"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := spacesAwayStart(dir, "git"); err == nil || !strings.Contains(out, "git takes it for no repository") {
		t.Errorf("a start whose git failed once: %v\n%s", err, out)
	}
	if out, err := spacesAwayStart(dir, "git"); err != nil {
		t.Errorf("the start after it: %v\n%s", err, out)
	}
	if _, err := os.Stat(mark); err != nil {
		t.Errorf("the histories checked then: %v", err)
	}
}
