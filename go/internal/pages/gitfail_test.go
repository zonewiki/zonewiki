package pages

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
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
	accesstest.WritePage(t, cn.Access, "main/p.md")
	plaintest.FailingGit(t, "status")
	var err error
	said := plaintest.StderrOf(t, func() { _, err = cn.KeepPending(ph, path, "main/p") })
	if err == nil || strings.Contains(err.Error(), "purpose") || !strings.Contains(said, "purpose") {
		t.Errorf("told %v, logged %q", err, said)
	}
}

// And a write that continues a page another user left a draft of, or
// that commits the drafts of the pages it writes first: their text would
// go into its commit as its author's.
func TestOthersDraftGitCantNameRefusesTheWrite(t *testing.T) {
	cn := testPages(t, nil)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.Users(t, cn.Access, "alice", "bob")
	storetest.GitOn(t, cn.Store)
	path := filepath.Join(cn.Cfg.Data, "main/p.md")
	accesstest.WritePage(t, cn.Access, "main/p.md")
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
	accesstest.Users(t, cn.Access, "alice", "bob")
	storetest.GitOn(t, cn.Store)
	path := filepath.Join(cn.Cfg.Data, "main/p.md")
	accesstest.WritePage(t, cn.Access, "main/p.md")
	accesstest.Commit(t, cn.Access, "bob", "Add p", path)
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
