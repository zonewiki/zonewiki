package pages

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// carriedText: a guide with a link to a page that moves with it.
const carriedText = "# Guide\n\nAs [[/dev/a/x]] says.\n"

// carriedPages: proposalPages with the spaces dev and ops of alice, bob a
// member of dev, each with pages and dev/a and main/f with a guide; alice's
// assistant.
func carriedPages(t *testing.T) (*Pages, access.Asker) {
	t.Helper()
	pg, _ := proposalPages(t, "# Guide\n")
	accesstest.Users(t, pg.Access, "alice", "bob", "dana", "erin")
	pg.Settings().Users["dana"].Role = people.RoleAdmin
	accesstest.WriteSpace(t, pg.Access, "dev", "title = The devs\nmembers = alice:owns, bob:writes\n")
	accesstest.WriteSpace(t, pg.Access, "ops", "members = alice:owns\n")
	accesstest.WriteSpace(t, pg.Access, place.MainSpaceFile, "members = everyone, admins:owns\n")
	for rel, text := range map[string]string{
		"dev/a/AGENTS.md": carriedText, "dev/a/x.md": "# X\n\n[[/dev/a/y]]\n", "dev/a/y.md": "# Y\n", "dev/plain/z.md": "# Z\n", "dev/a2/s/CLAUDE.md": "# S\n",
		"dev/full/p.md": "# P\n", "dev/files/pic.png": "png", "ops/x.md": "# X\n", "main/f/CLAUDE.md": "# F\n", "main/f/x.md": "# X\n",
		"~/alice/home/own/AGENTS.md": "# Mine\n\n[[/~/alice/home/own/x]]\n", "~/alice/home/own/x.md": "# X\n",
	} {
		accesstest.ByHand(t, pg.Access, rel, &text)
	}
	alice := access.AsUser("alice")
	alice.ByToken = true
	return pg, alice
}

// carry: MoveFolderOp, and its note.
func carry(t *testing.T, pg *Pages, who access.Asker, from, to string) (note string, err error) {
	t.Helper()
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		_, _, _, err = pg.MoveFolderOp(ph, who, from, to, "", folderYes(pg, who, from, to))
	})
	return Partly(err)
}

// An owner's assistant moves a folder with its guide within the space, to a
// folder where nothing is: the guide's text stays byte for byte, which the
// answer says of its links, and the other pages' links follow. It can't undo
// it.
func TestAnAssistantMovesAFolderWithItsGuide(t *testing.T) {
	t.Parallel()
	pg, alice := carriedPages(t)
	note, err := carry(t, pg, alice, "dev/a", "dev/b/c")
	if err != nil || !strings.Contains(note, "no assistant changes the guide") {
		t.Fatalf("moved: %q, %v", note, err)
	}
	if got := accesstest.PageIfThere(t, pg.Access, "dev/b/c/AGENTS"); got != carriedText {
		t.Errorf("the guide reads %q", got)
	}
	if got := accesstest.PageIfThere(t, pg.Access, "dev/b/c/x"); got != "# X\n\n[[/dev/b/c/y]]\n" {
		t.Errorf("the page beside it reads %q", got)
	}
	if accesstest.PageIfThere(t, pg.Access, "dev/a/AGENTS") != "" {
		t.Error("the guide is where it was too")
	}
	change := []storage.VersionAt{{Store: "dev", ID: storage.Version(storetest.HeadSHA(t, pg.Store, "dev"))}}
	if _, err := pg.UndoAsked(alice, change); err == nil {
		t.Error("the assistant undoes the move")
	}
	dana := access.AsUser("dana") // the main space's owner
	dana.ByToken = true
	if note, err := carry(t, pg, dana, "main/f", "main/g"); err != nil || note != "" {
		t.Errorf("a main space's folder whose guide links nowhere: %q, %v", note, err)
	}
	if note, err := carry(t, pg, alice, "~/alice/home/own", "~/alice/home/new"); err != nil || note != "" {
		t.Errorf("a folder of the user's own space: %q, %v", note, err)
	}
	if got := accesstest.PageIfThere(t, pg.Access, "~/alice/home/new/AGENTS"); got != "# Mine\n\n[[/~/alice/home/new/x]]\n" {
		t.Errorf("the user's own guide, whose links follow, reads %q", got)
	}
}

