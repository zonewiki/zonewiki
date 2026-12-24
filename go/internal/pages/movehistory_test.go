package pages

// A moved page's history starts at the move (docs/spec/rendering.md,
// Renames in the history): a page's history doesn't cross spaces, for
// anyone, also for who is in both; the versions before the move are the
// old space's, read at the old name there.

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// logOf: the page rel's versions as user reads them.
func logOf(cn *Pages, user access.Asker, rel string) []history.GitEntry {
	return must(cn.PageLog(user, false, filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))))
}

// hasSha: whether one of entries is the commit sha.
func hasSha(entries []history.GitEntry, sha string) bool {
	return history.VersionIndex(entries, sha) >= 0
}

// A page moved from dev to ops: in ops its history is the move alone, for
// alice, who is in both, as for bob, in ops only; bob's entry names no
// place, alice's names where it was. In dev the old name keeps its
// versions up to the move, for carol and alice. A version from before the
// move is restored in ops as one the page never had: refused alike.
func TestAMovedPagesHistoryStartsAtTheMove(t *testing.T) {
	t.Parallel()
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice, bob, carol := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("carol")
	first := moveCommitText(t, cn, "alice", layouttest.Space("dev", "p.md"), "# P\n\nfirst dev words\n", "Create dev/p")
	moveCommitText(t, cn, "carol", layouttest.Space("dev", "p.md"), "# P\n\nsecond dev words\n", "Update dev/p")
	never := moveCommitText(t, cn, "alice", "main/other.md", "# Other\n", "Create main/other")
	moveRenameAsked(t, ph, cn, alice, layouttest.Space("dev", "p"), layouttest.Space("ops", "p"))
	for _, u := range []access.Asker{alice, bob} {
		log := logOf(cn, u, layouttest.Space("ops", "p.md"))
		if len(log) != 1 || log[0].Path != layouttest.Space("ops", "p.md") {
			t.Errorf("%s reads %d versions in ops: %+v", u.Name, len(log), log)
		}
	}
	bobs := logOf(cn, bob, layouttest.Space("ops", "p.md"))
	if label := history.VersionLabel(bobs[0], bobs); label != commitwords.MovedInMessage {
		t.Errorf("bob's label of the move: %q", label)
	}
	alices := logOf(cn, alice, layouttest.Space("ops", "p.md"))
	if label := history.VersionLabel(alices[0], alices); !strings.Contains(label, layouttest.Space("dev", "p")) {
		t.Errorf("alice's label of the move: %q", label)
	}
	for _, u := range []access.Asker{alice, carol} {
		if log := logOf(cn, u, layouttest.Space("dev", "p.md")); len(log) != 3 || !hasSha(log, first) {
			t.Errorf("%s reads %d versions of the old name in dev", u.Name, len(log))
		}
	}
	if log := logOf(cn, bob, layouttest.Space("dev", "p.md")); len(log) != 0 {
		t.Errorf("bob reads the old name's versions in dev: %+v", log)
	}
	_, _, before := cn.RestorePageOp(ph, alice, layouttest.Space("ops", "p"), first, "")
	_, _, unknown := cn.RestorePageOp(ph, alice, layouttest.Space("ops", "p"), never, "")
	if before == nil || unknown == nil ||
		strings.ReplaceAll(before.Error(), storage.ShortVersion(storage.Version(first)), "?") !=
			strings.ReplaceAll(unknown.Error(), storage.ShortVersion(storage.Version(never)), "?") {
		t.Errorf("a version from before the move restored: %v; one it never had: %v", before, unknown)
	}
	if text := plaintest.FileText(t, filepath.Join(cn.Cfg.Data, layouttest.Space("ops", "p.md"))); strings.Contains(text, "first dev words") {
		t.Errorf("dev's past restored into ops: %q", text)
	}
	if _, _, ok, err := cn.VersionText(t.Context(), filepath.Join(cn.Cfg.Data, layouttest.Space("ops", "p.md")), alices, first); ok || err != nil {
		t.Error("a version from before the move is read in ops")
	}
}

// A to B to A: in dev the history holds dev's two stretches, under its one
// name, and never ops's; ops keeps its own stretch at the old name there,
// from the move in to the move out.
func TestAPageMovedAwayAndBackReadsOnlyItsSpacesStretches(t *testing.T) {
	t.Parallel()
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice, bob, carol := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("carol")
	one := moveCommitText(t, cn, "carol", layouttest.Space("dev", "p.md"), "# P\n\ndev one\n", "Create dev/p")
	moveRenameAsked(t, ph, cn, alice, layouttest.Space("dev", "p"), layouttest.Space("ops", "p"))
	secret := moveCommitText(t, cn, "bob", layouttest.Space("ops", "p.md"), "# P\n\nops secret\n", "Update ops/p")
	moveRenameAsked(t, ph, cn, alice, layouttest.Space("ops", "p"), layouttest.Space("dev", "p"))
	moveCommitText(t, cn, "carol", layouttest.Space("dev", "p.md"), "# P\n\ndev two\n", "Update dev/p")
	for _, u := range []access.Asker{alice, carol} {
		log := logOf(cn, u, layouttest.Space("dev", "p.md"))
		if len(log) != 4 || !hasSha(log, one) || hasSha(log, secret) {
			t.Errorf("%s reads in dev %+v", u.Name, log)
		}
		for _, e := range log {
			if e.Path != layouttest.Space("dev", "p.md") {
				t.Errorf("%s reads a version of %s in dev", u.Name, e.Path)
			}
		}
	}
	carols := logOf(cn, carol, layouttest.Space("dev", "p.md"))
	for _, e := range carols {
		if strings.Contains(history.VersionLabel(e, carols), "ops") {
			t.Errorf("carol is told of ops: %q", history.VersionLabel(e, carols))
		}
	}
	for _, u := range []access.Asker{alice, bob} {
		if log := logOf(cn, u, layouttest.Space("ops", "p.md")); len(log) != 3 || !hasSha(log, secret) || hasSha(log, one) {
			t.Errorf("%s reads at the old name in ops %+v", u.Name, log)
		}
	}
}

// A rename inside one space is followed, as before.
func TestARenameInsideASpaceKeepsItsHistory(t *testing.T) {
	t.Parallel()
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	one := moveCommitText(t, cn, "alice", layouttest.Space("dev", "p.md"), "# P\n\none\n", "Create dev/p")
	moveRenameAsked(t, ph, cn, alice, layouttest.Space("dev", "p"), layouttest.Space("dev", "q"))
	if log := logOf(cn, alice, layouttest.Space("dev", "q.md")); len(log) != 2 || !hasSha(log, one) || log[1].Path != layouttest.Space("dev", "p.md") {
		t.Errorf("the renamed page's versions: %+v", log)
	}
}
