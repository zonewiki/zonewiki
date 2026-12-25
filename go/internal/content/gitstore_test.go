package content

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// A name git would quote without -z (a letter outside ASCII, a space, a
// comma, a quote) comes out of the history as the file's own: in the
// wiki's log (Changes, which judged a quoted name a shared file's), across
// a rename in a page's log, in the latest commits and among the deleted
// pages (which left such a page out).
func TestGitLogsNameFilesAsTheyAre(t *testing.T) {
	storeOnDiskOnly(t, "names git quotes")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testContent(t, nil)
	storetest.GitOn(t, cn.Store)
	odd := []string{"main/notes/Kündigung an Chef.md", "main/notes/Brief, Kopie (1).md", "main/_assets/Arztbrief März.pdf"}
	for _, name := range odd {
		accesstest.WritePage(t, cn.Access, name)
		accesstest.Commit(t, cn.Access, "", "Add "+name, filepath.Join(cn.Cfg.Data, name))
	}
	var files []string
	for _, e := range plaintest.Must(cn.changesLog("", nil, []string{""}, 10, nil, nil)) {
		files = append(files, e.Files...)
	}
	for _, name := range odd {
		if !slices.Contains(files, name) {
			t.Errorf("changesLog: %q not in %q", name, files)
		}
		if cn.RecentCommits(cn.HistoryKeys()).Files[name] == nil {
			t.Errorf("RecentCommits: no %q", name)
		}
	}
	old, renamed := filepath.Join(cn.Cfg.Data, odd[0]), filepath.Join(cn.Cfg.Data, "main/notes/Größe.md")
	if err := os.Rename(old, renamed); err != nil {
		t.Fatal(err)
	}
	accesstest.Commit(t, cn.Access, "", "Rename", old, renamed)
	entries := plaintest.Must(cn.GitLog(renamed, 0))
	if len(entries) != 2 || entries[0].Path != "main/notes/Größe.md" || entries[1].Path != odd[0] {
		t.Errorf("GitLog: %+v", entries)
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, odd[1])); err != nil {
		t.Fatal(err)
	}
	accesstest.Commit(t, cn.Access, "", "Delete", filepath.Join(cn.Cfg.Data, odd[1]))
	if deleted := plaintest.Must(cn.ListDeletedPages(plaintest.Must(cn.EveryPart()), plaintest.Must((&shared.Req{}).ListedStats(cn.Shared)))); len(deleted) != 1 || deleted[0].Slug != "main/notes/Brief, Kopie (1)" {
		t.Errorf("ListDeletedPages: %+v", deleted)
	}
}

// Before Zonewiki exits idle, a draft is committed in the name of who wrote it:
// only memory knows, and the next Zonewiki couldn't say.
func TestCommitDrafts(t *testing.T) {
	storeOnDiskOnly(t, "text left uncommitted on disk, read back with git log")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	storetest.GitOn(t, cn.Store)
	t.Cleanup(func() { cn.ForgetDrafts("main/p.md", "main/q.md") })
	for _, rel := range []string{"main/p.md", "main/q.md"} {
		accesstest.WritePage(t, cn.Access, rel)
	}
	cn.NoteDraft(filepath.Join(cn.Cfg.Data, "main/p.md"), "alice")
	ph := sharedtest.HoldPages(t, cn)
	cn.CommitDrafts(ph)
	if got := x1Last(t, cn, "main/p.md"); got != "alice: Save main/p" {
		t.Errorf("alice's draft: %q", got)
	}
	if plaintest.Must(cn.IsUncommitted(filepath.Join(cn.Cfg.Data, "main/p.md"))) || !plaintest.Must(cn.IsUncommitted(filepath.Join(cn.Cfg.Data, "main/q.md"))) {
		t.Error("the draft isn't committed, or a file nobody's draft is")
	}
	if draftWriterOf(cn, filepath.Join(cn.Cfg.Data, "main/p.md")) != "" {
		t.Error("the draft is still remembered")
	}
}

// A file that isn't a page, left uncommitted by a write whose commit git
// failed, is committed before the exit in its writer's name with the
// words a file's commit has ("Update uploads/x.png"), not a page's "Save".
func TestCommitDraftsOfAFile(t *testing.T) {
	storeOnDiskOnly(t, "git commit failing and its file left uncommitted")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	storetest.GitOn(t, cn.Store)
	path := filepath.Join(cn.Cfg.Data, "main", "uploads", "x.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	realPath := os.Getenv("PATH")
	plaintest.FailingGit(t, "commit")
	if err := accesstest.Commit(t, cn.Access, "alice", "Upload x.png", path); err == nil {
		t.Fatal("the commit didn't fail")
	}
	t.Setenv("PATH", realPath)
	ph := sharedtest.HoldPages(t, cn)
	cn.CommitDrafts(ph)
	if got := x1Last(t, cn, "main/uploads/x.png"); got != "alice: Update main/uploads/x.png" {
		t.Errorf("alice's upload: %q", got)
	}
}
