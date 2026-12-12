package wiki

// A moved page's history starts at the move (docs/spec/rendering.md,
// Renames in the history): a page's history doesn't cross spaces, for
// anyone, also for who is in both; the versions before the move are the
// old space's, read at the old name there.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"

	"zonewiki/internal/commitwords"
)

// historyWiki: a wiki with git and users: alice in dev and ops, carol in
// dev, bob in ops; the main space everyone's.
func historyWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:dev,ops", "carol:dev", "bob:ops")
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	return wk
}

// commitText writes text to the page rel and commits it as user with msg;
// the commit's sha.
func commitText(t *testing.T, wk *Wiki, user, rel, text, msg string) string {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	_ = os.MkdirAll(filepath.Dir(p), 0o777)
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wk.GitCommit(user, msg, p); err != nil {
		t.Fatal(err)
	}
	return headOf(t, wk)
}

// headOf: the wiki's latest commit.
func headOf(t *testing.T, wk *Wiki) string {
	t.Helper()
	return strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
}

// movePageTo renames slug to newSlug as user, asked and answered.
func movePageTo(t *testing.T, wk *Wiki, user access.Asker, slug, newSlug string) {
	t.Helper()
	if _, _, err := wk.RenamePageOp(user, slug, newSlug, "", yesTo(wk, user, slug, newSlug)); err != nil {
		t.Fatal(err)
	}
}

// logOf: the page rel's versions as user reads them.
func logOf(wk *Wiki, user access.Asker, rel string) []GitEntry {
	return must(wk.PageLog(user, filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))))
}

// Every kind of move starts the history in the space the page enters: a
// folder's, from the main space into a made space, from a personal space
// into one, a note moved to the wiki, an ended space's pages moved whole.
func TestEveryMoveToAnotherSpaceStartsTheHistory(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice, carol := access.AsUser("alice"), access.AsUser("carol")
	commitText(t, wk, "alice", "spaces/dev/f/a.md", "# A\n\none\n", "Create spaces/dev/f/a")
	commitText(t, wk, "alice", "spaces/dev/f/a.md", "# A\n\ntwo\n", "Update spaces/dev/f/a")
	if _, _, _, err := wk.MoveFolderOp(alice, "spaces/dev/f", "spaces/ops/f", "", folderYes(wk, alice, "spaces/dev/f", "spaces/ops/f")); err != nil {
		t.Fatal(err)
	}
	commitText(t, wk, "alice", "m.md", "# M\n\none\n", "Create m")
	commitText(t, wk, "alice", "m.md", "# M\n\ntwo\n", "Update m")
	movePageTo(t, wk, alice, "m", "spaces/dev/m")
	commitText(t, wk, "alice", "spaces/~/alice/q.md", "# Q\n\none\n", "Create spaces/~/alice/q")
	commitText(t, wk, "alice", "spaces/~/alice/q.md", "# Q\n\ntwo\n", "Update spaces/~/alice/q")
	movePageTo(t, wk, alice, "spaces/~/alice/q", "spaces/dev/q")
	for _, rel := range []string{"spaces/ops/f/a.md", "spaces/dev/m.md", "spaces/dev/q.md"} {
		if log := logOf(wk, alice, rel); len(log) != 1 {
			t.Errorf("%s: %d versions, want the move alone", rel, len(log))
		}
	}
	q := logOf(wk, carol, "spaces/dev/q.md")
	if len(q) != 1 || history.VersionLabel(q[0], q) != commitwords.MovedInMessage {
		t.Errorf("carol's history of a page from alice's own space: %+v", q)
	}

	ended := gitOpsWiki(t)
	writeSpace(t, ended, "shed", "members = alice:owns\n")
	commitText(t, ended, "alice", "spaces/garden/beds.md", "# Beds\n\nmore\n", "Update spaces/garden/beds")
	if _, err := endIt(t, ended, access.AsUser("alice"), "garden", SpacePagesMove, "shed", "old-garden"); err != nil {
		t.Fatal(err)
	}
	if log := logOf(ended, access.AsUser("alice"), "spaces/shed/old-garden/beds.md"); len(log) != 1 {
		t.Errorf("an ended space's page in shed: %d versions, want the move alone", len(log))
	}
}

// Updates count only what happened since the move on a moved watched page:
// alice saw p in dev, carol changed it there, alice moved it to ops, bob
// changed it there: one change, bob's, and no version from before the move
// to diff from.
func TestAWatchedPagesNewsStartAtTheMove(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice := access.AsUser("alice")
	seen := commitText(t, wk, "alice", "spaces/dev/p.md", "# P\n\none\n", "Create spaces/dev/p")
	wk.SetWatch(alice, "spaces/dev/p", true)
	wk.ChangeWatches("alice", func(w *Watched) bool {
		if w.Seen == nil {
			w.Seen = map[string]SeenAt{}
		}
		w.Seen["spaces/dev/p"] = SeenAt{At: 1, Sha: seen}
		return true
	})
	commitText(t, wk, "carol", "spaces/dev/p.md", "# P\n\ntwo\n", "Update spaces/dev/p")
	commitText(t, wk, "carol", "spaces/dev/p.md", "# P\n\nthree\n", "Update spaces/dev/p")
	movePageTo(t, wk, alice, "spaces/dev/p", "spaces/ops/p")
	commitText(t, wk, "bob", "spaces/ops/p.md", "# P\n\nfour\n", "Update spaces/ops/p")
	n, by, base := changesSince(wk.WatchesOf("alice"), wk.News, alice, "spaces/ops/p")
	if n != 1 || by != "bob" || base != "" {
		t.Errorf("news of the moved page: %d by %q since %q", n, by, base)
	}
}
