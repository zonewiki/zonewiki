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
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// moveListedBy: the commit Deleted Pages lists the name slug by ("" for none).
func moveListedBy(cn *Pages, slug string) string {
	for _, p := range must(cn.ListDeletedPages(must(cn.EveryPart()), must((&shared.Req{}).ListedStats(cn.Shared)))) {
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
	gone := accesstest.Head(t, cn.Access)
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
	if b := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "memo.md")); !strings.Contains(b, "The first memo") {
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
	gone := accesstest.Head(t, cn.Access)
	moveCommitText(t, cn, "alice", "main/memo.md", "# Memo\n\nAnother memo.\n", "Create memo")
	moveRenameAsked(t, ph, cn, alice, "main/memo", "main/memo-two")
	renamed := accesstest.Head(t, cn.Access)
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
	if b := accesstest.Text(cn.Access, layouttest.Space("ops", "run.md")); b != "# Run\n" {
		t.Errorf("run now: %q", b)
	}
}

// A deleted page of a space carol isn't in: Deleted Pages' door neither
// reads nor restores its last version for her, and answers as for a
// commit that took nothing away; no door to the past reads more than the
// page's history.
func TestADeletedVersionOfAnotherSpaceStaysUnread(t *testing.T) {
	t.Parallel()
	cn := moveHistoryContent(t)
	ph := sharedtest.HoldPages(t, cn)
	carol := access.AsUser("carol")
	rel, slug := layouttest.Space("ops", "p.md"), layouttest.Space("ops", "p")
	moveCommitText(t, cn, "alice", rel, "# P\n\nKept from carol.\n", "Create p")
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	gone := accesstest.Land(t, cn.Access, "alice", "Delete p", map[string]*string{rel: nil})
	if _, text, ok := cn.DeletedVersion(carol, slug, gone); ok {
		t.Errorf("carol reads %q", text)
	}
	_, err := cn.RestoreDeletedOp(ph, carol, slug, gone, "")
	_, errNone := cn.RestoreDeletedOp(ph, carol, slug, strings.Repeat("0", 40), "")
	if err == nil || errNone == nil || err.Error() != strings.Replace(errNone.Error(), "0000000", storeShort(gone, 7), 1) {
		t.Errorf("carol's restore answers %v, a commit that took nothing %v", err, errNone)
	}
	if pagefiles.Exists(p) || accesstest.Has(cn.Access, p) {
		t.Errorf("carol restored %q", accesstest.File(t, cn.Access, p))
	}
	if _, text, ok := cn.DeletedVersion(access.AsUser("bob"), slug, gone); !ok || !strings.Contains(text, "Kept from carol.") {
		t.Errorf("bob, in the space, reads %q, %v: the test asks nothing", text, ok)
	}
}

// moveHistoryContent: a content with git and users: alice in dev and ops,
// carol in dev, bob in ops, each space and user's a repository; the main space everyone's (wiki's historyWiki,
// movehistory_test.go).
func moveHistoryContent(t *testing.T) *Pages {
	t.Helper()
	cn := testPages(t, nil)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,ops", "carol:dev", "bob:ops")
	storetest.GitOn(t, cn.Store, "dev", "ops", "~/alice/home", "~/bob/home", "~/carol/home") // each a repository before a file written in it is committed
	return cn
}

// moveCommitText writes text to the page rel and commits it as user with
// msg; the commit's sha (wiki's commitText, movehistory_test.go).
func moveCommitText(t *testing.T, cn *Pages, user, rel, text, msg string) string {
	t.Helper()
	if storetest.KeptWhole() {
		return accesstest.Land(t, cn.Access, user, msg, map[string]string{rel: text})
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	_ = os.MkdirAll(filepath.Dir(p), 0o777)
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	storeCommitByStore(t, cn, user, msg, p)
	key, _, _ := place.StoreOf(rel)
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

// A task's files are no pages: a .md file deleted among the task files
// of the main space, of dev and of alice's own space is in no Deleted
// Pages, offered by no prompt and read by no door of the list.
func TestATasksFilesAreNoDeletedPages(t *testing.T) {
	storeOnDiskOnly(t, "a .md under _tasks/files, which no other store holds")
	t.Parallel()
	cn := moveHistoryContent(t)
	alice := access.AsUser("alice")
	for _, folder := range []string{layouttest.Main, layouttest.Space("dev"), layouttest.Own("alice")} {
		slug := layouttest.Tasks(folder, "files/t-one/notes")
		f := slug + ".md"
		moveCommitText(t, cn, "alice", f, "# Hushed\n", "Upload "+f)
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(f))
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		storeCommitByStore(t, cn, "alice", "Delete "+f, p)
		key, _, _ := place.StoreOf(f)
		gone := storetest.HeadSHA(t, cn.Store, key)
		if sha := moveListedBy(cn, slug); sha != "" {
			t.Errorf("Deleted Pages lists %s", slug)
		}
		if sha, _, _, ok := cn.LastDeletion(alice, slug); ok {
			t.Errorf("the prompt at %s offers %s", slug, sha)
		}
		if _, text, ok := cn.DeletedVersion(alice, slug, gone); ok {
			t.Errorf("the list's door reads %s: %q", slug, text)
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
	gone := accesstest.Land(t, cn.Access, "alice", "Delete p", map[string]*string{"main/p.md": nil})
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
