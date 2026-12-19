package pages

// Moves whose writes fail part way: a file size limit makes a write fail
// as a full disk would, for root too (who writes into a read-only folder).

import (
	"errors"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared/sharedtest"
)

// writeLimit: a size no file may grow past while limitWrites holds.
const writeLimit = 1 << 20

// limitedChild: set in the environment of the process a test of limited
// writes runs in (aloneInAChild).
const limitedChild = "ZONE_TEST_LIMITED_WRITES"

// aloneInAChild runs the test that calls it once more, alone, in a child
// process of the test binary, and reports how it went there: true in the
// child, where the test goes on; false in the test's own process, where it
// returns. A limit on the size of a file is the process's, so in a process
// of its own it holds back no other test's writes (go test's log of the
// test binary included, which grows past any small limit), and no other
// test runs beside it.
func aloneInAChild(t *testing.T) bool {
	t.Helper()
	if os.Getenv(limitedChild) == "1" {
		return true
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.count=1", "-test.v", "-test.timeout=5m")
	cmd.Env = append(os.Environ(), limitedChild+"=1")
	out, err := cmd.CombinedOutput()
	switch {
	case strings.Contains(string(out), "--- SKIP: "+t.Name()+" "):
		t.Skipf("in the child: %s", out)
	case err != nil || !strings.Contains(string(out), "--- PASS: "+t.Name()+" "):
		t.Fatalf("in the child (%v):\n%s", err, out)
	}
	return false
}

// limitWrites runs f with no file of the process growing past writeLimit:
// a write past it fails (EFBIG) instead of ending the process. Only in a
// test's own child process (aloneInAChild).
func limitWrites(t *testing.T, f func()) {
	t.Helper()
	if os.Getenv(limitedChild) != "1" {
		t.Fatal("limitWrites outside a child process of its own")
	}
	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	signal.Ignore(syscall.SIGXFSZ)
	defer signal.Reset(syscall.SIGXFSZ)
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: writeLimit, Max: was.Max}); err != nil {
		t.Skip("the size of a file can't be limited here:", err)
	}
	defer func() { _ = syscall.Setrlimit(syscall.RLIMIT_FSIZE, &was) }()
	f()
}

// gitOf: what git says in the wiki, asked args.
func gitOf(t *testing.T, cn *Pages, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", cn.Cfg.Data}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
}

// sparseFile: a file at rel in the wiki of size bytes that takes no room.
func sparseFile(t *testing.T, cn *Pages, rel string, size int64) {
	t.Helper()
	movesPutFile(t, cn, rel, nil)
	if err := os.Truncate(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), size); err != nil {
		t.Fatal(err)
	}
}

// A copy that fails as it is written stops the move: the page stays where
// it was, no copy and no folder is left in the space it would enter,
// nothing is committed, and the mover is told which copy failed, as that
// space names it.
func TestACopyThatFailsStopsTheMoveWithNothingWritten(t *testing.T) {
	storeOnDiskOnly(t, "a copy stopped by the process's limit on a file's size on disk")
	t.Parallel()
	if !aloneInAChild(t) {
		return
	}
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	sparseFile(t, cn, layouttest.Uploads(layouttest.Main, "b.bin"), writeLimit+1<<20)
	movesPutFile(t, cn, "x.md", []byte("# X\n\n![a](/_assets/a.png) [b](/_assets/b.bin)\n"))
	if err := cn.GitCommit("alice", "Files", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	before := gitOf(t, cn, "rev-parse", "HEAD")
	alice := access.AsUser("alice")
	yes := yesTo(cn, alice, "x", layouttest.Space("dev", "moved"))
	var err error
	limitWrites(t, func() { _, _, err = cn.RenamePageOp(ph, alice, "x", layouttest.Space("dev", "moved"), "", yes) })
	var we *pagefiles.WriteError
	if !errors.As(err, &we) || !strings.Contains(err.Error(), "“spaces/dev/moved” can't be written where it goes") ||
		strings.Contains(err.Error(), cn.Cfg.Data) {
		t.Errorf("the mover is told %v", err)
	}
	if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, "x.md")) || pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "moved.md"))) {
		t.Error("the page moved")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev")))) {
		t.Error("copies, or their folder, left in dev")
	}
	if gitOf(t, cn, "rev-parse", "HEAD") != before {
		t.Error("something was committed")
	}
}

// A folder's move whose third page's copy fails: the copies of the first
// two go again, a file of the same bytes that was there and its folder
// stay, the pages' texts are as they were, and nothing is committed or
// left outside git.
func TestAFolderMoveWhoseLastCopyFailsLeavesAllAsItWas(t *testing.T) {
	storeOnDiskOnly(t, "a copy stopped by the process's limit on a file's size on disk")
	t.Parallel()
	if !aloneInAChild(t) {
		return
	}
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), "a.png"), []byte("a")) // there already, the same bytes
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "b.png"), []byte("b"))
	sparseFile(t, cn, layouttest.Uploads(layouttest.Main, "c.bin"), writeLimit+1<<20)
	texts := map[string]string{"proj/a.md": "# A\n\n![a](/_assets/a.png)\n", "proj/b.md": "# B\n\n![b](/_assets/b.png)\n",
		"proj/c.md": "# C\n\n[c](/_assets/c.bin)\n"}
	for rel, s := range texts {
		movesPutFile(t, cn, rel, []byte(s))
	}
	if err := cn.GitCommit("alice", "Files", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	head := gitOf(t, cn, "rev-parse", "HEAD")
	alice := access.AsUser("alice")
	yes := folderYes(cn, alice, "proj", layouttest.Space("dev", "proj"))
	var err error
	limitWrites(t, func() { _, _, _, err = cn.MoveFolderOp(ph, alice, "proj", layouttest.Space("dev", "proj"), "", yes) })
	if err == nil {
		t.Fatal("moved")
	}
	if st := gitOf(t, cn, "status", "--porcelain", "--untracked-files=all"); strings.TrimSpace(st) != "" {
		t.Errorf("left outside git: %s", st)
	}
	if gitOf(t, cn, "rev-parse", "HEAD") != head {
		t.Error("committed")
	}
	if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev"), "a.png"))) {
		t.Error("a file that was there is gone")
	}
	for rel, s := range texts {
		if got, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, rel)); string(got) != s {
			t.Errorf("%s now %q", rel, got)
		}
	}
}

