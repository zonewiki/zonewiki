package wiki

import (
	"errors"
	"flag"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

// A copy that fails as it is written (a file larger than the process may
// write, as a full disk would refuse it, for root too) stops the move:
// the page stays where it was, no copy and no folder is left in the space
// it would enter, nothing is committed, and the mover is told which copy
// failed, as that space names it.
func TestACopyThatFailsStopsTheMoveWithNothingWritten(t *testing.T) {
	wk, _ := gitMoveWiki(t)
	putFile(t, wk, "_assets/a.png", []byte("a"))
	// The limit is above what the test binary's own log holds (go test
	// writes it while the test runs), the file above the limit, sparse.
	limit := int64(1 << 20)
	if f := flag.Lookup("test.testlogfile"); f != nil && f.Value.String() != "" {
		if st, err := os.Stat(f.Value.String()); err == nil {
			limit += st.Size()
		}
	}
	putFile(t, wk, "_assets/b.bin", nil)
	if err := os.Truncate(filepath.Join(wk.Cfg.Data, "_assets/b.bin"), limit+1<<20); err != nil {
		t.Fatal(err)
	}
	putFile(t, wk, "x.md", []byte("# X\n\n![a](/_assets/a.png) [b](/_assets/b.bin)\n"))
	if err := wk.GitCommit("alice", "Files", wk.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	head := func() string {
		out, err := exec.Command("git", "-C", wk.Cfg.Data, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	before := head()
	alice := AsUser("alice")
	yes := yesTo(wk, alice, "x", "spaces/dev/moved")

	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	signal.Ignore(syscall.SIGXFSZ) // a write past the limit fails (EFBIG) instead of ending the process
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: uint64(limit), Max: was.Max}); err != nil {
		t.Skip("the size of a file can't be limited here:", err)
	}
	_, _, err := wk.RenamePageOp(alice, "x", "spaces/dev/moved", "", yes)
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &was); err != nil {
		t.Fatal(err)
	}
	signal.Reset(syscall.SIGXFSZ)

	var we *WriteError
	if !errors.As(err, &we) || !strings.Contains(err.Error(), "spaces/dev/_assets/b.bin can't be written there") ||
		strings.Contains(err.Error(), wk.Cfg.Data) {
		t.Errorf("the mover is told %v", err)
	}
	if !Exists(filepath.Join(wk.Cfg.Data, "x.md")) || Exists(filepath.Join(wk.Cfg.Data, "spaces/dev/moved.md")) {
		t.Error("the page moved")
	}
	if Exists(filepath.Join(wk.Cfg.Data, "spaces/dev/_assets")) {
		t.Error("copies, or their folder, left in dev")
	}
	if head() != before {
		t.Error("something was committed")
	}
}
