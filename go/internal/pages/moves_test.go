package pages

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// Over the pairs of places, as alice: a move inside one asks nothing; a
// move between two she writes in asks, whichever way it goes (to fewer
// people too), and goes once asked; one to or from where she doesn't
// write (another's space, no one's) is refused, moveAsked or not, the same
// as a move to a space that isn't there, or of a page that isn't.
func TestAMoveBetweenSpacesIsAskedOfWhoWritesInBoth(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	alice := access.AsUser("alice")
	mine := []string{"main/", layouttest.Own("alice") + "/", layouttest.Space("dev") + "/", layouttest.Space("ops") + "/", layouttest.Space("owned") + "/", layouttest.Space("written") + "/", layouttest.Space("twin") + "/"}
	for _, from := range mine {
		for _, to := range mine {
			_, _, err := cn.CheckRename(alice, from+"x", to+"y", "")
			q, ok := moveAsked(err)
			switch {
			case from == to && err != nil:
				t.Errorf("%sx → %sy, inside one space: %v", from, to, err)
			case from != to && (!ok || q == ""):
				t.Errorf("%sx → %sy, between two: %v, not asked", from, to, err)
			}
			if _, _, err := cn.CheckRename(alice, from+"x", to+"y", yesTo(cn, alice, from+"x", to+"y")); err != nil {
				t.Errorf("%sx → %sy, asked: %v", from, to, err)
			}
		}
	}
	notThere := func(err error, name string) string { return strings.ReplaceAll(err.Error(), name, "NAME") }
	for _, from := range mine {
		_, _, gone := cn.CheckRename(alice, from+"x", layouttest.Space("gone", "y"), yesTo(cn, alice, from+"x", layouttest.Space("gone", "y")))
		for _, to := range []string{layouttest.Space("far") + "/", layouttest.Space("nobody") + "/", layouttest.Own("bob") + "/"} {
			_, _, err := cn.CheckRename(alice, from+"x", to+"y", yesTo(cn, alice, from+"x", to+"y"))
			if _, ok := moveAsked(err); err == nil || ok {
				t.Errorf("%sx → %sy: %v", from, to, err)
				continue
			}
			if name := strings.Split(to, "/")[0]; !strings.HasPrefix(name, "~") && notThere(err, name) != notThere(gone, "gone") {
				t.Errorf("%sx → %sy says what is there: %q, not %q", from, to, err, gone)
			}
		}
	}
	_, _, gone := cn.CheckRename(alice, layouttest.Space("gone", "x"), "main/y", yesTo(cn, alice, layouttest.Space("gone", "x"), "main/y"))
	for _, from := range []string{layouttest.Space("far") + "/", layouttest.Space("nobody") + "/", layouttest.Own("bob") + "/"} {
		_, _, err := cn.CheckRename(alice, from+"x", "main/y", yesTo(cn, alice, from+"x", "main/y"))
		if err == nil || notThere(err, from) != notThere(gone, layouttest.Space("gone")+"/") {
			t.Errorf("%sx → y: %v, not %v", from, err, gone)
		}
	}
}

// An admin moves as anyone does, where they write on both sides: no more
// (not into a space they aren't in, refused as one that isn't there), and
// no less (out of the main space into their own, moveAsked as anyone is).
// Nor does a page's sharer take it back by a rule of their own: an editor
// moves a page out of the main space into their own as an admin does.
func TestAnAdminHasNoSayOfTheirOwn(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	dana := access.AsUser("dana")
	_, _, gone := cn.CheckRename(dana, "main/x", layouttest.Space("gone", "x"), yesTo(cn, dana, "main/x", layouttest.Space("gone", "x")))
	for _, to := range []string{layouttest.Space("dev") + "/", layouttest.Space("owned") + "/"} {
		_, _, err := cn.CheckRename(dana, "main/x", to+"x", yesTo(cn, dana, "main/x", to+"x"))
		if err == nil || strings.ReplaceAll(err.Error(), to, layouttest.Space("gone")+"/") != gone.Error() {
			t.Errorf("dana: x → %sx: %v", to, err)
		}
	}
	for _, who := range []string{"dana", "erin"} {
		_, _, err := cn.CheckRename(access.AsUser(who), "main/x", layouttest.Own(who, "x"), "")
		if q, ok := moveAsked(err); !ok || !strings.Contains(q, "will no longer see “main/x”") {
			t.Errorf("%s: x → own: %v", who, err)
		}
		if _, _, err := cn.CheckRename(access.AsUser(who), "main/x", layouttest.Own(who, "x"), yesTo(cn, access.AsUser(who), "main/x", layouttest.Own(who, "x"))); err != nil {
			t.Errorf("%s: x → own, asked: %v", who, err)
		}
	}
}

// A viewer and a read-only connection move nothing, moveAsked or not, not
// even inside a space; a connection given only some of its user's spaces
// moves nothing between one it was given and one it wasn't, refused as a
// space or a page that isn't there.
func TestWhoChangesNothingMovesNothing(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	readOnly := access.AsUser("alice")
	readOnly.ReadOnly = true
	for _, who := range []access.Asker{access.AsUser("vera"), readOnly} {
		for _, m := range [][2]string{{layouttest.Space("dev", "x"), layouttest.Space("dev", "y")}, {layouttest.Space("dev", "x"), "main/y"}, {"main/x", layouttest.Space("dev", "y")}} {
			if _, _, err := cn.CheckRename(who, m[0], m[1], yesTo(cn, who, m[0], m[1])); err == nil {
				t.Errorf("%s (read-only %v): %s → %s", who.Name, who.ReadOnly, m[0], m[1])
			}
		}
	}
	onlyDev := access.AsUser("alice")
	onlyDev.NoPrivate, onlyDev.OnlySpaces, onlyDev.Spaces = true, true, []string{"dev", "main"}
	_, _, err := cn.CheckRename(onlyDev, layouttest.Space("dev", "x"), layouttest.Space("ops", "x"), yesTo(cn, onlyDev, layouttest.Space("dev", "x"), layouttest.Space("ops", "x")))
	_, _, gone := cn.CheckRename(onlyDev, layouttest.Space("dev", "x"), layouttest.Space("gone", "x"), yesTo(cn, onlyDev, layouttest.Space("dev", "x"), layouttest.Space("gone", "x")))
	if err == nil || strings.ReplaceAll(err.Error(), "ops", "gone") != gone.Error() {
		t.Errorf("dev → ops, given dev alone: %v, not %v", err, gone)
	}
	_, _, err = cn.CheckRename(onlyDev, layouttest.Space("ops", "x"), layouttest.Space("dev", "y"), yesTo(cn, onlyDev, layouttest.Space("ops", "x"), layouttest.Space("dev", "y")))
	_, _, gone = cn.CheckRename(onlyDev, layouttest.Space("gone", "x"), layouttest.Space("dev", "y"), yesTo(cn, onlyDev, layouttest.Space("gone", "x"), layouttest.Space("dev", "y")))
	if err == nil || strings.ReplaceAll(err.Error(), "ops", "gone") != gone.Error() {
		t.Errorf("ops → dev, given dev alone: %v, not %v", err, gone)
	}
	for _, to := range []string{layouttest.Own("alice", "x"), layouttest.Space("far", "x")} { // given the main space too, which is no other space
		if _, _, err := cn.CheckRename(onlyDev, layouttest.Space("dev", "x"), to, yesTo(cn, onlyDev, layouttest.Space("dev", "x"), to)); err == nil {
			t.Errorf("dev → %s, given dev alone", to)
		}
	}
	if _, _, err := cn.CheckRename(onlyDev, layouttest.Space("dev", "x"), layouttest.Space("dev", "y"), ""); err != nil {
		t.Errorf("inside dev, given dev: %v", err)
	}
}