// Every other move of a shared guide by an assistant is refused whole, an
// owner's with where it is made; the same folder is moved in the browser.
func TestAnAssistantMovesNoGuideElsewhere(t *testing.T) {
	t.Parallel()
	pg, alice := carriedPages(t)
	named := func(name string) access.Asker { user := access.AsUser(name); user.ByToken = true; return user }
	heads := func() string {
		return storetest.HeadSHA(t, pg.Store, "dev") + storetest.HeadSHA(t, pg.Store, "ops") + storetest.HeadSHA(t, pg.Store, "main")
	}
	before, owner := heads(), "An assistant moves a guide only with its folder"
	for _, c := range []struct {
		who      access.Asker
		from, to string
		says     string
	}{
		{alice, "dev/a", "ops/a", owner},                     // another space
		{alice, "~/alice/home/own", "dev/own", owner},        // private to shared
		{alice, "dev/a", "~/alice/home/a", owner},            // shared to private
		{alice, "dev/a", "dev/full", owner},                  // a page is there
		{alice, "dev/a", "dev/files", owner},                 // another file is there
		{alice, "dev/a2", "dev/full", owner},                 // a page is there, the guide deeper in the folder
		{alice, "dev", "dev2", "is a space's own folder"},    // a whole space
		{named("dana"), "main/f", "main", owner},             // it would be the wiki's own
		{named("bob"), "dev/a", "dev/b", "Only an owner of"}, // not theirs
		{alice.WithSpaces([]string{"ops"}), "dev/a", "dev/b", "No folder"},
	} {
		if _, err := carry(t, pg, c.who, c.from, c.to); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("%s's assistant moves %s to %s: %v, want %q", c.who.Name, c.from, c.to, err, c.says)
		}
	}
	// The guide's page alone, and a page that would be one.
	for _, c := range [][2]string{{"dev/a/AGENTS", "dev/b/AGENTS"}, {"dev/a/AGENTS", "dev/a/old"}, {"dev/a/x", "dev/b/AGENTS"}, {"dev/plain/z", "dev/plain/claude"}} {
		pg.WithPagesLocked(func(ph shared.PagesHeld) {
			if _, _, err := pg.RenamePageOp(ph, alice, c[0], c[1], "", ""); !refusedAs(err, refusal.RefusedReadOnly) {
				t.Errorf("the assistant renames %s to %s: %v", c[0], c[1], err)
			}
		})
	}
	if got := accesstest.PageIfThere(t, pg.Access, "dev/a/AGENTS"); got != carriedText || heads() != before {
		t.Errorf("something was written; the guide reads %q", got)
	}
	if _, err := carry(t, pg, access.AsUser("alice"), "dev/a", "dev/full"); err != nil {
		t.Errorf("in the browser: %v", err)
	}
}

// A guide that comes to a folder between the check of its move and the move
// itself is asked of again with the pages that move: an assistant may move the
// folder where pages are as long as it has none. So is a page that would be a
// guide where it goes.
func TestAGuideThatComesBeforeAFoldersMoveIsAskedOf(t *testing.T) {
	t.Parallel()
	pg, alice := carriedPages(t)
	if _, err := pg.CheckFolderMove(alice, "dev/plain", "dev/full", ""); err != nil {
		t.Fatalf("without a guide: %v", err)
	}
	dana := access.AsUser("dana") // the main space's owner
	dana.ByToken = true
	text := "# New\n"
	for _, c := range []struct {
		who            access.Asker
		page, from, to string
	}{{alice, "dev/plain/AGENTS", "dev/plain", "dev/full"}, {dana, "main/h/wiki-guide", "main/h", "main"}} {
		accesstest.ByHand(t, pg.Access, c.page+".md", &text)
		pg.WithPagesLocked(func(ph shared.PagesHeld) {
			_, _, err := pg.moveFolder(ph, c.who, c.from, c.to, "Move", "", nil, pg.movedAcross(true, c.from, c.to))
			if !refusedAs(err, refusal.RefusedReadOnly) {
				t.Errorf("%s moved with the guide: %v", c.from, err)
			}
		})
		if accesstest.PageIfThere(t, pg.Access, c.page) == "" {
			t.Errorf("%s was moved", c.page)
		}
	}
	if accesstest.PageIfThere(t, pg.Access, "dev/plain/z") == "" {
		t.Error("a page was moved")
	}
}

// A folder that can't be looked into isn't taken for one where nothing is.
func TestAGuideGoesToNoFolderThatCantBeRead(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "a link in a folder's place")
	pg, alice := carriedPages(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(pg.Cfg.Data, "dev", "link")); err != nil {
		t.Fatal(err)
	}
	if carried, err := pg.guideCarried(alice, "dev/a", "dev/a/AGENTS", "dev/link/AGENTS"); err == nil || carried {
		t.Errorf("carried to a link: %v, %v", carried, err)
	}
}

