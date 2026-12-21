package pages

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
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// moveListedBy: the commit Deleted Pages lists the name slug by ("" for none).
func moveListedBy(cn *Pages, slug string) string {
	for _, p := range cn.ListDeletedPages() {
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
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	moveCommitText(t, cn, "alice", "main/memo.md", "# Memo\n\nThe first memo.\n", "Create memo")
	if _, err := cn.DeletePageOp(ph, alice, "main/memo", ""); err != nil {
		t.Fatal(err)
	}
	gone := storeHead(t, cn)
	moveCommitText(t, cn, "alice", "main/draft.md", "# Draft\n", "Create draft")
	moveRenameAsked(t, ph, cn, alice, "main/draft", "main/memo")
	moveRenameAsked(t, ph, cn, alice, "main/memo", "main/memo-two")
	if got := moveListedBy(cn, "main/memo"); got != gone {
		t.Fatalf("memo listed by %q, want its deletion %q", got, gone)
	}
	if sha, _, _, ok := cn.LastDeletion(alice, "main/memo"); !ok || sha != gone {
		t.Errorf("the prompt offers %q (%v), the list %q", sha, ok, gone)
	}
	if _, text, ok := cn.DeletedVersion(alice, "main/memo", gone); !ok || !strings.Contains(text, "The first memo") {
		t.Errorf("the listed memo reads %q (%v)", text, ok)
	}
	if _, err := cn.RestoreDeletedOp(ph, alice, "main/memo", gone, ""); err != nil {
		t.Fatalf("Restore of the listed memo: %v", err)
	}
	if b := storeFile(t, cn, filepath.Join(cn.Cfg.Data, "main", "memo.md")); !strings.Contains(b, "The first memo") {
		t.Errorf("memo now: %q", b)
	}
	// There now: the door brings back nothing over it.
	if _, err := cn.RestoreDeletedOp(ph, alice, "main/memo", gone, ""); err == nil {
		t.Error("restored over the page at the name")
	}
}

// memo deleted, made anew and renamed to memo-two inside its space: the
// prompt offers the first memo, as the list does, never a copy of the page
// that lives on as memo-two; a name only renamed inside its space offers
// nothing, nor does the rename's commit.
func TestThePromptOffersWhatTheListOffers(t *testing.T) {
	t.Parallel()
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	moveCommitText(t, cn, "alice", "main/memo.md", "# Memo\n\nThe first memo.\n", "Create memo")
	if _, err := cn.DeletePageOp(ph, alice, "main/memo", ""); err != nil {
		t.Fatal(err)
	}
	gone := storeHead(t, cn)
	moveCommitText(t, cn, "alice", "main/memo.md", "# Memo\n\nAnother memo.\n", "Create memo")
	moveRenameAsked(t, ph, cn, alice, "main/memo", "main/memo-two")
	renamed := storeHead(t, cn)
	sha, _, _, ok := cn.LastDeletion(alice, "main/memo")
	if !ok || sha != gone || moveListedBy(cn, "main/memo") != gone {
		t.Errorf("the prompt offers %q (%v), the list %q, want %q", sha, ok, moveListedBy(cn, "main/memo"), gone)
	}
	if _, text, ok := cn.DeletedVersion(alice, "main/memo", sha); !ok || !strings.Contains(text, "The first memo") {
		t.Errorf("the prompt brings back %q (%v)", text, ok)
	}
	if _, _, ok := cn.DeletedVersion(alice, "main/memo", renamed); ok {
		t.Error("the rename inside its space read as taking memo away")
	}
	moveCommitText(t, cn, "alice", "main/plan.md", "# Plan\n", "Create plan")
	moveRenameAsked(t, ph, cn, alice, "main/plan", "main/plan-two")
	if sha, _, _, ok := cn.LastDeletion(alice, "main/plan"); ok || moveListedBy(cn, "main/plan") != "" {
		t.Errorf("a name only renamed offers %q", sha)
	}
}

// A page moved from ops to dev: the prompt at its old name offers the
// move, as the list does, and bob, in ops, brings it back there; carol, in
// dev alone, may not.
func TestThePromptOffersAPageMovedOut(t *testing.T) {
	t.Parallel()
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	moveCommitText(t, cn, "alice", layouttest.Space("ops", "run.md"), "# Run\n", "Create run")
	moveRenameAsked(t, ph, cn, alice, layouttest.Space("ops", "run"), layouttest.Space("dev", "run"))
	moved := storetest.HeadSHA(t, cn.Store, "ops")
	if sha, _, _, ok := cn.LastDeletion(alice, layouttest.Space("ops", "run")); !ok || sha != moved || moveListedBy(cn, layouttest.Space("ops", "run")) != moved {
		t.Errorf("the prompt offers %q (%v), want the move %q", sha, ok, moved)
	}
	if _, err := cn.RestoreDeletedOp(ph, access.AsUser("carol"), layouttest.Space("ops", "run"), moved, ""); err == nil {
		t.Error("carol restored a page of ops")
	}
	if _, err := cn.RestoreDeletedOp(ph, access.AsUser("bob"), layouttest.Space("ops", "run"), moved, ""); err != nil {
		t.Fatal(err)
	}
	if b := storePage(cn, layouttest.Space("ops", "run.md")); b != "# Run\n" {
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
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	carol := access.AsUser("carol")
	rel := "ſpaces/dev/p.md"
	moveCommitText(t, cn, "alice", rel, "# P\n\nKept from everyone.\n", "Create p")
	p := filepath.Join(cn.Cfg.Data, rel)
	gone := storeLand(t, cn, "alice", "Delete p", map[string]*string{rel: nil})
	if !cn.CanWrite(carol, "ſpaces/dev/p") || cn.CanSeeInHistory(carol, rel) {
		t.Fatal("the case isn't one of a page carol writes and whose past is no one's")
	}
	if _, text, ok := cn.DeletedVersion(carol, "ſpaces/dev/p", gone); ok {
		t.Errorf("carol reads %q", text)
	}
	_, err := cn.RestoreDeletedOp(ph, carol, "ſpaces/dev/p", gone, "")
	_, errNone := cn.RestoreDeletedOp(ph, carol, "ſpaces/dev/p", strings.Repeat("0", 40), "")
	if err == nil || errNone == nil || err.Error() != strings.Replace(errNone.Error(), "0000000", storeShort(gone, 7), 1) {
		t.Errorf("carol's restore answers %v, a commit that took nothing %v", err, errNone)
	}
	if pagefiles.Exists(p) || storeHas(cn, p) {
		t.Errorf("carol restored %q", storeFile(t, cn, p))
	}
}

// moveHistoryContent: a content with git and users: alice in dev and ops,
// carol in dev, bob in ops, each space and user's a repository; the main space everyone's (wiki's historyWiki,
// movehistory_test.go).
func moveHistoryContent(t *testing.T) *Pages {
	t.Helper()
	cn := testPages(t, nil)
	withGroups(t, cn, nil, "alice:dev,ops", "carol:dev", "bob:ops")
	storetest.GitOn(t, cn.Store, "dev", "ops", "~/alice/home", "~/bob/home", "~/carol/home") // each a repository before a file written in it is committed
	return cn
}

// moveCommitText writes text to the page rel and commits it as user with
// msg; the commit's sha (wiki's commitText, movehistory_test.go).
func moveCommitText(t *testing.T, cn *Pages, user, rel, text, msg string) string {
	t.Helper()
	if store.OpenerInUse() != nil {
		return storeLand(t, cn, user, msg, map[string]string{rel: text})
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	_ = os.MkdirAll(filepath.Dir(p), 0o777)
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	storeCommitByStore(t, cn, user, msg, p)
	key, _, _ := place.StoreOf(place.SpaceStores, rel)
	return storetest.HeadSHA(t, cn.Store, key)
}

// moveRenameAsked renames slug to newSlug as user, asked and answered
// (wiki's movePageTo, movehistory_test.go).
func moveRenameAsked(t *testing.T, ph shared.PagesHeld, cn *Pages, user access.Asker, slug, newSlug string) {
	t.Helper()
	if _, _, err := cn.RenamePageOp(ph, user, slug, newSlug, "", yesTo(cn, user, slug, newSlug)); err != nil {
		t.Fatal(err)
	}
}

// A task's files are no pages: a task's .md file the main space's folder
// kept before the upgrade (alice's private task's, moved to her space by
// it), one deleted there since and one deleted in dev's folder are in no
// Deleted Pages, offered by no prompt and read by no door of the list.
func TestATasksFilesAreNoDeletedPages(t *testing.T) {
	storeOnDiskOnly(t, "task files of the earlier layout moved by an upgrade under git; no store holds a .md under _tasks")
	t.Parallel()
	cn := pastContentTaskPastWiki(t)
	rel := layouttest.Tasks(layouttest.Main, "files/t-alice/notes.md")
	pastContentCommitFiles(t, cn, "Upload "+rel, map[string]string{rel: "# Hushed\n\nAlice's own.\n"})
	if _, err := pastContentTaskPastMove(t, cn); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{layouttest.Tasks(layouttest.Main, "files/t-shared/plain.md"), layouttest.Tasks(layouttest.Space("dev"), "files/t-dev/spec.md")} {
		pastContentCommitFiles(t, cn, "Upload "+f, map[string]string{f: "# File\n"})
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(f))
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if err := cn.GitCommit("alice", "Delete "+f, p); err != nil {
			t.Fatal(err)
		}
	}
	for _, slug := range []string{layouttest.Tasks(layouttest.Main, "files/t-alice/notes"), layouttest.Tasks(layouttest.Main, "files/t-shared/plain"), layouttest.Tasks(layouttest.Space("dev"), "files/t-dev/spec")} {
		if sha := moveListedBy(cn, slug); sha != "" {
			t.Errorf("Deleted Pages lists %s", slug)
		}
		if sha, _, _, ok := cn.LastDeletion(access.AsUser("alice"), slug); ok {
			t.Errorf("the prompt at %s offers %s", slug, sha)
		}
	}
}

// A restore at the version that took the page away is refused naming
// that version by its first 7, asked by its whole id or by those 7; so
// is Deleted Pages' Restore of a version that took no page of that name.
func TestRestoreAtTheDeletingVersionNamesItBySeven(t *testing.T) {
	storeOnDiskOnly(t, "git's ids, a person shown their first 7")
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	created := pastContentCommitPage(t, cn, "main/p.md", "# P\n\nfirst\n", "Create p")
	gone := storeLand(t, cn, "alice", "Delete p", map[string]*string{"main/p.md": nil})
	pastContentCommitPage(t, cn, "main/p.md", "# P\n\nagain\n", "Create p again")
	ph := sharedtest.HoldPages(t, cn)
	for _, asked := range []string{gone, gone[:7]} {
		_, _, err := cn.RestorePageOp(ph, alice, "main/p", asked, "")
		if want := msgPageVersionHasNoText.With(gone[:7], "main/p").String(); err == nil || err.Error() != want {
			t.Errorf("restore at %s: %v, want %q", asked, err, want)
		}
	}
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "main", "p.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.RestoreDeletedOp(ph, alice, "main/p", created, ""); err == nil || err.Error() != msgPageVersionHasNoText.With(created[:7], "main/p").String() {
		t.Errorf("Deleted Pages' restore at the creation: %v", err)
	}
}