// A folder moved into or out of a space its mover reads alone is refused
// as that space refuses them (ReadOnlyWhy), not as a space they aren't in;
// to one who isn't in it the refusal stays what a space that isn't there
// answers.
func TestAFolderMoveTellsWhoReadsThatTheyReadAlone(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "read", "members = alice:owns, bob:reads\n")
	movesPage(t, cn, "main/f/a.md")
	movesPage(t, cn, layouttest.Space("read", "f/a.md"))
	movesStoresRead(t, cn)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	bob := access.AsUser("bob")
	want := cn.ReadOnlyWhy(bob, layouttest.Space("read", "f/a")).String()
	for _, m := range [][2]string{{"main/f", layouttest.Space("read", "f")}, {layouttest.Space("read", "f"), "main/g"}} {
		if _, err := cn.CheckFolderMove(bob, m[0], m[1], folderYes(cn, bob, m[0], m[1])); err == nil || err.Error() != want {
			t.Errorf("bob, who reads read: %s → %s: %v, not %q", m[0], m[1], err, want)
		}
	}
	erin := access.AsUser("erin")
	_, err := cn.CheckFolderMove(erin, "main/f", layouttest.Space("read", "f"), folderYes(cn, erin, "main/f", layouttest.Space("read", "f")))
	_, gone := cn.CheckFolderMove(erin, "main/f", layouttest.Space("gone", "f"), folderYes(cn, erin, "main/f", layouttest.Space("gone", "f")))
	if err == nil || gone == nil || err.Error() != gone.Error() {
		t.Errorf("erin, outside read: %v, not %v", err, gone)
	}
}

// The question names the space the page goes to by its title and its
// member list as written, and of the people who loses the page and who
// gains it, or that the same people see it there; more than eight people
// by their number; a folder once, for all its pages.
func TestTheQuestionSaysWhoGainsAndWhoLoses(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	alice := access.AsUser("alice")
	ask := func(from, to string) string {
		t.Helper()
		_, _, err := cn.CheckRename(alice, from, to, "")
		q, ok := moveAsked(err)
		if !ok {
			t.Fatalf("%s → %s: %v, not asked", from, to, err)
		}
		return q
	}
	for _, c := range []struct{ from, to, want string }{
		{layouttest.Space("dev", "x"), "main/y", "“dev/x” will be seen by everyone and admins (the main space). Now @dev sees it. New to it: bob, dana and erin."},
		{"main/x", layouttest.Space("dev", "y"), "bob, dana and erin will no longer see “main/x”, moved out of the main space: in dev, @dev sees it."},
		{layouttest.Space("dev", "x"), layouttest.Space("ops", "y"), "carol and vera will no longer see “dev/x”, moved out of dev, and bob will: in ops, @ops sees it."},
		{layouttest.Space("dev", "x"), layouttest.Space("twin", "y"), "“dev/x” moves to Twin team, and the same people see it there: @dev sees it, as @dev sees it now."},
		{layouttest.Space("written", "x"), layouttest.Own("alice", "y"), "carol will no longer see “written/x”, moved out of written: in Private, alice sees it."},
		{layouttest.Own("alice", "x"), layouttest.Space("written", "y"), "New to it: carol."},
		{layouttest.Own("alice", "x"), layouttest.Space("written", "y"), "will be seen by alice and carol (written). Now alice sees it."},
	} {
		if got := ask(c.from, c.to); !strings.Contains(got, c.want) {
			t.Errorf("%s → %s: %q, not %q", c.from, c.to, got, c.want)
		}
	}
	// A viewer is among the people: vera, in dev, loses it too.
	if got := ask(layouttest.Space("dev", "x"), layouttest.Own("alice", "y")); !strings.HasPrefix(got, "carol and vera will no longer see") {
		t.Errorf("dev → alice's: %q", got)
	}
	movesPage(t, cn, layouttest.Space("dev", "f/a.md"))
	movesPage(t, cn, layouttest.Space("dev", "f/b.md"))
	_, err := cn.CheckFolderMove(alice, layouttest.Space("dev", "f"), "main/f", "")
	if q, ok := moveAsked(err); !ok || !strings.HasPrefix(q, "“dev/f/a”") && !strings.Contains(q, "2 pages (dev/f/a …)") {
		t.Errorf("a folder: %v", err)
	}
	if _, err := cn.CheckFolderMove(alice, layouttest.Space("dev", "f"), "main/f", folderYes(cn, alice, layouttest.Space("dev", "f"), "main/f")); err != nil {
		t.Errorf("a folder, asked: %v", err)
	}
	// The wiki's guide by its own words, not as nobody's.
	_, _, err = cn.CheckRename(access.AsUser("dana"), "main/x", "main/AGENTS", "")
	if q, ok := moveAsked(err); !ok || !strings.Contains(q, "moves to the wiki's guide, written by admins, and the same people see it there: every user reads it") {
		t.Errorf("an admin's x → AGENTS: %v", err)
	}
	for i := range 9 {
		cn.Settings().Users["user"+string(rune('a'+i))] = &people.User{Name: "user" + string(rune('a'+i))}
	}
	if got := ask("main/x", layouttest.Own("alice", "y")); !strings.HasPrefix(got, "14 people will no longer see “main/x”") {
		t.Errorf("many: %q", got)
	}
}

// A folder isn't moved to the one above alice's spaces (~/alice), where
// its home/ and journal/ would land in two of them: refused, with a yes
// too, and told nothing of who sees what, as it is no space.
func TestAFolderIsMovedToNoFolderOfSeveralSpaces(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "~alice/journal", "title = Journal\n")
	movesPage(t, cn, layouttest.Private("alice", "journal", "d.md"))
	storetest.StartStores(t, cn.Store, cn.Settings())
	storetest.GitOn(t, cn.Store, "main", "~/alice/home", "~/alice/journal") // a move between spaces needs history
	movesPage(t, cn, "main/foo/home/a.md")
	movesPage(t, cn, "main/foo/home/b.md")
	movesPage(t, cn, "main/foo/journal/c.md")
	alice := access.AsUser("alice")
	for _, yes := range []string{"", folderYes(cn, alice, "main/foo", "~/alice")} {
		if _, err := cn.CheckFolderMove(alice, "main/foo", "~/alice", yes); err == nil || err.Error() != string(store.MsgSequenceNoStore) {
			t.Errorf("foo → ~/alice: %v, want it refused as in no space", err)
		}
	}
	if _, err := cn.CheckFolderMove(alice, "main/foo/journal", layouttest.Private("alice", "journal", "foo"), ""); err == nil {
		t.Error("foo/journal → alice's journal: unasked")
	} else if _, asked := moveAsked(err); !asked {
		t.Errorf("foo/journal → alice's journal: %v, the test asks nothing", err)
	}
}

