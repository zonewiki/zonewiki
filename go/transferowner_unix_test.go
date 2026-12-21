//go:build unix

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// transferOwnerWiki: a wiki's folder whose main space's repository has a
// config that runs a command (core.fsmonitor) leaving a mark, the folder,
// main's and its .git given to another user than the test's, and back at
// the end; skips where it can't (not root). Returns the folder and the
// mark's path.
func transferOwnerWiki(t *testing.T) (string, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n"})
	storetest.GitOn(t, wk.Store)
	data, mark := wk.Store.Cfg.Data, filepath.Join(t.TempDir(), "mark")
	if r := storetest.GitIn(t, wk.Store, "main", "config", "core.fsmonitor", "touch "+mark+"; false"); r.Code != 0 {
		t.Fatalf("git config: %d %s", r.Code, r.Stderr)
	}
	for _, p := range []string{data, filepath.Join(data, "main"), filepath.Join(data, "main", ".git")} {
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