// An assistant that moved a page is told of the links left in a guide only
// of one its user sees: of one in a space they aren't in, which links there
// too, nothing, so that they don't learn of it.
func TestAnAssistantIsToldOnlyOfGuidesItSees(t *testing.T) {
	t.Parallel()
	pg, alice := carriedPages(t)
	accesstest.WriteSpace(t, pg.Access, "hidden", "members = erin:owns\n")
	link, plan := "See [[/main/f/x]].\n", UploadPlan{}
	moves := map[string]string{"main/f/x": "main/f/x2"}
	old, moved := filepath.Join(pg.Cfg.Data, "main", "f", "x.md"), filepath.Join(pg.Cfg.Data, "main", "f", "x2.md")
	for _, c := range []struct {
		guide string
		told  bool
	}{{"hidden/AGENTS", false}, {"dev/sub/AGENTS", true}} {
		accesstest.ByHand(t, pg.Access, c.guide+".md", &link)
		into := pg.linksInto(alice, moves)
		if pages, _ := pg.PartPages(into); !slices.ContainsFunc(pages, func(p pagefiles.PageFile) bool { return p.Slug == c.guide }) {
			t.Fatalf("the links of %s aren't looked at", c.guide)
		}
		_, renamed, err := pg.movedFiles(alice, [][2]string{{old, moved}}, moves, map[string]string{"main/f/x2": moved}, into, pg.placesOf("main/f/x2"), plan)
		if err != nil {
			t.Fatal(err)
		}
		_, _, appended := pg.referenceWrites(alice, into, "main/f/x", "main/f/x2", "", nil)
		for door, errs := range map[string][]error{"a rename": renamed, "an append": appended} {
			if note, _ := Partly(pg.linkErrors(alice, errs)); strings.Contains(note, "no assistant changes the guide") != c.told || !c.told && note != "" {
				t.Errorf("%s, a link in %s: told %q", door, c.guide, note)
			}
		}
	}
}

// The guides of a space are proposed and confirmed as the wiki's is, by its
// owners: an admin who isn't one, and a member, are shown none and confirm
// none; nothing is confirmed while the space is archived or closed, and all
// of it waits still once it is open again; nor for a proposer who owns it no
// more. The commit names no space by its title.
func TestASpacesGuideIsProposedToItsOwners(t *testing.T) {
	t.Parallel()
	pg, alice := carriedPages(t)
	const list = "title = The devs\nmembers = alice:owns, erin:owns, bob:writes\n"
	accesstest.WriteSpace(t, pg.Access, "dev", list)
	waits := func(who string) (ids []string) {
		t.Helper()
		list, unread, err := pg.WaitingGuides(access.AsUser(who))
		if err != nil || len(unread) > 0 {
			t.Fatal(unread, err)
		}
		for _, w := range list {
			ids = append(ids, w.ID)
		}
		return ids
	}
	for _, slug := range []string{"dev/AGENTS", "dev/a/AGENTS"} { // one there is none of, and one there is
		if _, _, err := propose(t, pg, alice, slug, "Say A", "# A\n", true); err != nil {
			t.Fatalf("proposing %s: %v", slug, err)
		}
	}
	ids := waits("erin")
	if len(ids) != 2 || !slices.Equal(ids, waits("alice")) {
		t.Fatalf("waiting for the owners: %v, %v", ids, waits("alice"))
	}
	refused := func(when, who string) {
		t.Helper()
		if got := waits(who); len(got) > 0 {
			t.Errorf("%s: %s is shown %v", when, who, got)
		}
		if _, err := confirmGuide(pg, access.AsUser(who), ids[0]); !refusedAs(err, refusal.RefusedNotFound) {
			t.Errorf("%s: %s confirms: %v", when, who, err)
		}
		if err := dismissGuide(pg, access.AsUser(who), "alice", "dev/AGENTS", ids[0]); !refusedAs(err, refusal.RefusedNotFound) {
			t.Errorf("%s: %s dismisses: %v", when, who, err)
		}
	}
	refused("an admin outside it", "dana")
	refused("a member", "bob")
	for _, state := range []string{"archived", "ended"} {
		accesstest.WriteSpace(t, pg.Access, "dev", list+state+" = yes\n")
		refused(state, "erin")
		if _, _, err := propose(t, pg, alice, "dev/AGENTS", "", "# B\n", true); err == nil {
			t.Errorf("%s: proposed", state)
		}
	}
	accesstest.WriteSpace(t, pg.Access, "dev", "members = erin:owns, alice:writes\n")
	if _, err := confirmGuide(pg, access.AsUser("erin"), ids[0]); !refusedAs(err, refusal.RefusedConflict) {
		t.Errorf("of who owns it no more: %v", err)
	}
	accesstest.WriteSpace(t, pg.Access, "dev", list)
	for i, slug := range []string{"dev/a/AGENTS", "dev/AGENTS"} {
		if _, err := confirmGuide(pg, access.AsUser("erin"), ids[i]); err != nil {
			t.Fatalf("confirmed: %v", err)
		}
		if got, err := pg.ReadPage(context.Background(), slug); err != nil || got != "# A\n" {
			t.Errorf("%s reads %q, %v", slug, got, err)
		}
		log, err := pg.GitLog(pg.PagePathKey(slug), 1)
		if err != nil || len(log) != 1 || log[0].Author != "erin" || !strings.HasSuffix(log[0].Msg, slug+" as the assistant of alice proposed: Say A") {
			t.Errorf("its commit: %+v, %v", log, err)
		}
	}
}