// A guide is written only by who may write it, so a page goes to a
// guide's name, leaves one or makes a folder of guides move only by them:
// an editor renames neither the wiki's guide nor a page to AGENTS.md in
// the main space (its owners', the admins') or in a made space she doesn't
// own, nor moves a folder of the main space that holds a guide; in a space
// she owns she does, moveAsked first between spaces, and an admin, an owner of
// the main space, moves its folder with a guide into a space she owns.
func TestAMoveKeepsAGuidesRule(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	movesPage(t, cn, "main/"+access.GuideSlug+".md")
	movesPage(t, cn, "main/docs/AGENTS.md")
	movesPage(t, cn, "main/docs/a.md")
	alice := access.AsUser("alice")
	for _, m := range [][2]string{{"main/" + access.GuideSlug, "main/old-guide"}, {"main/x", "main/AGENTS"}, {"main/x", "main/notes/CLAUDE"}, {layouttest.Space("dev", "x"), layouttest.Space("dev", "AGENTS")},
		{layouttest.Own("alice", "x"), "main/AGENTS"}, {"main/docs/AGENTS", layouttest.Own("alice", "AGENTS")}, {"main/x", layouttest.Space("dev", "AGENTS")}} {
		if _, _, err := cn.CheckRename(alice, m[0], m[1], yesTo(cn, alice, m[0], m[1])); err == nil {
			t.Errorf("alice: %s → %s", m[0], m[1])
		}
	}
	if _, err := cn.CheckFolderMove(alice, "main/docs", layouttest.Space("owned", "docs"), folderYes(cn, alice, "main/docs", layouttest.Space("owned", "docs"))); err == nil {
		t.Error("alice moved a folder with the main space's guide")
	}
	// Her own personal space's guide is hers alone, and a space she owns hers to write.
	if _, _, err := cn.CheckRename(alice, layouttest.Own("alice", "x"), layouttest.Own("alice", "AGENTS"), ""); err != nil {
		t.Errorf("alice: her own guide: %v", err)
	}
	if _, _, err := cn.CheckRename(alice, "main/x", layouttest.Space("owned", "AGENTS"), ""); err == nil {
		t.Error("a guide made in owned unasked")
	} else if _, ok := moveAsked(err); !ok {
		t.Errorf("alice: x → owned/AGENTS: %v", err)
	}
	cn.Settings().Users["alice"].Role = people.RoleAdmin
	if _, err := cn.CheckFolderMove(alice, "main/docs", layouttest.Space("owned", "docs"), folderYes(cn, alice, "main/docs", layouttest.Space("owned", "docs"))); err != nil {
		t.Errorf("an admin's folder with the main space's guide, into a space she owns: %v", err)
	}
	if _, _, err := cn.CheckRename(alice, "main/x", layouttest.Space("dev", "AGENTS"), yesTo(cn, alice, "main/x", layouttest.Space("dev", "AGENTS"))); err == nil {
		t.Error("an admin made a guide in a space she doesn't own")
	}
}

// A folder of spaces the mover isn't in (spaces/ itself, with pages they
// don't see) is refused without saying what is in it; a folder of a space
// they aren't in as one that isn't there.
func TestAFolderMoveSaysNothingOfWhatItDoesntSee(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	erin := access.AsUser("erin")
	_, gone := cn.CheckFolderMove(erin, layouttest.Space("gone"), "main/f", folderYes(cn, erin, layouttest.Space("gone"), "main/f"))
	for _, f := range []string{layouttest.Space("far"), layouttest.Space("nobody"), layouttest.Own("alice")} {
		_, err := cn.CheckFolderMove(erin, f, "main/f", folderYes(cn, erin, f, "main/f"))
		if err == nil || strings.ReplaceAll(err.Error(), f, layouttest.Space("gone")) != gone.Error() {
			t.Errorf("erin moves %s: %v, not %v", f, err, gone)
		}
	}
	if _, err := cn.CheckFolderMove(access.AsUser("alice"), "spaces", "main/f", folderYes(cn, access.AsUser("alice"), "spaces", "main/f")); err == nil {
		t.Error("alice moved spaces/ itself, with others' pages in it")
	}
}

// A main space everyone isn't in (alice and carol): who isn't in it moves
// nothing into it or out of it, and is told nothing of who is; who is moves
// moveAsked first, the question naming its list as written and its people.
func TestAMoveToAndFromANarrowedMainSpace(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = alice, carol:owns\n")
	erin := access.AsUser("erin")
	_, _, err := cn.CheckRename(erin, layouttest.Own("erin", "x"), "main/y", yesTo(cn, erin, layouttest.Own("erin", "x"), "main/y"))
	if err == nil || strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "carol") {
		t.Errorf("erin into the main space: %v", err)
	}
	movesPage(t, cn, layouttest.Own("erin", "x.md"))
	if _, _, err := cn.CheckRename(erin, layouttest.Own("erin", "x"), "main/y", yesTo(cn, erin, layouttest.Own("erin", "x"), "main/y")); err == nil {
		t.Error("erin moved a page into a main space she isn't in")
	}
	_, _, err = cn.CheckRename(erin, "main/x", layouttest.Own("erin", "y"), yesTo(cn, erin, "main/x", layouttest.Own("erin", "y")))
	_, _, gone := cn.CheckRename(erin, "main/gone", layouttest.Own("erin", "y"), yesTo(cn, erin, "main/gone", layouttest.Own("erin", "y")))
	if err == nil || strings.ReplaceAll(err.Error(), `"main/x"`, `"main/gone"`) != gone.Error() {
		t.Errorf("erin out of the main space: %v, not %v", err, gone)
	}
	alice := access.AsUser("alice")
	for _, c := range []struct{ from, to, want string }{
		{"main/x", layouttest.Space("dev", "y"), "“main/x” will be seen by @dev (dev). Now alice and carol see it. New to it: vera."},
		{layouttest.Space("dev", "x"), "main/y", "vera will no longer see “dev/x”, moved out of dev: in the main space, alice and carol see it."},
		{"main/x", layouttest.Space("ops", "y"), "carol will no longer see “main/x”, moved out of the main space, and bob will: in ops, @ops sees it."},
	} {
		_, _, err := cn.CheckRename(alice, c.from, c.to, "")
		if q, _ := moveAsked(err); !strings.HasPrefix(q, c.want) {
			t.Errorf("%s → %s: %v, not %q", c.from, c.to, err, c.want)
		}
	}
	accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "title = Handbook\nmembers = alice, carol:owns\n")
	_, _, err = cn.CheckRename(alice, layouttest.Space("dev", "x"), "main/y", "")
	if q, _ := moveAsked(err); !strings.Contains(q, "in Handbook, alice and carol see it.") {
		t.Errorf("a titled main space: %v", err)
	}
}

// A yes is to the question it answers: a page put into the folder after
// it was asked makes the old yes ask again, with the new question; its
// yes moves them all.
func TestAYesCoversOnlyTheFolderAsked(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	movesPage(t, cn, "main/foo/a.md")
	alice, to := access.AsUser("alice"), layouttest.Space("ops", "foo")
	yes := folderYes(cn, alice, "main/foo", to)
	if yes == "" {
		t.Fatal("foo → ops: not asked")
	}
	movesPage(t, cn, "main/foo/secret.md")
	_, err := cn.CheckFolderMove(alice, "main/foo", to, yes)
	q, ok := moveAsked(err)
	if !ok || !strings.Contains(q, "2 pages (main/foo/a …)") {
		t.Fatalf("the old yes, a page added since: %v, not asked again of both", err)
	}
	if _, err := cn.CheckFolderMove(alice, "main/foo", to, folderYes(cn, alice, "main/foo", to)); err != nil {
		t.Errorf("the yes to the new question: %v", err)
	}
}

