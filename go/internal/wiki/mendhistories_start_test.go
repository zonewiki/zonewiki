package wiki_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// A wiki's second start in the same boot asks git for no history's check
// (git fsck): nothing of a whole start takes the first one's mark away.
// Without the mark it does.
func TestARestartChecksNoHistory(t *testing.T) {
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	dir, bin := t.TempDir(), t.TempDir()
	asked := filepath.Join(bin, "asked")
	script := "#!/bin/sh\necho \"$*\" >>" + asked + "\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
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
