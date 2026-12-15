package wiki

import (
	"slices"
	"strings"
	"testing"
)

// Its tests moved to go/internal/content (pageops_test.go); headCommit
// stays for the wiki's tests that still call it.

// headCommit: the newest commit's subject and the files it changed.
func headCommit(t *testing.T, wk *Wiki) (string, []string) {
	t.Helper()
	r := wk.Store.RunGit("show", "--name-only", "--format=%s", "HEAD")
	if r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	lines := strings.Split(strings.TrimSpace(r.Stdout), "\n")
	var files []string
	for _, l := range lines[1:] {
		if l != "" {
			files = append(files, l)
		}
	}
	slices.Sort(files)
	return lines[0], files
}