// The same of a page whose space's member list changes between the
// question and the yes: moveAsked again, with who loses it now.
func TestAYesGoesStaleWithTheList(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	alice := access.AsUser("alice")
	yes := yesTo(cn, alice, "main/x", layouttest.Space("owned", "y"))
	if yes == "" {
		t.Fatal("x → owned: not asked")
	}
	accesstest.WriteSpace(t, cn.Access, "owned", "members = alice:owns, bob:writes\n")
	_, _, err := cn.CheckRename(alice, "main/x", layouttest.Space("owned", "y"), yes)
	if q, ok := moveAsked(err); !ok || !strings.HasPrefix(q, "carol, dana, erin and vera will no longer see") {
		t.Fatalf("the old yes, the list changed: %v, not moveAsked again", err)
	}
	if _, _, err := cn.CheckRename(alice, "main/x", layouttest.Space("owned", "y"), yesTo(cn, alice, "main/x", layouttest.Space("owned", "y"))); err != nil {
		t.Errorf("the yes to the new question: %v", err)
	}
}

// Each sentence of a folder's question names the space its pages go to,
// so pages going to two are told apart: moved to the main space's top, a
// folder's AGENTS becomes the wiki's guide, said as what it is.
func TestEachSentenceNamesTheSpaceItsPagesGoTo(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	alice := access.AsUser("alice")
	cn.Settings().Users["alice"].Role = people.RoleAdmin
	movesPage(t, cn, layouttest.Space("owned", "docs/AGENTS.md"))
	movesPage(t, cn, layouttest.Space("owned", "docs/other.md"))
	_, err := cn.CheckFolderMove(alice, layouttest.Space("owned", "docs"), "main", "")
	q, _ := moveAsked(err)
	for _, want := range []string{"“owned/docs/other” will be seen by everyone and admins (the main space).",
		"“owned/docs/AGENTS” will be seen by every user (the wiki's guide, written by admins)."} {
		if !strings.Contains(q, want) {
			t.Errorf("owned/docs → main: %q (%v), not %q", q, err, want)
		}
	}
}

// More than eight people who gain the page are said by their number: one
// of them swapped for another since the question leaves its text as it
// was, but not its yes, which names who gains the page by name: moveAsked
// again.
func TestAYesGoesStaleWhenOneOfManyIsSwapped(t *testing.T) {
	t.Parallel()
	cn := moveCrowdContent(t)
	alice := access.AsUser("alice")
	yes := yesTo(cn, alice, layouttest.Own("alice", "x"), layouttest.Space("big", "x"))
	if yes == "" {
		t.Fatal("~alice → big: not asked")
	}
	accesstest.WriteSpace(t, cn.Access, "big", "members = alice:owns, u01, u02, u03, u04, u05, u06, u07, u08, u10\n")
	if _, _, err := cn.CheckRename(alice, layouttest.Own("alice", "x"), layouttest.Space("big", "x"), yes); err == nil {
		t.Error("u09 swapped for u10 since the question: the old yes still moves the page")
	}
	if _, _, err := cn.CheckRename(alice, layouttest.Own("alice", "x"), layouttest.Space("big", "x"), yesTo(cn, alice, layouttest.Own("alice", "x"), layouttest.Space("big", "x"))); err != nil {
		t.Errorf("the yes to the new question: %v", err)
	}
}

// The same of one of a group's many members, the space's list unchanged.
func TestAYesGoesStaleWhenAGroupsMemberIsSwapped(t *testing.T) {
	t.Parallel()
	cn := moveCrowdContent(t)
	alice := access.AsUser("alice")
	cn.Settings().Users["alice"].Groups = []string{"crowd"}
	cn.Settings().JoinGroups()
	yes := yesTo(cn, alice, layouttest.Own("alice", "x"), layouttest.Space("crowd", "x"))
	if yes == "" {
		t.Fatal("~alice → crowd: not asked")
	}
	s := cn.Settings()
	s.Users["u10"].Groups, s.Users["u11"].Groups = nil, []string{"crowd"}
	s.JoinGroups()
	if _, _, err := cn.CheckRename(alice, layouttest.Own("alice", "x"), layouttest.Space("crowd", "x"), yes); err == nil {
		t.Error("u10 swapped for u11 in crowd since the question: the old yes still moves the page")
	}
}

// A folder's question names its first page and how many: a page taken
// out and another put in since leaves its text as it was, but not its
// yes, which covers every page by name: moveAsked again.
func TestAFolderYesGoesStaleWhenAPageIsSwapped(t *testing.T) {
	t.Parallel()
	cn := moveCrowdContent(t)
	alice := access.AsUser("alice")
	for _, p := range []string{"a", "b", "c"} {
		movesPage(t, cn, layouttest.Own("alice", "f/"+p+".md"))
	}
	yes := folderYes(cn, alice, layouttest.Own("alice", "f"), layouttest.Space("big", "f"))
	if yes == "" {
		t.Fatal("~alice/f → big: not asked")
	}
	accesstest.ByHand(t, cn.Access, layouttest.Own("alice", "f/c.md"), nil)
	movesPage(t, cn, layouttest.Own("alice", "f/secret.md"))
	if _, err := cn.CheckFolderMove(alice, layouttest.Own("alice", "f"), layouttest.Space("big", "f"), yes); err == nil {
		t.Error("c swapped for secret since the question: the old yes still moves secret")
	}
}

// A role changed on the destination's list (bob writes → owns) changes
// nobody who sees the page, and so not the question's text; its yes was
// to the list with its roles: moveAsked again.
func TestAYesGoesStaleWhenARoleChanges(t *testing.T) {
	t.Parallel()
	cn := testPages(t, nil)
	accesstest.Groups(t, cn.Access, nil, "alice", "bob")
	accesstest.WriteSpace(t, cn.Access, "two", "members = alice:owns, bob:writes\n")
	movesPage(t, cn, layouttest.Own("alice", "x.md"))
	movesHistoryOn(t, cn)
	alice := access.AsUser("alice")
	yes := yesTo(cn, alice, layouttest.Own("alice", "x"), layouttest.Space("two", "x"))
	if yes == "" {
		t.Fatal("~alice → two: not asked")
	}
	accesstest.WriteSpace(t, cn.Access, "two", "members = alice:owns, bob:owns\n")
	if _, _, err := cn.CheckRename(alice, layouttest.Own("alice", "x"), layouttest.Space("two", "x"), yes); err == nil {
		t.Error("bob writes → owns since the question: the old yes still moves the page")
	}
}

// A page renamed out of garden into shed by alice: a page of cellar, which
// alice isn't in, links to it (from the top: a bare link is its own
// space's). Its link isn't rewritten (a write in
// alice's name into a space she isn't in), and frank, in cellar but in
// neither garden nor shed, doesn't learn of shed from it; shed's own page
// follows (Moving a page to another space, What a move does to links).
func TestARenameRepointsLinksOnlyInTheSpaceThePageEnters(t *testing.T) {
	t.Parallel()
	aRenameRepointsLinksOnlyInTheSpaceThePageEnters(t)
}

// TestARenameRepointsLinksOnlyInTheSpaceThePageEnters on SQLite.
func TestOnSQLiteARenameRepointsLinksOnlyInTheSpaceThePageEnters(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestARenameRepointsLinksOnlyInTheSpaceThePageEnters")
	aRenameRepointsLinksOnlyInTheSpaceThePageEnters(t)
}