// A moved page that can't be written where it goes, with its links at its
// copies, takes the move back: the page where it was, as it was, no copy
// committed or left, and the mover told which page.
func TestAMovedPageThatCantBeWrittenTakesTheMoveBack(t *testing.T) {
	storeOnDiskOnly(t, "a copy stopped by the process's limit on a file's size on disk")
	t.Parallel()
	if !aloneInAChild(t) {
		return
	}
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	text := "# X\n\n![a](/_assets/a.png)\n\n" + strings.Repeat("x", int(writeLimit+1<<20)) + "\n"
	movesPutFile(t, cn, "x.md", []byte(text))
	if err := cn.GitCommit("alice", "Files", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	head := gitOf(t, cn, "rev-parse", "HEAD")
	alice := access.AsUser("alice")
	yes := yesTo(cn, alice, "x", layouttest.Space("dev", "moved"))
	var err error
	limitWrites(t, func() { _, _, err = cn.RenamePageOp(ph, alice, "x", layouttest.Space("dev", "moved"), "", yes) })
	var we *pagefiles.WriteError
	if !errors.As(err, &we) || !strings.Contains(err.Error(), "“spaces/dev/moved” can't be written where it goes") {
		t.Errorf("the mover is told %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, "x.md")); string(got) != text {
		t.Error("the page isn't where it was, as it was")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "moved.md"))) || pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev")))) {
		t.Error("the page, a copy or its folder left in dev")
	}
	if gitOf(t, cn, "rev-parse", "HEAD") != head || strings.TrimSpace(gitOf(t, cn, "status", "--porcelain", "--untracked-files=all")) != "" {
		t.Error("committed, or left outside git")
	}
}

// A folder's move taken back after its first page was written gives that
// page back byte for byte, its line ends as written ("\r\n") too: nothing
// is left changed outside git.
func TestAMoveTakenBackGivesAPageBackByteForByte(t *testing.T) {
	storeOnDiskOnly(t, "a copy stopped by the process's limit on a file's size on disk")
	t.Parallel()
	if !aloneInAChild(t) {
		return
	}
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "b.png"), []byte("b"))
	texts := map[string]string{"proj/a.md": "# A\r\n\r\n![a](/_assets/a.png)\r\n",
		"proj/b.md": "# B\n\n![b](/_assets/b.png)\n\n" + strings.Repeat("x", int(writeLimit+1<<20)) + "\n"}
	for rel, s := range texts {
		movesPutFile(t, cn, rel, []byte(s))
	}
	if err := cn.GitCommit("alice", "Files", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	alice := access.AsUser("alice")
	yes := folderYes(cn, alice, "proj", layouttest.Space("dev", "proj"))
	var err error
	limitWrites(t, func() { _, _, _, err = cn.MoveFolderOp(ph, alice, "proj", layouttest.Space("dev", "proj"), "", yes) })
	if err == nil {
		t.Fatal("moved")
	}
	if got, _ := os.ReadFile(filepath.Join(cn.Cfg.Data, "proj/a.md")); string(got) != texts["proj/a.md"] {
		t.Errorf("proj/a.md now %q", got)
	}
	if st := gitOf(t, cn, "status", "--porcelain", "--untracked-files=all"); strings.TrimSpace(st) != "" {
		t.Errorf("left outside git: %s", st)
	}
}

// A move into a folder that isn't there, taken back, leaves none of the
// folders it made on the way, the outer ones too.
func TestAMoveTakenBackLeavesNoFolderItMade(t *testing.T) {
	storeOnDiskOnly(t, "a copy stopped by the process's limit on a file's size on disk")
	t.Parallel()
	if !aloneInAChild(t) {
		return
	}
	cn, _ := gitMoveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Main, "a.png"), []byte("a"))
	movesPutFile(t, cn, "x.md", []byte("# X\n\n![a](/_assets/a.png)\n\n"+strings.Repeat("x", int(writeLimit+1<<20))+"\n"))
	if err := cn.GitCommit("alice", "Files", cn.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	alice := access.AsUser("alice")
	yes := yesTo(cn, alice, "x", layouttest.Space("dev", "new/deep/moved"))
	var err error
	limitWrites(t, func() {
		_, _, err = cn.RenamePageOp(ph, alice, "x", layouttest.Space("dev", "new/deep/moved"), "", yes)
	})
	if err == nil {
		t.Fatal("moved")
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "new"))) {
		t.Error("a folder the move made is left")
	}
}
