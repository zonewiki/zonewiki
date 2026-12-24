package wiki_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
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