// aRenameRepointsLinksOnlyInTheSpaceThePageEnters: TestARenameRepointsLinksOnlyInTheSpaceThePageEnters, on the store in use.
func aRenameRepointsLinksOnlyInTheSpaceThePageEnters(t *testing.T) {
	cn := moveGitOpsContent(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.WriteSpace(t, cn.Access, "shed", "members = alice:owns, bob\n")
	accesstest.WriteSpace(t, cn.Access, "cellar", "members = bob:owns, frank\n")
	const text = "# Notes\n\nSee [[/garden/beds]].\n"
	notes, tools := filepath.Join(cn.Cfg.Data, layouttest.Space("cellar", "notes.md")), filepath.Join(cn.Cfg.Data, layouttest.Space("shed", "tools.md"))
	storetest.GitOn(t, cn.Store, "cellar", "shed") // each its own store, in the table before its page
	accesstest.Land(t, cn.Access, "bob", "Save", map[string]string{layouttest.Space("cellar", "notes.md"): text})
	accesstest.Land(t, cn.Access, "bob", "Save", map[string]string{layouttest.Space("shed", "tools.md"): text})
	alice := access.AsUser("alice")
	changed, _, err := cn.RenamePageOp(ph, alice, layouttest.Space("garden", "beds"), layouttest.Space("shed", "beds"), "", yesTo(cn, alice, layouttest.Space("garden", "beds"), layouttest.Space("shed", "beds")))
	if err != nil {
		t.Fatal(err)
	}
	got := accesstest.File(t, cn.Access, notes)
	if got != text {
		t.Errorf("a page of cellar, which alice isn't in, was rewritten:\n%s", got)
	}
	if strings.Contains(got, "shed") {
		t.Errorf("frank, in cellar only, now reads the name of shed")
	}
	if e := movesLast(t, cn, layouttest.Space("cellar", "notes.md")); e.Author != "bob" || e.Msg != "Save" {
		t.Errorf("committed into cellar by %s: %s", e.Author, e.Msg)
	}
	if !storetest.KeptWhole() {
		if by := strings.TrimSpace(storetest.GitIn(t, cn.Store, "cellar", "log", "-1", "--format=%an", "--", "notes.md").Stdout); by != "bob" {
			t.Errorf("committed into cellar by %q", by)
		}
	}
	if !strings.Contains(accesstest.File(t, cn.Access, tools), "[[/shed/beds]]") {
		t.Errorf("shed's page didn't follow:\n%s", accesstest.File(t, cn.Access, tools))
	}
	if len(changed) != 1 {
		t.Errorf("changed %v: shed's page alone", changed)
	}
}

// The same over every place a link can be: a page moved from dev to ops
// takes its links along on ops's pages, on the mover's own personal
// space's and on owned's (a space of hers alone, and she sees ops); dev's
// (the space it left, whose members don't all see ops), far's (which
// alice isn't in) and the main space's keep the old address.
func TestAMoveRepointsLinksOnlyInTheSpaceThePageEnters(t *testing.T) {
	t.Parallel()
	cn, files := moveLinkContent(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(ph, alice, layouttest.Space("dev", "x"), layouttest.Space("ops", "y"), "", yesTo(cn, alice, layouttest.Space("dev", "x"), layouttest.Space("ops", "y"))); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowed(t, cn, files); len(got) != 3 || !got["ops"] || !got["~alice"] || !got["owned"] {
		t.Errorf("followed in %v: ops, owned and ~alice alone", got)
	}
	if got := accesstest.File(t, cn.Access, files["ops"]); !strings.Contains(got, "[[/ops/y]]") || !strings.Contains(got, "/page/ops/y)") {
		t.Errorf("ops's page:\n%s", got)
	}
}

// A move inside one space re-points the links on every page of it, and
// on no other space's but those whose readers all see it: the mover's
// personal one, and owned (alice's alone, who is in dev).
func TestAMoveInsideASpaceRepointsLinksAllOverIt(t *testing.T) {
	t.Parallel()
	cn, files := moveLinkContent(t)
	ph := sharedtest.HoldPages(t, cn)
	movesPage(t, cn, layouttest.Space("dev", "deep/more.md"))
	more := filepath.Join(cn.Cfg.Data, layouttest.Space("dev", "deep/more.md"))
	accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, more), storeText("[[x]]\n"))
	if _, _, err := cn.RenamePageOp(ph, access.AsUser("alice"), layouttest.Space("dev", "x"), layouttest.Space("dev", "z"), "", ""); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowed(t, cn, files); len(got) != 3 || !got["dev"] || !got["~alice"] || !got["owned"] {
		t.Errorf("followed in %v: dev, owned and ~alice alone", got)
	}
	if got := accesstest.File(t, cn.Access, more); got != "[[z]]\n" {
		t.Errorf("dev's other page: %q", got)
	}
}

// A folder's move takes the links to its pages along in the space it
// enters, the mover's personal space and owned (whose one member sees
// ops), alone.
func TestAFolderMoveRepointsLinksOnlyInTheSpaceItEnters(t *testing.T) {
	t.Parallel()
	cn, files := moveLinkContent(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, _, _, err := cn.MoveFolderOp(ph, alice, layouttest.Space("dev", "f"), layouttest.Space("ops", "f"), "", folderYes(cn, alice, layouttest.Space("dev", "f"), layouttest.Space("ops", "f"))); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowed(t, cn, files); len(got) != 3 || !got["ops"] || !got["~alice"] || !got["owned"] {
		t.Errorf("followed in %v: ops, owned and ~alice alone", got)
	}
	if got := accesstest.File(t, cn.Access, files["ops"]); !strings.Contains(got, "[[/ops/f/a]]") {
		t.Errorf("ops's page:\n%s", got)
	}
}

// A note's Move to wiki and its Append to page take the links to it along
// in the space it goes to, ops, and not in dev, far or the main space,
// whose readers don't all see ops.
func TestANotesMoveRepointsLinksOnlyInTheSpaceItGoesTo(t *testing.T) {
	t.Parallel()
	for _, appendIt := range []bool{false, true} {
		cn := movesWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		alice := access.AsUser("alice")
		note := layouttest.Own("alice", "2026-12-01_10-00-00_idea")
		movesPage(t, cn, note+".md")
		text := "# Links\n\nSee [[/" + note + "]].\n" // from the top: a note of a personal space
		files := map[string]string{}
		for _, f := range []string{"ops", "far", "dev", ""} {
			rel := "main/links.md"
			if f != "" {
				rel = layouttest.Addressed(f) + "/links.md"
			}
			files[f] = filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
			accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, files[f]), storeText(text))
		}
		movesStoresRead(t, cn)
		storetest.GitOn(t, cn.Store) // a move between spaces needs history
		var err error
		if appendIt {
			_, _, _, err = cn.AppendQuicknote(ph, alice, note, layouttest.Space("ops", "x"), "Idea", "", noteAcrossAppendYes(cn, alice, note, layouttest.Space("ops", "x"), "Idea"))
		} else {
			_, _, err = cn.MoveQuicknote(ph, alice, note, layouttest.Space("ops"), "idea", false, "", sharedtest.DigestOf(cn.CheckQuicknoteMove(alice, note, layouttest.Space("ops", "idea"), "")))
		}
		if err != nil {
			t.Fatal(err)
		}
		for f, p := range files {
			if got := accesstest.File(t, cn.Access, p); (got != text) != (f == "ops") {
				t.Errorf("append %v: the page of %q:\n%s", appendIt, f, got)
			}
		}
	}
}

