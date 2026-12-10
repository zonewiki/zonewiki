package wiki

// What Deleted Pages offers for a name (docs/spec/navigation.md, Deleted
// Pages): its line, its title's version, its Restore and the prompt at the
// name's address are the one page, the newest a commit took out of its
// place, brought back as it was last, whatever the name's history follows
// to since.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
)

// listedBy: the commit Deleted Pages lists the name slug by ("" for none).
func listedBy(wk *Wiki, slug string) string {
	for _, p := range wk.ListDeletedPages() {
		if p.Slug == slug {
			return p.Sha
		}
	}
	return ""
}

// memo deleted; then draft renamed to memo inside the main space, and on
// to memo-two: the name's history follows draft, but the first memo is
// listed, and comes back as it was from the list and from the prompt.
func TestADeletedPageComesBackPastARenameIntoItsName(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice := access.AsUser("alice")
	commitText(t, wk, "alice", "memo.md", "# Memo\n\nThe first memo.\n", "Create memo")
	if _, err := wk.DeletePageOp(alice, "memo", ""); err != nil {
		t.Fatal(err)
	}
	gone := headOf(t, wk)
	commitText(t, wk, "alice", "draft.md", "# Draft\n", "Create draft")
	movePageTo(t, wk, alice, "draft", "memo")
	movePageTo(t, wk, alice, "memo", "memo-two")
	if got := listedBy(wk, "memo"); got != gone {
		t.Fatalf("memo listed by %q, want its deletion %q", got, gone)
	}
	if sha, _, _, ok := wk.LastDeletion(alice, "memo"); !ok || sha != gone {
		t.Errorf("the prompt offers %q (%v), the list %q", sha, ok, gone)
	}
	if _, text, ok := wk.DeletedVersion(alice, "memo", gone); !ok || !strings.Contains(text, "The first memo") {
		t.Errorf("the listed memo reads %q (%v)", text, ok)
	}
	if _, err := wk.RestoreDeletedOp(alice, "memo", gone, ""); err != nil {
		t.Fatalf("Restore of the listed memo: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, "memo.md")); !strings.Contains(string(b), "The first memo") {
		t.Errorf("memo now: %q", b)
	}
	// There now: the door brings back nothing over it.
	if _, err := wk.RestoreDeletedOp(alice, "memo", gone, ""); err == nil {
		t.Error("restored over the page at the name")
	}
}

// memo deleted, made anew and renamed to memo-two inside its space: the
// prompt offers the first memo, as the list does, never a copy of the page
// that lives on as memo-two; a name only renamed inside its space offers
// nothing, nor does the rename's commit.
func TestThePromptOffersWhatTheListOffers(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice := access.AsUser("alice")
	commitText(t, wk, "alice", "memo.md", "# Memo\n\nThe first memo.\n", "Create memo")
	if _, err := wk.DeletePageOp(alice, "memo", ""); err != nil {
		t.Fatal(err)
	}
	gone := headOf(t, wk)
	commitText(t, wk, "alice", "memo.md", "# Memo\n\nAnother memo.\n", "Create memo")
	movePageTo(t, wk, alice, "memo", "memo-two")
	renamed := headOf(t, wk)
	sha, _, _, ok := wk.LastDeletion(alice, "memo")
	if !ok || sha != gone || listedBy(wk, "memo") != gone {
		t.Errorf("the prompt offers %q (%v), the list %q, want %q", sha, ok, listedBy(wk, "memo"), gone)
	}
	if _, text, ok := wk.DeletedVersion(alice, "memo", sha); !ok || !strings.Contains(text, "The first memo") {
		t.Errorf("the prompt brings back %q (%v)", text, ok)
	}
	if _, _, ok := wk.DeletedVersion(alice, "memo", renamed); ok {
		t.Error("the rename inside its space read as taking memo away")
	}
	commitText(t, wk, "alice", "plan.md", "# Plan\n", "Create plan")
	movePageTo(t, wk, alice, "plan", "plan-two")
	if sha, _, _, ok := wk.LastDeletion(alice, "plan"); ok || listedBy(wk, "plan") != "" {
		t.Errorf("a name only renamed offers %q", sha)
	}
}

// A page moved from ops to dev: the prompt at its old name offers the
// move, as the list does, and bob, in ops, brings it back there; carol, in
// dev alone, may not.
func TestThePromptOffersAPageMovedOut(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	alice := access.AsUser("alice")
	commitText(t, wk, "alice", "spaces/ops/run.md", "# Run\n", "Create run")
	movePageTo(t, wk, alice, "spaces/ops/run", "spaces/dev/run")
	moved := headOf(t, wk)
	if sha, _, _, ok := wk.LastDeletion(alice, "spaces/ops/run"); !ok || sha != moved || listedBy(wk, "spaces/ops/run") != moved {
		t.Errorf("the prompt offers %q (%v), want the move %q", sha, ok, moved)
	}
	if _, err := wk.RestoreDeletedOp(access.AsUser("carol"), "spaces/ops/run", moved, ""); err == nil {
		t.Error("carol restored a page of ops")
	}
	if _, err := wk.RestoreDeletedOp(access.AsUser("bob"), "spaces/ops/run", moved, ""); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, "spaces/ops/run.md")); string(b) != "# Run\n" {
		t.Errorf("run now: %q", b)
	}
}

