//go:build unix

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// transferOwnerWiki: a wiki's folder with a repository whose config runs a
// command (core.fsmonitor) that leaves a mark, both given to another user
// than the test's, and back at the end; skips where it can't (not root).
// Returns the folder and the mark's path.
func transferOwnerWiki(t *testing.T) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	data, mark := filepath.Join(dir, "wiki"), filepath.Join(dir, "mark")
	if err := os.Mkdir(data, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, "a.md"), []byte("# A\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"config", "core.fsmonitor", "touch " + mark + "; false"}} {
		if out, err := exec.Command("git", append([]string{"-C", data}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	for _, p := range []string{data, filepath.Join(data, ".git")} {
		if err := os.Lchown(p, 54321, -1); err != nil {
			t.Skipf("can't give a file to another user: %v", err)
		}
		t.Cleanup(func() { _ = os.Lchown(p, os.Geteuid(), -1) })
	}
	return data, mark
}

// An export or an import of a wiki whose folder another user owns is
// refused before any git runs, as the start refuses it: git, told the
// repository, would skip its own check of the owner and run that user's
// config commands (sudo zonewiki export on someone else's wiki).
func TestATransferOnAnotherUsersFolderRunsNoGit(t *testing.T) {
	for _, command := range []string{"export", "import"} {
		t.Run(command, func(t *testing.T) {
			data, mark := transferOwnerWiki(t)
			getenv := func(k string) string {
				if k == "ZONE_DATA" {
					return data
				}
				return ""
			}
			var stdout, stderr bytes.Buffer
			code := 0
			if command == "export" {
				code = exportMain(wiki.NewWiki(), []string{"--output", filepath.Join(t.TempDir(), "w.tar.gz")}, getenv, &stdout, &stderr)
			} else {
				code = importMain(wiki.NewWiki(), []string{filepath.Join(t.TempDir(), "w.tar.gz")}, getenv, nil, &stdout, &stderr)
			}
			if code != 1 || !strings.Contains(stderr.String(), "belongs to another user") {
				t.Errorf("zonewiki %s: %d, %q", command, code, stderr.String())
			}
			if _, err := os.Stat(mark); err == nil {
				t.Errorf("the other user's core.fsmonitor ran")
			}
		})
	}
}
