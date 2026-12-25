package pages

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
)

// lastChangeLogGit: git run in cn's wiki with the author and committer
// who, failing the test where it fails.
func lastChangeLogGit(t *testing.T, cn *Pages, who string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = filepath.Join(cn.Cfg.Data, "main")
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME="+who, "GIT_AUTHOR_EMAIL="+who+"@zone", "GIT_COMMITTER_NAME="+who, "GIT_COMMITTER_EMAIL="+who+"@zone")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// A merge a remote brought is no page's last change, in the scan and in
// the versions since, as git's log without -m gave it no files: a page
// its side line changed was changed last by that line's author.
func TestLastCommitsTakeNoMergeAsAPagesLastChange(t *testing.T) {
	storeOnDiskOnly(t, "git branches and merges")
	cn := lastCommitsWiki(t)
	alice := access.AsUser("alice")
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p")
	merge := func(n string) {
		t.Helper()
		lastChangeLogGit(t, cn, "bob", "checkout", "-q", "-b", "side"+n)
		accesstest.WritePageSaying(t, cn.Access, "main/p.md", "side "+n)
		lastChangeLogGit(t, cn, "bob", "commit", "-q", "-am", "Side "+n)
		lastChangeLogGit(t, cn, "bob", "checkout", "-q", "-")
		accesstest.WritePageSaying(t, cn.Access, "main/q.md", "main "+n)
		lastChangeLogGit(t, cn, "alice", "add", "q.md")
		lastChangeLogGit(t, cn, "alice", "commit", "-q", "-m", "Main "+n)
		lastChangeLogGit(t, cn, "merger", "merge", "-q", "--no-ff", "-m", "Merge "+n, "side"+n)
		// The merge wrote p.md, maybe a second after the side's commit:
		// a file newer than its last commit is whose no one knows.
		past := time.Now().Add(-time.Hour)
		if err := os.Chtimes(filepath.Join(cn.Cfg.Data, "main", "p.md"), past, past); err != nil {
			t.Fatal(err)
		}
	}
	merge("1")
	wantWho(t, "scanned", whoFor(t, cn, alice, "main/p", "main/q"), map[string]string{"main/p": "by bob", "main/q": "by alice"})
	merge("2")
	wantWho(t, "since", whoFor(t, cn, alice, "main/p", "main/q"), map[string]string{"main/p": "by bob", "main/q": "by alice"})
}

// A scan of the history that fails leaves who changed the pages not
// known (no "by" line at all), never known as "no one": no page's last
// change is taken from a history not read.
func TestLastCommitsScanThatFailsIsNotKnown(t *testing.T) {
	storeOnDiskOnly(t, "git log failing")
	cn := lastCommitsWiki(t)
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p")
	plaintest.FailingGit(t, "log")
	if by := cn.WhoChanged(&shared.Req{User: access.AsUser("alice")}); by != nil {
		t.Errorf("the scan failed: known, p %q", whoOfP(t, cn, by))
	}
}

// The versions since the scan, read where the history moved, that fail
// to be read leave who changed the pages not known, and are read again
// after a minute: never the moved history taken as seen with the old
// answers.
func TestLastCommitsSinceThatFailsIsNotKnown(t *testing.T) {
	storeOnDiskOnly(t, "git log failing")
	cn := lastCommitsWiki(t)
	alice := access.AsUser("alice")
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p")
	wantWho(t, "scanned", whoFor(t, cn, alice, "main/p"), map[string]string{"main/p": "by alice"})
	accesstest.CommitPage(t, cn.Access, "main/p.md", "bob", "Update p again")
	t.Run("failing", func(t *testing.T) {
		plaintest.FailingGit(t, "log")
		if by := cn.WhoChanged(&shared.Req{User: alice}); by != nil && whoOfP(t, cn, by) != "" {
			t.Errorf("the versions since failed: known, p %q", whoOfP(t, cn, by))
		}
	})
	lastAgainMinute(cn)
	wantWho(t, "git again", whoFor(t, cn, alice, "main/p"), map[string]string{"main/p": "by bob"})
}

// A page's log the history couldn't give is an error, never a page
// without versions: git's log failing, the count of the lines of a move
// away failing, and main's .git gone under a running wiki
// (which git's own log of the file read as no history: now an error).
func TestPageLogFailIsAnError(t *testing.T) {
	storeOnDiskOnly(t, "git log failing, .git taken away")
	cn := pageLogWiki(t)
	alice := access.AsUser("alice")
	c2 := filepath.Join(cn.Cfg.Data, "main", "c2.md")
	if len(must(cn.PageLog(alice, false, c2))) == 0 {
		t.Fatal("no versions of c2")
	}
	t.Run("git log fails", func(t *testing.T) {
		plaintest.FailingGit(t, "log")
		if log, err := cn.PageLog(alice, false, c2); err == nil {
			t.Errorf("no error: %+v", log)
		}
	})
	t.Run("a move's lines fail", func(t *testing.T) {
		real, err := exec.LookPath("git")
		if err != nil {
			t.Skip("no git")
		}
		bin := t.TempDir()
		script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = --max-count=1 ] && { echo 'fatal: failing on purpose' >&2; exit 1; }; done\nexec " + real + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		if log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "main", "a.md"), 0); err == nil { // renamed to b
			t.Errorf("no error: %s", pageLogRows(log))
		}
	})
	if err := os.Rename(filepath.Join(cn.Cfg.Data, "main", ".git"), filepath.Join(cn.Cfg.Data, "main", ".git-away")); err != nil {
		t.Fatal(err)
	}
	if log, err := cn.PageLog(alice, false, c2); err == nil {
		t.Errorf(".git gone: no error: %+v", log)
	}
}
