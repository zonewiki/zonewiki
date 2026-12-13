package news

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Who a commit's pages named before it is read from the history's text
// of each page in the commit's parent (mentionsBefore): a page the parent
// hasn't is nothing before; a text the history couldn't read makes the
// commit tell nothing (logged), never everyone it names again.

// mentionsBeforeWiki: test news with alice and bob, and p.md committed
// by alice naming bob, then again; the second commit's parent.
func mentionsBeforeWiki(t *testing.T) (*newsWiki, string) {
	t.Helper()
	wk := testNews(t, nil)
	newsWithGroups(t, wk, nil, "alice:dev", "bob:dev")
	newsCommitPage(t, wk, "p.md", "alice", "hello @bob")
	parent := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
	newsCommitPage(t, wk, "p.md", "alice", "hello again @bob")
	return wk, parent
}

// A page the parent has names who it named; one it hasn't names nobody
// before, so who it names now is told.
func TestMentionsBeforeReadTheParentsText(t *testing.T) {
	newsOnDiskOnly(t, "commits made and read with git by hand (RunGit), which only a git repository has")
	t.Parallel()
	wk, parent := mentionsBeforeWiki(t)
	pages, before, tells := wk.mentionsBefore("alice", []string{"p.md"}, parent)
	if !tells || pages["p.md"] != "p" || strings.Join(before, " ") != "bob" {
		t.Errorf("p.md before: %v %v %v", pages, before, tells)
	}
	newsCommitPage(t, wk, "q.md", "alice", "new @bob")
	pages, before, tells = wk.mentionsBefore("alice", []string{"q.md"}, parent)
	if !tells || pages["q.md"] != "q" || len(before) != 0 {
		t.Errorf("q.md, not in the parent: %v %v %v", pages, before, tells)
	}
}

// The parent's text of p.md gone from .git/objects: the commit tells
// nothing, rather than bob being told again of the mention he was told of.
func TestMentionsBeforeTellNothingForATextThatCantBeRead(t *testing.T) {
	newsOnDiskOnly(t, "commits made and read with git by hand (RunGit), which only a git repository has")
	t.Parallel()
	wk, parent := mentionsBeforeWiki(t)
	blob := strings.TrimSpace(wk.RunGit("rev-parse", parent+":p.md").Stdout)
	if err := os.Remove(filepath.Join(wk.Cfg.Data, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	if pages, before, tells := wk.mentionsBefore("alice", []string{"p.md"}, parent); tells || pages["p.md"] != "" {
		t.Errorf("p.md tells, though its text before couldn't be read: %v %v", pages, before)
	}
}

// A move a.md -> b.md whose old name's text before can't be read: b.md,
// new in the parent, would name nobody before, so its names would be
// told again; the commit tells nothing, since before is one pool over
// the commit's pages (a moved page is both its names).
func TestMentionsBeforeTellNothingForAMoveWhoseOldTextCantBeRead(t *testing.T) {
	newsOnDiskOnly(t, "commits made and read with git by hand (RunGit), which only a git repository has")
	t.Parallel()
	wk := testNews(t, nil)
	newsWithGroups(t, wk, nil, "alice:dev", "bob:dev")
	newsCommitPage(t, wk, "a.md", "alice", "hello @bob")
	parent := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
	wk.RunGit("mv", "a.md", "b.md")
	wk.RunGit("commit", "-q", "-m", "move")
	pages, before, tells := wk.mentionsBefore("alice", []string{"a.md", "b.md"}, parent)
	if !tells || strings.Join(before, " ") != "bob" {
		t.Fatalf("intact move: %v %v %v", pages, before, tells)
	}
	blob := strings.TrimSpace(wk.RunGit("rev-parse", parent+":a.md").Stdout)
	if err := os.Remove(filepath.Join(wk.Cfg.Data, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	if pages, before, tells := wk.mentionsBefore("alice", []string{"a.md", "b.md"}, parent); tells {
		t.Errorf("the move tells, though a.md's text before couldn't be read: %v %v", pages, before)
	}
}
