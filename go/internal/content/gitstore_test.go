package content

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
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
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	odd := []string{"notes/Kündigung an Chef.md", "notes/Brief, Kopie (1).md", "_assets/Arztbrief März.pdf"}
	for _, name := range odd {
		writeTestPage(t, cn, name)
		storeCommit(t, cn, "", "Add "+name, filepath.Join(cn.Cfg.Data, name))
	}
	var files []string
	for _, e := range must(cn.changesLog("", nil, 10, nil, nil)) {
		files = append(files, e.Files...)
	}
	for _, name := range odd {
		if !slices.Contains(files, name) {
			t.Errorf("changesLog: %q not in %q", name, files)
		}
		if cn.RecentCommits().Files[name] == nil {
			t.Errorf("RecentCommits: no %q", name)
		}
	}
	old, renamed := filepath.Join(cn.Cfg.Data, odd[0]), filepath.Join(cn.Cfg.Data, "notes/Größe.md")
	if err := os.Rename(old, renamed); err != nil {
		t.Fatal(err)
	}
	storeCommit(t, cn, "", "Rename", old, renamed)
	entries := must(cn.GitLog(renamed, 0))
	if len(entries) != 2 || entries[0].Path != "notes/Größe.md" || entries[1].Path != odd[0] {
		t.Errorf("GitLog: %+v", entries)
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, odd[1])); err != nil {
		t.Fatal(err)
	}
	storeCommit(t, cn, "", "Delete", filepath.Join(cn.Cfg.Data, odd[1]))
	if deleted := cn.ListDeletedPages(); len(deleted) != 1 || deleted[0].Slug != "notes/Brief, Kopie (1)" {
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
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	t.Cleanup(func() { cn.ForgetDrafts("p.md", "q.md") })
	for _, rel := range []string{"p.md", "q.md"} {
		writeTestPage(t, cn, rel)
	}
	cn.NoteDraft(filepath.Join(cn.Cfg.Data, "p.md"), "alice")
	ph := sharedtest.HoldPages(t, cn)
	cn.CommitDrafts(ph)
	if got := strings.TrimSpace(cn.RunGit("log", "-1", "--format=%an: %s", "--", "p.md").Stdout); got != "alice: Save p" {
		t.Errorf("alice's draft: %q", got)
	}
	if must(cn.IsUncommitted(filepath.Join(cn.Cfg.Data, "p.md"))) || !must(cn.IsUncommitted(filepath.Join(cn.Cfg.Data, "q.md"))) {
		t.Error("the draft isn't committed, or a file nobody's draft is")
	}
	if draftWriterOf(cn, filepath.Join(cn.Cfg.Data, "p.md")) != "" {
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
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	path := filepath.Join(cn.Cfg.Data, "uploads", "x.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	realPath := os.Getenv("PATH")
	failingGit(t, "commit")
	if err := storeCommit(t, cn, "alice", "Upload x.png", path); err == nil {
		t.Fatal("the commit didn't fail")
	}
	t.Setenv("PATH", realPath)
	ph := sharedtest.HoldPages(t, cn)
	cn.CommitDrafts(ph)
	if got := strings.TrimSpace(cn.RunGit("log", "-1", "--format=%an: %s", "--", "uploads/x.png").Stdout); got != "alice: Update uploads/x.png" {
		t.Errorf("alice's upload: %q", got)
	}
}

// pastContentGitWrites: helpers that change the test wiki's pages and commit each
// change, as Zonewiki's page writes do (rel: a file's path in the wiki).
type pastContentGitWrites struct{ t *testing.T }

func (g pastContentGitWrites) at(cn *Content, rel string) string {
	return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
}

func (g pastContentGitWrites) write(cn *Content, rel, text string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Dir(g.at(cn, rel)), 0o777); err != nil {
		g.t.Fatal(err)
	}
	if err := os.WriteFile(g.at(cn, rel), []byte(text), 0o666); err != nil {
		g.t.Fatal(err)
	}
	if err := storeCommit(g.t, cn, "", "Save "+rel, g.at(cn, rel)); err != nil {
		g.t.Fatal(err)
	}
}

func (g pastContentGitWrites) move(cn *Content, from, to string) {
	g.t.Helper()
	if err := os.MkdirAll(filepath.Dir(g.at(cn, to)), 0o777); err != nil {
		g.t.Fatal(err)
	}
	if store.OpenerInUse() != nil { // a move, as git's rename detection finds one
		storeLandByHand(g.t, cn, "", "Rename "+from, []storage.Write{{Rel: to, From: from}})
		return
	}
	if err := os.Rename(g.at(cn, from), g.at(cn, to)); err != nil {
		g.t.Fatal(err)
	}
	if store.OpenerInUse() != nil { // a move, as git's rename detection finds the one on disk
		x5Moves(g.t, cn, "", "Rename "+from, []string{from}, func(string) string { return to })
		return
	}
	if err := storeCommit(g.t, cn, "", "Rename "+from, g.at(cn, from), g.at(cn, to)); err != nil {
		g.t.Fatal(err)
	}
}

func (g pastContentGitWrites) remove(cn *Content, rel string) {
	g.t.Helper()
	if err := os.Remove(g.at(cn, rel)); err != nil {
		g.t.Fatal(err)
	}
	if err := storeCommit(g.t, cn, "", "Delete "+rel, g.at(cn, rel)); err != nil {
		g.t.Fatal(err)
	}
}