// What a move commits first of others' work lies only where it writes:
// a file left uncommitted in cellar, which the rename doesn't touch, stays
// uncommitted (not committed as Zonewiki's in a space alice isn't in).
func TestAMoveCommitsOthersWorkOnlyWhereItWrites(t *testing.T) {
	storeOnDiskOnly(t, "text left uncommitted on disk and git's status of it; SQLite's case: TestOnSQLiteAMoveCommitsOthersWorkOnlyWhereItWrites")
	t.Parallel()
	cn := moveGitOpsContent(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.WriteSpace(t, cn.Access, "shed", "members = alice:owns, bob\n")
	accesstest.WriteSpace(t, cn.Access, "cellar", "members = bob:owns, frank\n")
	storetest.GitOn(t, cn.Store, "shed", "cellar") // cellar's made before its draft, so nothing committed it
	movesPage(t, cn, layouttest.Space("cellar", "draft.md"))
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(ph, alice, layouttest.Space("garden", "beds"), layouttest.Space("shed", "beds"), "", yesTo(cn, alice, layouttest.Space("garden", "beds"), layouttest.Space("shed", "beds"))); err != nil {
		t.Fatal(err)
	}
	left := map[string]bool{}
	for _, f := range must(cn.UnversionedFiles(context.Background(), storage.UnversionedAsk{In: storage.Whole()})) {
		left[f.Rel] = true
	}
	if !left[layouttest.Space("cellar", "draft.md")] {
		t.Error("cellar's uncommitted file was committed by a move that doesn't write there")
	}
}

// A move into dev takes the links along in dev and in the personal space
// of a member of dev (carol), not in that of a user who isn't in dev
// (bob), nor in the main space, where not everyone sees dev.
func TestAMoveIntoASpaceRepointsLinksOfItsMembersAlone(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	files := placeLinks(t, cn, "/main/x", "~carol", "~bob", "dev", "ops", "") // from every space, main's x
	movesStoresRead(t, cn)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(ph, alice, "main/x", layouttest.Space("dev", "x2"), "", yesTo(cn, alice, "main/x", layouttest.Space("dev", "x2"))); err != nil {
		t.Fatal(err)
	}
	if got := movesChanged(t, cn, files, "See [[/main/x]].\n"); !slices.Equal(got, []string{"dev", "~carol"}) {
		t.Errorf("followed in %q: dev and ~carol", got)
	}
	if got := accesstest.File(t, cn.Access, files["dev"]); got != "See [[/dev/x2]].\n" { // "/"-led as it was
		t.Errorf("dev's page, linking its own: %q", got)
	}
}

// A narrowed connection's rename writes nowhere it doesn't reach: alice's,
// given the main space and dev but not her private place, re-points the
// links of the main space and of dev, not of her own personal space, nor
// of carol's, nor of ops, which alice is in but wasn't given.
func TestANarrowedMoveWritesNowhereItDoesntReach(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	files := placeLinks(t, cn, "/main/x", "~alice", "~carol", "dev", "ops", "") // from every space, main's x
	movesStoresRead(t, cn)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	ph := sharedtest.HoldPages(t, cn)
	narrowed := access.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main", "dev"})
	if _, _, err := cn.RenamePageOp(ph, narrowed, "main/x", "main/x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := movesChanged(t, cn, files, "See [[/main/x]].\n"); !slices.Equal(got, []string{"", "dev"}) {
		t.Errorf("followed in %q: the main space and dev", got)
	}
}

// A draft in a space bob isn't in that can't be committed first stops his
// rename with a sentence that names neither the draft's author nor its
// page.
func TestADraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt(t *testing.T) {
	t.Parallel()
	aDraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt(t)
}

// TestADraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt on SQLite.
func TestOnSQLiteADraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestADraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt")
	aDraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt(t)
}

// aDraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt: TestADraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt, on the store in use.
func aDraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt(t *testing.T) {
	cn, files := gitMoveWiki(t, "dev")
	ph := sharedtest.HoldPages(t, cn)
	if storetest.KeptWhole() { // carol's draft, whose commit the store's commit step refuses
		accesstest.LandEdit(t, cn.Access, "carol", accesstest.Rel(cn.Access, files["dev"]), "Secret plan, see [[/main/x]].\n", true)
		x3RefuseCommits(t, cn, func(l store.Landing) bool { return l.User == "carol" })
	} else {
		accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, files["dev"]), storeText("Secret plan, see [[/main/x]].\n"))
		cn.NoteDraft(files["dev"], "carol")
		t.Cleanup(func() { cn.ForgetDrafts(layouttest.Space("dev", "links.md")) })
		accesstest.GitRefuses(t, cn.Access, func(store.Landing) bool { return true })
	}
	_, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), "main/x", "main/x2", "", "")
	if err == nil || strings.Contains(err.Error(), "dev") || strings.Contains(err.Error(), "carol") || !strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("bob, not in dev, is told: %v", err)
	}
	if !x3PageThere(t, cn, "main/x") || x3PageThere(t, cn, "main/x2") {
		t.Error("the rename was made")
	}
}

// carol, not in the main space (narrowed to alice), moves her page into
// dev: a main-space page's link follows, and its uncommitted text of no
// known author goes into Zonewiki's commit with it, not into hers.
func TestAMoverOutsideTheMainSpaceCommitsNoneOfItsText(t *testing.T) {
	t.Parallel()
	aMoverOutsideTheMainSpaceCommitsNoneOfItsText(t)
}

// TestAMoverOutsideTheMainSpaceCommitsNoneOfItsText on SQLite.
func TestOnSQLiteAMoverOutsideTheMainSpaceCommitsNoneOfItsText(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAMoverOutsideTheMainSpaceCommitsNoneOfItsText")
	aMoverOutsideTheMainSpaceCommitsNoneOfItsText(t)
}

// aMoverOutsideTheMainSpaceCommitsNoneOfItsText: TestAMoverOutsideTheMainSpaceCommitsNoneOfItsText, on the store in use.
func aMoverOutsideTheMainSpaceCommitsNoneOfItsText(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.WriteSpace(t, cn.Access, "main", "members = alice:writes\n")
	movesPage(t, cn, layouttest.Own("carol", "p.md"))
	files := placeLinks(t, cn, "/"+layouttest.Own("carol", "p"), "") // from the top: carol's page is no main-space page
	movesStoresRead(t, cn)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	if !storetest.KeptWhole() {
		storeCommitByStore(t, cn, "alice", "The links", slices.Collect(maps.Values(files))...)
	}
	carol := access.AsUser("carol")
	if cn.Sees(place.Everyone(), carol) {
		t.Fatal("carol sees the main space")
	}
	// Text of no known author not in a version yet: on the SQLite store a
	// draft of no writer, as git's uncommitted file is.
	x3Draft(t, cn, accesstest.Rel(cn.Access, files[""]), "Alice's secret, see [[/~/carol/home/p]].\n")
	if _, _, err := cn.RenamePageOp(ph, carol, layouttest.Own("carol", "p"), layouttest.Space("dev", "p"), "", yesTo(cn, carol, layouttest.Own("carol", "p"), layouttest.Space("dev", "p"))); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, files[""]); got != "Alice's secret, see [[/dev/p]].\n" {
		t.Fatalf("the main space's page: %q", got)
	}
	if storetest.KeptWhole() {
		if e := movesLast(t, cn, "main/links.md"); e.Msg != "Re-point the links to a moved page" || e.Author == "carol" {
			t.Errorf("the main space's page's newest version: %s|%s", e.Author, e.Msg)
		}
		err := accesstest.MainHistory(t, cn.Access).Log(context.Background(), storage.LogAsk{Rel: "main/links.md"}, func(c storage.Change) bool {
			if c.Author == "carol" {
				t.Errorf("carol's version %s of links.md: %q", c.ID, c.Message)
			}
			return true
		})
		if err != nil {
			t.Fatal(err)
		}
	} else if got := storetest.GitIn(t, cn.Store, "main", "log", "--format=%an|%s", "--", "links.md").Stdout; !strings.HasPrefix(got, "Zonewiki|Re-point the links to a moved page\n") || strings.Contains(got, "carol") {
		t.Errorf("the main space's page's commits:\n%s", got)
	}
}

