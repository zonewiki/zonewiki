//go:build unix

package wiki

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/content"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
)

// The move into spaces/ of a wiki whose commit of the links names more
// paths than fit on git's command line (each page with a link re-pointed
// is one) is committed, as one commit, and the next start finds it done.
func TestMoveToSpacesCommitsMoreThanACommandLine(t *testing.T) {
	t.Parallel()
	wk := oldLayoutWiki(t)
	paths := longNamedFiles(t, wk.Cfg.Data, "many", func(int) string { return "# P\n\n[[private/alice/plan]]\n" })
	if wk.RunGit("add", "--", "many").Code != 0 || wk.RunGit("commit", "-q", "-m", "Add many pages").Code != 0 {
		t.Fatal("the pages' commit")
	}
	if format, err := startMove(t, wk); err != nil || format != store.SpacesFormat {
		t.Fatalf("the move: %d, %v", format, err)
	}
	if got := gitOut(wk, "log", "-1", "--format=%s"); got != content.SpacesLinksMessage {
		t.Errorf("the last commit: %q", got)
	}
	if got := gitOut(wk, "status", "--porcelain", "--", "many"); got != "" {
		t.Errorf("not committed: %.200s", got)
	}
	if text := fileText(t, paths[0]); !strings.Contains(text, "spaces/~/alice/plan") {
		t.Errorf("a page's link: %q", text)
	}
	if format, err := startMove(t, wk); err != nil || format != store.SpacesFormat || pagefiles.Exists(wk.spacesJournal()) {
		t.Errorf("the next start: %d, %v", format, err)
	}
}

// longNamedFiles writes, in the folder rel of the wiki at root, files whose
// paths from the wiki together take more bytes than a command line holds;
// their paths. They lie a dozen long-named folders deep, so that a few
// hundred files take those bytes.
func longNamedFiles(t *testing.T, root, rel string, text func(i int) string) []string {
	t.Helper()
	stem := strings.Repeat("x", 230)
	deep := rel + strings.Repeat("/"+stem, 12)
	dir := filepath.Join(root, filepath.FromSlash(deep))
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	var paths []string
	for size, i, want := 0, 0, commandLineBytes(t); size < want; i++ {
		name := fmt.Sprintf("%s-%05d.md", stem, i)
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text(i)), 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
		size += len(deep) + 1 + len(name) + 9 // its path from the wiki (git is handed no fewer bytes), its end and its pointer
	}
	return paths
}

// commandLineBytes: more bytes than a command line holds here: Linux gives
// a program's arguments, their ends and their pointers a quarter of the
// stack's limit, at most 6 MiB (getconf ARG_MAX).
func commandLineBytes(t *testing.T) int {
	t.Helper()
	var stack syscall.Rlimit
	limit := 6 << 20
	if syscall.Getrlimit(syscall.RLIMIT_STACK, &stack) == nil && stack.Cur/4 < uint64(limit) {
		limit = int(stack.Cur / 4)
	}
	return limit + 1
}