// A file whose versions the history gives no one (HistoryPlaceOf: ſpaces/,
// a spelling of spaces/ no name check finds, though PlaceOf reads it as
// dev's on disk): Deleted Pages' door neither reads nor restores its last
// version for carol, who writes there now, as for a commit that took
// nothing away; no door to the past reads more than the page's history.
func TestADeletedVersionTheHistoryGivesNoOneStaysUnread(t *testing.T) {
	t.Parallel()
	wk := historyWiki(t)
	carol := access.AsUser("carol")
	rel := "ſpaces/dev/p.md"
	commitText(t, wk, "alice", rel, "# P\n\nKept from everyone.\n", "Create p")
	p := filepath.Join(wk.Cfg.Data, rel)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := wk.GitCommit("alice", "Delete p", p); err != nil {
		t.Fatal(err)
	}
	gone := headOf(t, wk)
	if !wk.CanWrite(carol, "ſpaces/dev/p") || wk.CanSeeInHistory(carol, rel) {
		t.Fatal("the case isn't one of a page carol writes and whose past is no one's")
	}
	if _, text, ok := wk.DeletedVersion(carol, "ſpaces/dev/p", gone); ok {
		t.Errorf("carol reads %q", text)
	}
	_, err := wk.RestoreDeletedOp(carol, "ſpaces/dev/p", gone, "")
	_, errNone := wk.RestoreDeletedOp(carol, "ſpaces/dev/p", strings.Repeat("0", 40), "")
	if err == nil || errNone == nil || err.Error() != strings.Replace(errNone.Error(), "0000000", gone[:7], 1) {
		t.Errorf("carol's restore answers %v, a commit that took nothing %v", err, errNone)
	}
	if pagefiles.Exists(p) {
		t.Errorf("carol restored %q", fileText(t, p))
	}
}

// A task's files are no pages: a task's .md file the main space's folder
// kept before the upgrade (alice's private task's, moved to her space by
// it), one deleted there since and one deleted in dev's folder are in no
// Deleted Pages, offered by no prompt and read by no door of the list.
func TestATasksFilesAreNoDeletedPages(t *testing.T) {
	t.Parallel()
	wk := taskPastWiki(t)
	rel := "_tasks/files/t-alice/notes.md"
	commitFiles(t, wk, "Upload "+rel, map[string]string{rel: "# Hushed\n\nAlice's own.\n"})
	if _, err := taskPastMove(t, wk); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"_tasks/files/t-shared/plain.md", "spaces/dev/_tasks/files/t-dev/spec.md"} {
		commitFiles(t, wk, "Upload "+f, map[string]string{f: "# File\n"})
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(f))
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := wk.GitCommit("alice", "Delete "+f, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{"_tasks/files/t-alice/notes", "_tasks/files/t-shared/plain", "spaces/dev/_tasks/files/t-dev/spec"} {
		if sha := listedBy(wk, slug); sha != "" {
			t.Errorf("Deleted Pages lists %s", slug)
		}
		if sha, _, _, ok := wk.LastDeletion(access.AsUser("alice"), slug); ok {
			t.Errorf("the prompt at %s offers %s", slug, sha)
		}
	}
}