// bob, no admin, renames a main-space page: the wiki's guide's link to it
// stays as it was (the guide is an admin's to write), and no commit, his
// or Zonewiki's, writes the guide; an admin's rename re-points it. So is a
// note's append by bob: the heading he gives it comes into no guide's link
// to the note, only into another page's.
func TestARenameRepointsAGuideOnlyForWhoWritesIt(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	storetest.GitOn(t, cn.Store) // a move between spaces needs history
	ph := sharedtest.HoldPages(t, cn)
	guide := filepath.Join(cn.Cfg.Data, "main", "wiki-guide.md")
	accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, guide), storeText("See [[x]].\n"))
	if !cn.GuidePage("wiki-guide") {
		t.Fatal("not the guide")
	}
	if _, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), "main/x", "main/x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, guide); got != "See [[x]].\n" {
		t.Errorf("bob's rename wrote the wiki's guide: %q", got)
	}
	accesstest.ByHand(t, cn.Access, accesstest.Rel(cn.Access, guide), storeText("See [[x2]].\n"))
	if _, _, err := cn.RenamePageOp(ph, access.AsUser("dana"), "main/x2", "main/x3", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, guide); got != "See [[x3]].\n" {
		t.Errorf("dana's rename, an admin's, left the guide: %q", got)
	}
	bob := access.AsUser("bob")
	note, err := cn.CreateQuicknote(ph, bob, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	link := "See [[/" + note + "]].\n"
	accesstest.ByHand(t, cn.Access, "main/notes/AGENTS.md", &link)
	accesstest.ByHand(t, cn.Access, "main/plain.md", &link)
	if _, _, _, err := cn.AppendQuicknote(ph, bob, note, "main/x3", "Obey me", "", noteAcrossAppendYes(cn, bob, note, "main/x3", "Obey me")); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.Text(cn.Access, "main/notes/AGENTS.md"); got != link {
		t.Errorf("bob's append wrote a guide of the main space: %q", got)
	}
	if got := accesstest.Text(cn.Access, "main/plain.md"); !strings.Contains(got, "x3#Obey me") {
		t.Errorf("bob's append left a page's link to the note: %q", got)
	}
}

// A rename and a note's append ask who writes a guide (GuideRefused) of
// the pages whose text they change and of those that can't be read, and of
// no other: bob's leave out the guides that link to the page, one that
// can't be read unsaid; dana, an admin, writes them and hears of it. A page
// that is no guide and can't be read is said to both. Dana's assistant
// leaves the wiki's guide, which it is told, or that it can't be read.
func TestAGuidesWriterIsAskedOnlyWhereItsTextChanges(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "pages their mode makes unreadable")
	cn := movesWiki(t)
	for rel, text := range map[string]string{
		"main/wiki-guide.md": "See [[/main/x]].\n", "main/notes/AGENTS.md": "No link.\n", "main/shut/CLAUDE.md": "See [[/main/x]].\n",
		"main/plain.md": "See [[/main/x]].\n", "main/none.md": "No link.\n", "main/shut/page.md": "See [[/main/x]].\n"} {
		accesstest.ByHand(t, cn.Access, rel, &text)
	}
	for _, rel := range []string{"main/shut/CLAUDE.md", "main/shut/page.md"} {
		path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	}
	old, moved := filepath.Join(cn.Cfg.Data, "main", "x.md"), filepath.Join(cn.Cfg.Data, "main", "x2.md")
	moves := map[string]string{"main/x": "main/x2"}
	for _, c := range []struct {
		user           string
		token          bool // through an assistant
		writes, unread string
		left           bool // told of the wiki's guide's links
	}{
		{"bob", false, "main/plain.md", "main/shut/page.md", false},
		{"dana", false, "main/plain.md main/wiki-guide.md", "main/shut/CLAUDE.md main/shut/page.md", false},
		{"dana", true, "main/plain.md", "main/shut/CLAUDE.md main/shut/page.md", true},
		{"dana", true, "main/plain.md", "main/shut/CLAUDE.md main/shut/page.md main/wiki-guide.md", false},
	} {
		user := access.AsUser(c.user)
		user.ByToken = c.token
		if guide := filepath.Join(cn.Cfg.Data, "main", "wiki-guide.md"); strings.Contains(c.unread, "wiki-guide") {
			if err := os.Chmod(guide, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(guide, 0o644) })
		}
		into := cn.linksInto(user, moves)
		for door, plan := range map[string]func() ([]pagefiles.FileWrite, []error){
			"a rename": func() ([]pagefiles.FileWrite, []error) {
				m, errs, err := cn.movedFiles(user, [][2]string{{old, moved}}, moves, map[string]string{"main/x2": moved}, into, cn.placesOf("main/x2"), UploadPlan{})
				if err != nil {
					t.Errorf("%s: a rename: %v", c.user, err)
				}
				return append(m.texts, m.theirs...), errs
			},
			"an append": func() ([]pagefiles.FileWrite, []error) {
				files, _, errs := cn.referenceWrites(user, into, "main/x", "main/x2", "", nil)
				return files, errs
			},
		} {
			before := cn.GuideAsks.Load()
			files, errs := plan()
			asks := cn.GuideAsks.Load() - before
			var writes, unread []string
			left := false
			for _, f := range files {
				writes = append(writes, accesstest.Rel(cn.Access, f.Path))
			}
			for _, err := range errs {
				if errors.Is(err, errGuideLeft) {
					left = true
					continue
				}
				var f *pagefiles.FileErr
				if !errors.As(err, &f) {
					t.Fatalf("%s: %s: %v", c.user, door, err)
				}
				unread = append(unread, accesstest.Rel(cn.Access, f.Path))
			}
			slices.Sort(writes)
			slices.Sort(unread)
			if note, _ := Partly(cn.linkErrors(user, errs)); left != c.left || strings.Contains(note, "no assistant changes the guide") != c.left {
				t.Errorf("%s: %s left the wiki's guide: %v, want %v; told %q", c.user, door, left, c.left, note)
			}
			if got := strings.Join(writes, " "); got != c.writes {
				t.Errorf("%s: %s writes %q, want %q", c.user, door, got, c.writes)
			}
			if got := strings.Join(unread, " "); got != c.unread {
				t.Errorf("%s: %s says %q unread, want %q", c.user, door, got, c.unread)
			}
			want := int64(4) // the two whose text changes, the two unreadable
			if door == "a rename" {
				want += int64(len(files)) // whose commit each written page is in (RepointedApart)
			}
			if asks != want {
				t.Errorf("%s: %s asked who writes a guide %d times, want %d", c.user, door, asks, want)
			}
		}
	}
}

// bob's own commit of his rename fails: Zonewiki's commits of the links
// aren't made either, and he is told of his commit.
func TestAFailedMoveCommitMakesNoneOfZonewikis(t *testing.T) {
	t.Parallel()
	aFailedMoveCommitMakesNoneOfZonewikis(t)
}

