//go:build unix

package wiki

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// A second Zonewiki started on a folder whose lock is held (a Zonewiki
// running on it) is refused before it mends or writes anything: a pack
// that lost its index, which the running one may be writing, stays as it
// is. Once the lock is free, the start goes on and indexes it. Zonewiki's
// own start, in a child process (the refusal ends it).
func TestASecondStartOnAFolderIsRefusedBeforeItMendsAPack(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	if _, err := wk.Store.WriteWikiFormat(store.SpacesFormat); err != nil {
		t.Fatal(err)
	}
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	idx := folderLockLonePack(t, wk)
	lock, err := store.LockFolder(wk.Store.Cfg.Data)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := startKindChildRun(wk.Store.Cfg.Data); err == nil || !strings.Contains(out, "another Zonewiki is running") {
		t.Errorf("a second start isn't refused: %v\n%s", err, out)
	}
	if _, err := os.Stat(idx); err == nil {
		t.Error("the refused start indexed the lone pack")
	}
	lock.Close()
	if out, err := startKindChildRun(wk.Store.Cfg.Data); err != nil {
		t.Fatalf("the start with the lock free: %v\n%s", err, out)
	}
	if _, err := os.Stat(idx); err != nil {
		t.Errorf("the start didn't index the lone pack: %v", err)
	}
}

// folderLockLonePack: wk's history (a page committed) repacked into one
// pack, whose index is then taken away; the index's path.
func folderLockLonePack(t *testing.T, wk *Wiki) string {
	t.Helper()
	page := filepath.Join(wk.Store.Cfg.Data, "p.md")
	if err := os.WriteFile(page, []byte("p\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.Store.GitCommit("alice", "By alice", page)
	wk.Settle()
	if r := wk.Store.RunGit("repack", "-adq"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	idx, _ := filepath.Glob(filepath.Join(wk.Store.Cfg.Data, ".git", "objects", "pack", "*.idx"))
	if len(idx) != 1 {
		t.Fatalf("packs: %v", idx)
	}
	if err := os.Remove(idx[0]); err != nil {
		t.Fatal(err)
	}
	return idx[0]
}
