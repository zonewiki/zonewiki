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
// config that runs a command (core.fsmonitor) leaving a mark, given of it
// ("": the folder itself) given to another user than the test's, and back at
// the end; skips where it can't (not root). Returns the folder and the
// mark's path.
func transferOwnerWiki(t *testing.T, given ...string) (string, string) {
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
	for _, name := range given {
		p := filepath.Join(data, name)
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
// config commands (sudo zonewiki export on someone else's wiki). An export
// asks each space's folder, as the start does: the wiki's own may be the
// runner's.
func TestATransferOnAnotherUsersFolderRunsNoGit(t *testing.T) {
	whole := []string{"", "main", "main/.git"}
	for _, c := range []struct {
		name, command string
		given         []string
	}{
		{"export", "export", whole},
		{"import", "import", whole},
		{"export, a space's folder", "export", []string{"main", "main/.git"}},
		{"export, a space's .git", "export", []string{"main/.git"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			command := c.command
			data, mark := transferOwnerWiki(t, c.given...)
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

// An export goes on where the start does: the wiki's own folder another
// user's (a volume's top, root's), each space's the runner's.
func TestAnExportAsksTheSpacesFoldersOwnersAlone(t *testing.T) {
	data, _ := transferOwnerWiki(t, "")
	out := filepath.Join(t.TempDir(), "w.tar.gz")
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": data}[k] }
	var stdout, stderr bytes.Buffer
	if code := exportMain(wiki.NewWiki(), []string{"--output", out}, getenv, &stdout, &stderr); code != 0 {
		t.Errorf("zonewiki export: %d, %q", code, stderr.String())
	}
	if _, err := os.Stat(out); err != nil {
		t.Error(err)
	}
}