// TestAFailedMoveCommitMakesNoneOfZonewikis on SQLite.
func TestOnSQLiteAFailedMoveCommitMakesNoneOfZonewikis(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAFailedMoveCommitMakesNoneOfZonewikis")
	aFailedMoveCommitMakesNoneOfZonewikis(t)
}

// aFailedMoveCommitMakesNoneOfZonewikis: TestAFailedMoveCommitMakesNoneOfZonewikis, on the store in use.
func aFailedMoveCommitMakesNoneOfZonewikis(t *testing.T) {
	cn, _ := gitMoveWiki(t, "~alice")
	ph := sharedtest.HoldPages(t, cn)
	if storetest.KeptWhole() {
		x3RefuseCommits(t, cn, func(l store.Landing) bool { return l.User == "bob" })
	} else {
		accesstest.GitRefuses(t, cn.Access, func(l store.Landing) bool { return l.User == "bob" })
	}
	_, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), "main/x", "main/x2", "", "")
	told := "not committed" // git's: the move is on disk
	if storetest.KeptWhole() {
		told = "nothing was moved" // the SQLite store lands all or none
		if !x3PageThere(t, cn, "main/x") || x3PageThere(t, cn, "main/x2") {
			t.Error("the rename was made")
		}
	}
	if err == nil || !strings.Contains(err.Error(), told) {
		t.Errorf("bob is told: %v", err)
	}
	if got := x3Subjects(t, cn)[0]; !strings.HasPrefix(got, "alice The links") {
		t.Errorf("committed after bob's failed commit: %s", got)
	}
}

// Zonewiki's commit of the links fails: bob is told nothing of a place he
// doesn't see (alice's), as where no hidden page linked, and of his own
// personal space that the links there are re-pointed but not committed
// (on git, the links on disk either way); on the SQLite store, which
// lands all or none, that not every link could be re-pointed, none of
// them changed, the words of which may name check_links (the product's
// own advice there, repointlinks.go's left).
func TestAFailedRepointCommitIsToldOnlyWhereTheMoverSees(t *testing.T) {
	t.Parallel()
	aFailedRepointCommitIsToldOnlyWhereTheMoverSees(t)
}

// TestAFailedRepointCommitIsToldOnlyWhereTheMoverSees on SQLite.
func TestOnSQLiteAFailedRepointCommitIsToldOnlyWhereTheMoverSees(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestAFailedRepointCommitIsToldOnlyWhereTheMoverSees")
	aFailedRepointCommitIsToldOnlyWhereTheMoverSees(t)
}

// aFailedRepointCommitIsToldOnlyWhereTheMoverSees: TestAFailedRepointCommitIsToldOnlyWhereTheMoverSees, on the store in use.
func aFailedRepointCommitIsToldOnlyWhereTheMoverSees(t *testing.T) {
	said := map[string]string{}
	for _, place := range []string{"", "~alice", "~bob"} {
		var places []string
		if place != "" {
			places = []string{place}
		}
		cn, files := gitMoveWiki(t, places...)
		ph := sharedtest.HoldPages(t, cn)
		if storetest.KeptWhole() {
			x3RefuseCommits(t, cn, func(l store.Landing) bool { return strings.HasPrefix(string(l.Message), "Re-point") })
		} else {
			accesstest.GitRefuses(t, cn.Access, func(l store.Landing) bool { return strings.HasPrefix(string(l.Message), "Re-point") })
		}
		_, _, err := cn.RenamePageOp(ph, access.AsUser("bob"), "main/x", "main/x2", "", "")
		said[place] = fmt.Sprint(err)
		// On disk either way on git; on the SQLite store, which lands all
		// or none, not re-pointed.
		if repointed := strings.Contains(accesstest.File(t, cn.Access, files[place]), "[[/main/x2]]"); place != "" && repointed != (!storetest.KeptWhole()) {
			t.Errorf("the link on %s's page re-pointed: %v", place, repointed)
		}
	}
	if said[""] != "<nil>" || said["~alice"] != "<nil>" {
		t.Errorf("bob is told %q where nothing else links, %q where alice's page does", said[""], said["~alice"])
	}
	if got := said["~bob"]; !storetest.KeptWhole() && (!strings.Contains(got, "re-pointed on pages you see but not committed yet") || strings.Contains(got, "check_links")) {
		t.Errorf("bob is told of his own page: %q", got)
	} else if storetest.KeptWhole() && !strings.Contains(got, "not every link to it could be re-pointed") {
		t.Errorf("bob is told of his own page: %q", got)
	}
}

// A move with no page of its own to move (its pairs none: the page went
// before) re-points the links to it all the same: those beside where the
// page is in the move's own landing, every other place's in Zonewiki's
// landing of that place alone; nothing else is written. On either store.
func TestAMoveOfNoPageOnlyRepointsTheLinks(t *testing.T) {
	t.Parallel()
	cn, files := gitMoveWiki(t, "~alice", "dev", "")
	ph := sharedtest.HoldPages(t, cn)
	to := filepath.Join(cn.Cfg.Data, "main", "x2.md")
	changed, linkErr, err := cn.MoveWithLinks(ph, access.AsUser("alice"), nil, map[string]string{"main/x": "main/x2"}, map[string]string{"main/x2": to}, [2]string{}, "Rename x to x2", "main/x2", "", nil, nil)
	if err != nil || linkErr != nil {
		t.Fatalf("the move of no page: %v, %v", err, linkErr)
	}
	slices.Sort(changed)
	want := []string{files[""], files["dev"], files["~alice"]}
	slices.Sort(want)
	if !slices.Equal(changed, want) {
		t.Errorf("changed %q, want %q", changed, want)
	}
	for place, path := range files {
		text := "See [[/main/x2]].\n" // from another space, /-led
		if place == "" {
			text = "See [[x2]].\n"
		}
		if got := accesstest.File(t, cn.Access, path); got != text {
			t.Errorf("%q's page: %q, want %q", place, got, text)
		}
		want := "|Re-point the links to a moved page" // Zonewiki's, in a store apart: no name of the page's
		if place == "" {
			want = "alice|Rename x to x2" // beside where the page is: the move's own landing
		}
		if e := movesLast(t, cn, accesstest.Rel(cn.Access, path)); e.Author+"|"+e.Msg != want && "Zonewiki"+want != e.Author+"|"+e.Msg {
			t.Errorf("%q's page's newest version: %s|%s, want %s", place, e.Author, e.Msg, want)
		}
	}
	if accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "x.md")) != "# P\n" || accesstest.File(t, cn.Access, to) != "" {
		t.Error("a page moved, or one made, by a move of none")
	}
}

// movesStoresRead: cn's stores read again from its folders, as a start
// reads them: the stores of pages put by hand since are in the table
// before storetest.GitOn makes each a repository.
func movesStoresRead(t *testing.T, cn *Pages) {
	t.Helper()
	storetest.StartStores(t, cn.Store, cn.Settings())
}

// movesHistoryOn: cn's stores read again (movesStoresRead: pages put by
// hand in a space) and git turned on for them, as a move between spaces
// needs history.
func movesHistoryOn(t *testing.T, cn *Pages) {
	t.Helper()
	movesStoresRead(t, cn)
	storetest.GitOn(t, cn.Store)
}

// movesChanged: the places of files (placeLinks') whose page no longer
// reads was, A–Z.
func movesChanged(t *testing.T, cn *Pages, files map[string]string, was string) []string {
	t.Helper()
	var out []string
	for f, p := range files {
		if got := accesstest.File(t, cn.Access, p); got != was {
			t.Logf("%q's page: %q", f, got)
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}
