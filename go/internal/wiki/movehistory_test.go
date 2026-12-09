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

// hasSha: whether one of entries is the commit sha.
func hasSha(entries []GitEntry, sha string) bool {
	return history.VersionIndex(entries, sha) >= 0
}

// A page moved from dev to ops: in ops its history is the move alone, for
// alice, who is in both, as for bob, in ops only; bob's entry names no
// place, alice's names where it was. In dev the old name keeps its
// versions up to the move, for carol and alice. A version from before the
// move is restored in ops as one the page never had: refused alike.
func TestAMovedPagesHistoryStartsAtTheMove(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice, bob, carol := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("carol")
	first := commitText(t, wk, "alice", "spaces/dev/p.md", "# P\n\nfirst dev words\n", "Create spaces/dev/p")
	commitText(t, wk, "carol", "spaces/dev/p.md", "# P\n\nsecond dev words\n", "Update spaces/dev/p")
	never := commitText(t, wk, "alice", "other.md", "# Other\n", "Create other")
	movePageTo(t, wk, alice, "spaces/dev/p", "spaces/ops/p")
	for _, u := range []access.Asker{alice, bob} {
		log := logOf(wk, u, "spaces/ops/p.md")
		if len(log) != 1 || log[0].Path != "spaces/ops/p.md" {
			t.Errorf("%s reads %d versions in ops: %+v", u.Name, len(log), log)
		}
	}
	bobs := logOf(wk, bob, "spaces/ops/p.md")
	if label := history.VersionLabel(bobs[0], bobs); label != commitwords.MovedInMessage {
		t.Errorf("bob's label of the move: %q", label)
	}
	alices := logOf(wk, alice, "spaces/ops/p.md")
	if label := history.VersionLabel(alices[0], alices); !strings.Contains(label, "spaces/dev/p") {
		t.Errorf("alice's label of the move: %q", label)
	}
	for _, u := range []access.Asker{alice, carol} {
		if log := logOf(wk, u, "spaces/dev/p.md"); len(log) != 3 || !hasSha(log, first) {
			t.Errorf("%s reads %d versions of the old name in dev", u.Name, len(log))
		}
	}
	if log := logOf(wk, bob, "spaces/dev/p.md"); len(log) != 0 {
		t.Errorf("bob reads the old name's versions in dev: %+v", log)
	}
	_, _, before := wk.RestorePageOp(alice, "spaces/ops/p", first, "")
	_, _, unknown := wk.RestorePageOp(alice, "spaces/ops/p", never, "")
	if before == nil || unknown == nil ||
		strings.ReplaceAll(before.Error(), first[:7], "?") != strings.ReplaceAll(unknown.Error(), never[:7], "?") {
		t.Errorf("a version from before the move restored: %v; one it never had: %v", before, unknown)
	}
	if text := fileText(t, filepath.Join(wk.Cfg.Data, "spaces/ops/p.md")); strings.Contains(text, "first dev words") {
		t.Errorf("dev's past restored into ops: %q", text)
	}
	if _, _, ok := wk.VersionText(filepath.Join(wk.Cfg.Data, "spaces/ops/p.md"), alices, first); ok {
		t.Error("a version from before the move is read in ops")
	}
}

// A to B to A: in dev the history holds dev's two stretches, under its one
// name, and never ops's; ops keeps its own stretch at the old name there,
// from the move in to the move out.
func TestAPageMovedAwayAndBackReadsOnlyItsSpacesStretches(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice, bob, carol := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("carol")
	one := commitText(t, wk, "carol", "spaces/dev/p.md", "# P\n\ndev one\n", "Create spaces/dev/p")
	movePageTo(t, wk, alice, "spaces/dev/p", "spaces/ops/p")
	secret := commitText(t, wk, "bob", "spaces/ops/p.md", "# P\n\nops secret\n", "Update spaces/ops/p")
	movePageTo(t, wk, alice, "spaces/ops/p", "spaces/dev/p")
	commitText(t, wk, "carol", "spaces/dev/p.md", "# P\n\ndev two\n", "Update spaces/dev/p")
	for _, u := range []access.Asker{alice, carol} {
		log := logOf(wk, u, "spaces/dev/p.md")
		if len(log) != 4 || !hasSha(log, one) || hasSha(log, secret) {
			t.Errorf("%s reads in dev %+v", u.Name, log)
		}
		for _, e := range log {
			if e.Path != "spaces/dev/p.md" {
				t.Errorf("%s reads a version of %s in dev", u.Name, e.Path)
			}
		}
	}
	carols := logOf(wk, carol, "spaces/dev/p.md")
	for _, e := range carols {
		if strings.Contains(history.VersionLabel(e, carols), "ops") {
			t.Errorf("carol is told of ops: %q", history.VersionLabel(e, carols))
		}
	}
	for _, u := range []access.Asker{alice, bob} {
		if log := logOf(wk, u, "spaces/ops/p.md"); len(log) != 3 || !hasSha(log, secret) || hasSha(log, one) {
			t.Errorf("%s reads at the old name in ops %+v", u.Name, log)
		}
	}
}

// A rename inside one space is followed, as before.
func TestARenameInsideASpaceKeepsItsHistory(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice := access.AsUser("alice")
	one := commitText(t, wk, "alice", "spaces/dev/p.md", "# P\n\none\n", "Create spaces/dev/p")
	movePageTo(t, wk, alice, "spaces/dev/p", "spaces/dev/q")
	if log := logOf(wk, alice, "spaces/dev/q.md"); len(log) != 2 || !hasSha(log, one) || log[1].Path != "spaces/dev/p.md" {
		t.Errorf("the renamed page's versions: %+v", log)
	}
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
	n, by, base := changesSince(wk.WatchesOf("alice"), wk, alice, "spaces/ops/p")
	if n != 1 || by != "bob" || base != "" {
		t.Errorf("news of the moved page: %d by %q since %q", n, by, base)
	}
}
