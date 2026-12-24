package pages

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// So is a write to one page: its commit would take what the page holds
// not in git yet as its author's.
func TestPendingPageGitCantNameRefusesTheWrite(t *testing.T) {
	storeOnDiskOnly(t, "git status failing: only git has it")
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	storetest.GitOn(t, cn.Store)
	path := filepath.Join(cn.Cfg.Data, "main/p.md")
	writeTestPage(t, cn, "main/p.md")
	plaintest.FailingGit(t, "status")
	var err error
	said := plaintest.StderrOf(t, func() { _, err = cn.KeepPending(ph, path, "main/p") })
	if err == nil || strings.Contains(err.Error(), "purpose") || !strings.Contains(said, "purpose") {
		t.Errorf("told %v, logged %q", err, said)
	}
}

// What a page held is committed first, but its commit can't be synced: the
// write stops and says that, not that it couldn't be committed.
func TestPendingPageCommittedUnsyncedIsToldSo(t *testing.T) {
	storeOnDiskOnly(t, "git's commits")
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	storetest.GitOn(t, cn.Store)
	writeTestPage(t, cn, "main/p.md")
	cn.Store.Cfg.Sync = true
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		if strings.HasSuffix(f.Name(), "/.git/refs/heads") {
			return errors.New("the disk refuses")
		}
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	kept, err := cn.KeepPending(ph, filepath.Join(cn.Cfg.Data, "main/p.md"), "main/p")
	if kept || err == nil || !strings.Contains(err.Error(), "main/p has text not in git yet, which, committed first, could still be taken out of the history by a power cut") {
		t.Errorf("kept %v, told %v", kept, err)
	}
}

// And a write that continues a page another user left a draft of, or
// that commits the drafts of the pages it writes first: their text would
// go into its commit as its author's.
func TestOthersDraftGitCantNameRefusesTheWrite(t *testing.T) {
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	withUsers(t, cn, "alice", "bob")
	storetest.GitOn(t, cn.Store)
	path := filepath.Join(cn.Cfg.Data, "main/p.md")
	writeTestPage(t, cn, "main/p.md")
	cn.NoteDraft(path, "bob")
	plaintest.FailingGit(t, "status")
	if err := cn.CommitOthersDraft(ph, access.AsUser("alice"), "main/p", path); err == nil {
		t.Error("a draft git couldn't say is pending: written on")
	}
	cn.NoteDraft(path, "alice")
	if _, err := cn.CommitOthersDrafts(ph, access.AsUser("bob"), []string{path}, nil); err == nil {
		t.Error("drafts git couldn't say are pending: written on")
	}
}

// What reads a page's history on the side, and finds git failing, says
// so in Zonewiki's log and tells nothing it doesn't know: no other author.
// News's half, no changes since a watcher looked, is news's test of the
// same name.
func TestAHistoryGitCantGiveIsLogged(t *testing.T) {
	storeOnDiskOnly(t, "git log failing: only git has it")
	cn := testPages(t, nil)
	withUsers(t, cn, "alice", "bob")
	storetest.GitOn(t, cn.Store)
	path := filepath.Join(cn.Cfg.Data, "main/p.md")
	writeTestPage(t, cn, "main/p.md")
	storeCommit(t, cn, "bob", "Add p", path)
	plaintest.FailingGit(t, "log")
	var author string
	said := plaintest.StderrOf(t, func() { author = cn.OtherAuthor(path, "alice") })
	if author != "" {
		t.Errorf("told: author %q", author)
	}
	if strings.Count(said, "failing on purpose") != 1 || strings.Contains(said, "bob") {
		t.Errorf("logged: %q", said)
	}
}
