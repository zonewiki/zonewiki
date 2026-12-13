package news

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Who a commit's pages named before it is read from the history's text
// of each page in the commit's parent (mentionsBefore): a page the parent
// hasn't is nothing before; a text the history couldn't read tells
// nothing for that page (logged), never everyone it names again.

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

// The parent's text of p.md gone from .git/objects: p.md tells nothing,
// rather than bob being told again of the mention he was told of.
func TestMentionsBeforeTellNothingForATextThatCantBeRead(t *testing.T) {
	t.Parallel()
	wk, parent := mentionsBeforeWiki(t)
	blob := strings.TrimSpace(wk.RunGit("rev-parse", parent+":p.md").Stdout)
	if err := os.Remove(filepath.Join(wk.Cfg.Data, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatal(err)
	}
	if pages, before, _ := wk.mentionsBefore("alice", []string{"p.md"}, parent); pages["p.md"] != "" {
		t.Errorf("p.md tells, though its text before couldn't be read: %v %v", pages, before)
	}
}
