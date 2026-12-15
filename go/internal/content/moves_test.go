package content

// Who may move a page to another space, and what the move asks first
// (docs/spec/users.md, Who may move a page to another space): whoever
// writes in the space the page leaves and in the one it enters, moveAsked
// first whenever the two differ; no further rule for a move to fewer
// people, an admin's too.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"

	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/embeds"
	"zonewiki/internal/history"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// moveAsked: the move was held for its question, which is returned.
func moveAsked(err error) (string, bool) {
	var ask *shared.AskError
	if errors.As(err, &ask) {
		return ask.Text(), true
	}
	return "", false
}

// Over the pairs of places, as alice: a move inside one asks nothing; a
// move between two she writes in asks, whichever way it goes (to fewer
// people too), and goes once asked; one to or from where she doesn't
// write (another's space, no one's) is refused, moveAsked or not, the same
// as a move to a space that isn't there, or of a page that isn't.
func TestAMoveBetweenSpacesIsAskedOfWhoWritesInBoth(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	alice := access.AsUser("alice")
	mine := []string{"", "spaces/~/alice/", "spaces/dev/", "spaces/ops/", "spaces/owned/", "spaces/written/", "spaces/twin/"}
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
		_, _, gone := cn.CheckRename(alice, from+"x", "spaces/gone/y", yesTo(cn, alice, from+"x", "spaces/gone/y"))
		for _, to := range []string{"spaces/far/", "spaces/nobody/", "spaces/~/bob/"} {
			_, _, err := cn.CheckRename(alice, from+"x", to+"y", yesTo(cn, alice, from+"x", to+"y"))
			if _, ok := moveAsked(err); err == nil || ok {
				t.Errorf("%sx → %sy: %v", from, to, err)
				continue
			}
			if name := strings.Split(to, "/")[1]; !strings.HasPrefix(name, "~") && notThere(err, name) != notThere(gone, "gone") {
				t.Errorf("%sx → %sy says what is there: %q, not %q", from, to, err, gone)
			}
		}
	}
	_, _, gone := cn.CheckRename(alice, "spaces/gone/x", "y", yesTo(cn, alice, "spaces/gone/x", "y"))
	for _, from := range []string{"spaces/far/", "spaces/nobody/", "spaces/~/bob/"} {
		_, _, err := cn.CheckRename(alice, from+"x", "y", yesTo(cn, alice, from+"x", "y"))
		if err == nil || notThere(err, from) != notThere(gone, "spaces/gone/") {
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
	dana := access.AsUser("dana")
	_, _, gone := cn.CheckRename(dana, "x", "spaces/gone/x", yesTo(cn, dana, "x", "spaces/gone/x"))
	for _, to := range []string{"spaces/dev/", "spaces/owned/"} {
		_, _, err := cn.CheckRename(dana, "x", to+"x", yesTo(cn, dana, "x", to+"x"))
		if err == nil || strings.ReplaceAll(err.Error(), to, "spaces/gone/") != gone.Error() {
			t.Errorf("dana: x → %sx: %v", to, err)
		}
	}
	for _, who := range []string{"dana", "erin"} {
		_, _, err := cn.CheckRename(access.AsUser(who), "x", place.UserFolder(who)+"/x", "")
		if q, ok := moveAsked(err); !ok || !strings.Contains(q, "will no longer see “x”") {
			t.Errorf("%s: x → own: %v", who, err)
		}
		if _, _, err := cn.CheckRename(access.AsUser(who), "x", place.UserFolder(who)+"/x", yesTo(cn, access.AsUser(who), "x", place.UserFolder(who)+"/x")); err != nil {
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
	readOnly := access.AsUser("alice")
	readOnly.ReadOnly = true
	for _, who := range []access.Asker{access.AsUser("vera"), readOnly} {
		for _, m := range [][2]string{{"spaces/dev/x", "spaces/dev/y"}, {"spaces/dev/x", "y"}, {"x", "spaces/dev/y"}} {
			if _, _, err := cn.CheckRename(who, m[0], m[1], yesTo(cn, who, m[0], m[1])); err == nil {
				t.Errorf("%s (read-only %v): %s → %s", who.Name, who.ReadOnly, m[0], m[1])
			}
		}
	}
	onlyDev := access.AsUser("alice")
	onlyDev.NoPrivate, onlyDev.OnlySpaces, onlyDev.Spaces = true, true, []string{"dev", "main"}
	_, _, err := cn.CheckRename(onlyDev, "spaces/dev/x", "spaces/ops/x", yesTo(cn, onlyDev, "spaces/dev/x", "spaces/ops/x"))
	_, _, gone := cn.CheckRename(onlyDev, "spaces/dev/x", "spaces/gone/x", yesTo(cn, onlyDev, "spaces/dev/x", "spaces/gone/x"))
	if err == nil || strings.ReplaceAll(err.Error(), "ops", "gone") != gone.Error() {
		t.Errorf("dev → ops, given dev alone: %v, not %v", err, gone)
	}
	_, _, err = cn.CheckRename(onlyDev, "spaces/ops/x", "spaces/dev/y", yesTo(cn, onlyDev, "spaces/ops/x", "spaces/dev/y"))
	_, _, gone = cn.CheckRename(onlyDev, "spaces/gone/x", "spaces/dev/y", yesTo(cn, onlyDev, "spaces/gone/x", "spaces/dev/y"))
	if err == nil || strings.ReplaceAll(err.Error(), "ops", "gone") != gone.Error() {
		t.Errorf("ops → dev, given dev alone: %v, not %v", err, gone)
	}
	for _, to := range []string{"spaces/~/alice/x", "spaces/far/x"} { // given the main space too, which is no other space
		if _, _, err := cn.CheckRename(onlyDev, "spaces/dev/x", to, yesTo(cn, onlyDev, "spaces/dev/x", to)); err == nil {
			t.Errorf("dev → %s, given dev alone", to)
		}
	}
	if _, _, err := cn.CheckRename(onlyDev, "spaces/dev/x", "spaces/dev/y", ""); err != nil {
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
	writeSpace(t, cn, "read", "members = alice:owns, bob:reads\n")
	movesPage(t, cn, "f/a.md")
	movesPage(t, cn, "spaces/read/f/a.md")
	bob := access.AsUser("bob")
	want := cn.ReadOnlyWhy(bob, "spaces/read/f/a").String()
	for _, m := range [][2]string{{"f", "spaces/read/f"}, {"spaces/read/f", "g"}} {
		if _, err := cn.CheckFolderMove(bob, m[0], m[1], folderYes(cn, bob, m[0], m[1])); err == nil || err.Error() != want {
			t.Errorf("bob, who reads read: %s → %s: %v, not %q", m[0], m[1], err, want)
		}
	}
	erin := access.AsUser("erin")
	_, err := cn.CheckFolderMove(erin, "f", "spaces/read/f", folderYes(cn, erin, "f", "spaces/read/f"))
	_, gone := cn.CheckFolderMove(erin, "f", "spaces/gone/f", folderYes(cn, erin, "f", "spaces/gone/f"))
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
		{"spaces/dev/x", "y", "“spaces/dev/x” will be seen by everyone and admins (the main space). Now @dev sees it. New to it: bob, dana and erin."},
		{"x", "spaces/dev/y", "bob, dana and erin will no longer see “x”, moved out of the main space: in dev, @dev sees it."},
		{"spaces/dev/x", "spaces/ops/y", "carol and vera will no longer see “spaces/dev/x”, moved out of dev, and bob will: in ops, @ops sees it."},
		{"spaces/dev/x", "spaces/twin/y", "“spaces/dev/x” moves to Twin team, and the same people see it there: @dev sees it, as @dev sees it now."},
		{"spaces/written/x", "spaces/~/alice/y", "carol will no longer see “spaces/written/x”, moved out of written: in the personal space of alice, alice sees it."},
		{"spaces/~/alice/x", "spaces/written/y", "New to it: carol."},
		{"spaces/~/alice/x", "spaces/written/y", "will be seen by alice and carol (written). Now alice sees it."},
	} {
		if got := ask(c.from, c.to); !strings.Contains(got, c.want) {
			t.Errorf("%s → %s: %q, not %q", c.from, c.to, got, c.want)
		}
	}
	// A viewer is among the people: vera, in dev, loses it too.
	if got := ask("spaces/dev/x", "spaces/~/alice/y"); !strings.HasPrefix(got, "carol and vera will no longer see") {
		t.Errorf("dev → alice's: %q", got)
	}
	movesPage(t, cn, "spaces/dev/f/a.md")
	movesPage(t, cn, "spaces/dev/f/b.md")
	_, err := cn.CheckFolderMove(alice, "spaces/dev/f", "f", "")
	if q, ok := moveAsked(err); !ok || !strings.HasPrefix(q, "“spaces/dev/f/a”") && !strings.Contains(q, "2 pages (spaces/dev/f/a …)") {
		t.Errorf("a folder: %v", err)
	}
	if _, err := cn.CheckFolderMove(alice, "spaces/dev/f", "f", folderYes(cn, alice, "spaces/dev/f", "f")); err != nil {
		t.Errorf("a folder, asked: %v", err)
	}
	// The wiki's guide by its own words, not as nobody's.
	_, _, err = cn.CheckRename(access.AsUser("dana"), "x", "AGENTS", "")
	if q, ok := moveAsked(err); !ok || !strings.Contains(q, "moves to the wiki's guide, written by admins, and the same people see it there: every user reads it") {
		t.Errorf("an admin's x → AGENTS: %v", err)
	}
	for i := range 9 {
		cn.Settings().Users["user"+string(rune('a'+i))] = &people.User{Name: "user" + string(rune('a'+i))}
	}
	if got := ask("x", "spaces/~/alice/y"); !strings.HasPrefix(got, "14 people will no longer see “x”") {
		t.Errorf("many: %q", got)
	}
}

// A folder whose pages land in different spaces (a main-space folder
// holding dev/ and ops/, moved to spaces) is moveAsked once, naming each space
// with its own pages and who loses them there; one yes moves them all.
func TestAFolderMovedIntoSeveralSpacesNamesEach(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	movesPage(t, cn, "foo/dev/a.md")
	movesPage(t, cn, "foo/dev/b.md")
	movesPage(t, cn, "foo/ops/c.md")
	alice := access.AsUser("alice")
	_, err := cn.CheckFolderMove(alice, "foo", "spaces", "")
	q, ok := moveAsked(err)
	if !ok {
		t.Fatalf("foo → spaces: %v, not asked", err)
	}
	for _, want := range []string{"bob, dana and erin will no longer see 2 pages (foo/dev/a …), moved out of the main space: in dev, @dev sees it.",
		"carol, dana, erin and vera will no longer see “foo/ops/c”, moved out of the main space: in ops, @ops sees it."} {
		if !strings.Contains(q, want) {
			t.Errorf("foo → spaces: %q, not %q", q, want)
		}
	}
	if _, err := cn.CheckFolderMove(alice, "foo", "spaces", folderYes(cn, alice, "foo", "spaces")); err != nil {
		t.Errorf("foo → spaces, asked: %v", err)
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
	movesPage(t, cn, access.GuideSlug+".md")
	movesPage(t, cn, "docs/AGENTS.md")
	movesPage(t, cn, "docs/a.md")
	alice := access.AsUser("alice")
	for _, m := range [][2]string{{access.GuideSlug, "old-guide"}, {"x", "AGENTS"}, {"x", "notes/CLAUDE"}, {"spaces/dev/x", "spaces/dev/AGENTS"},
		{"spaces/~/alice/x", "AGENTS"}, {"docs/AGENTS", "spaces/~/alice/AGENTS"}, {"x", "spaces/dev/AGENTS"}} {
		if _, _, err := cn.CheckRename(alice, m[0], m[1], yesTo(cn, alice, m[0], m[1])); err == nil {
			t.Errorf("alice: %s → %s", m[0], m[1])
		}
	}
	if _, err := cn.CheckFolderMove(alice, "docs", "spaces/owned/docs", folderYes(cn, alice, "docs", "spaces/owned/docs")); err == nil {
		t.Error("alice moved a folder with the main space's guide")
	}
	// Her own personal space's guide is hers alone, and a space she owns hers to write.
	if _, _, err := cn.CheckRename(alice, "spaces/~/alice/x", "spaces/~/alice/AGENTS", ""); err != nil {
		t.Errorf("alice: her own guide: %v", err)
	}
	if _, _, err := cn.CheckRename(alice, "x", "spaces/owned/AGENTS", ""); err == nil {
		t.Error("a guide made in owned unasked")
	} else if _, ok := moveAsked(err); !ok {
		t.Errorf("alice: x → spaces/owned/AGENTS: %v", err)
	}
	cn.Settings().Users["alice"].Role = people.RoleAdmin
	if _, err := cn.CheckFolderMove(alice, "docs", "spaces/owned/docs", folderYes(cn, alice, "docs", "spaces/owned/docs")); err != nil {
		t.Errorf("an admin's folder with the main space's guide, into a space she owns: %v", err)
	}
	if _, _, err := cn.CheckRename(alice, "x", "spaces/dev/AGENTS", yesTo(cn, alice, "x", "spaces/dev/AGENTS")); err == nil {
		t.Error("an admin made a guide in a space she doesn't own")
	}
}

// A folder of spaces the mover isn't in (spaces/ itself, with pages they
// don't see) is refused without saying what is in it; a folder of a space
// they aren't in as one that isn't there.
func TestAFolderMoveSaysNothingOfWhatItDoesntSee(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	erin := access.AsUser("erin")
	_, gone := cn.CheckFolderMove(erin, "spaces/gone", "f", folderYes(cn, erin, "spaces/gone", "f"))
	for _, f := range []string{"spaces/far", "spaces/nobody", "spaces/~/alice"} {
		_, err := cn.CheckFolderMove(erin, f, "f", folderYes(cn, erin, f, "f"))
		if err == nil || strings.ReplaceAll(err.Error(), f, "spaces/gone") != gone.Error() {
			t.Errorf("erin moves %s: %v, not %v", f, err, gone)
		}
	}
	if _, err := cn.CheckFolderMove(access.AsUser("alice"), "spaces", "f", folderYes(cn, access.AsUser("alice"), "spaces", "f")); err == nil {
		t.Error("alice moved spaces/ itself, with others' pages in it")
	}
}

// A main space everyone isn't in (alice and carol): who isn't in it moves
// nothing into it or out of it, and is told nothing of who is; who is moves
// moveAsked first, the question naming its list as written and its people.
func TestAMoveToAndFromANarrowedMainSpace(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	writeSpace(t, cn, place.MainSpaceFile, "members = alice, carol:owns\n")
	erin := access.AsUser("erin")
	_, _, err := cn.CheckRename(erin, "spaces/~/erin/x", "y", yesTo(cn, erin, "spaces/~/erin/x", "y"))
	if err == nil || strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "carol") {
		t.Errorf("erin into the main space: %v", err)
	}
	movesPage(t, cn, "spaces/~/erin/x.md")
	if _, _, err := cn.CheckRename(erin, "spaces/~/erin/x", "y", yesTo(cn, erin, "spaces/~/erin/x", "y")); err == nil {
		t.Error("erin moved a page into a main space she isn't in")
	}
	_, _, err = cn.CheckRename(erin, "x", "spaces/~/erin/y", yesTo(cn, erin, "x", "spaces/~/erin/y"))
	_, _, gone := cn.CheckRename(erin, "gone", "spaces/~/erin/y", yesTo(cn, erin, "gone", "spaces/~/erin/y"))
	if err == nil || strings.ReplaceAll(err.Error(), `"x"`, `"gone"`) != gone.Error() {
		t.Errorf("erin out of the main space: %v, not %v", err, gone)
	}
	alice := access.AsUser("alice")
	for _, c := range []struct{ from, to, want string }{
		{"x", "spaces/dev/y", "“x” will be seen by @dev (dev). Now alice and carol see it. New to it: vera."},
		{"spaces/dev/x", "y", "vera will no longer see “spaces/dev/x”, moved out of dev: in the main space, alice and carol see it."},
		{"x", "spaces/ops/y", "carol will no longer see “x”, moved out of the main space, and bob will: in ops, @ops sees it."},
	} {
		_, _, err := cn.CheckRename(alice, c.from, c.to, "")
		if q, _ := moveAsked(err); !strings.HasPrefix(q, c.want) {
			t.Errorf("%s → %s: %v, not %q", c.from, c.to, err, c.want)
		}
	}
	writeSpace(t, cn, place.MainSpaceFile, "title = Handbook\nmembers = alice, carol:owns\n")
	_, _, err = cn.CheckRename(alice, "spaces/dev/x", "y", "")
	if q, _ := moveAsked(err); !strings.Contains(q, "in Handbook, alice and carol see it.") {
		t.Errorf("a titled main space: %v", err)
	}
}

// A yes is to the question it answers: a page put into the folder after
// it was moveAsked, landing in a space the question never named, makes the
// old yes ask again, with the new question; its yes moves them all.
func TestAYesCoversOnlyTheFolderAsked(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	movesPage(t, cn, "foo/dev/a.md")
	alice := access.AsUser("alice")
	yes := folderYes(cn, alice, "foo", "spaces")
	if yes == "" {
		t.Fatal("foo → spaces: not asked")
	}
	movesPage(t, cn, "foo/ops/secret.md")
	_, err := cn.CheckFolderMove(alice, "foo", "spaces", yes)
	q, ok := moveAsked(err)
	if !ok || !strings.Contains(q, "“foo/ops/secret”") {
		t.Fatalf("the old yes, a page added since: %v, not moveAsked again", err)
	}
	if _, err := cn.CheckFolderMove(alice, "foo", "spaces", folderYes(cn, alice, "foo", "spaces")); err != nil {
		t.Errorf("the yes to the new question: %v", err)
	}
}

// The same of a page whose space's member list changes between the
// question and the yes: moveAsked again, with who loses it now.
func TestAYesGoesStaleWithTheList(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	alice := access.AsUser("alice")
	yes := yesTo(cn, alice, "x", "spaces/owned/y")
	if yes == "" {
		t.Fatal("x → owned: not asked")
	}
	writeSpace(t, cn, "owned", "members = alice:owns, bob:writes\n")
	_, _, err := cn.CheckRename(alice, "x", "spaces/owned/y", yes)
	if q, ok := moveAsked(err); !ok || !strings.HasPrefix(q, "carol, dana, erin and vera will no longer see") {
		t.Fatalf("the old yes, the list changed: %v, not moveAsked again", err)
	}
	if _, _, err := cn.CheckRename(alice, "x", "spaces/owned/y", yesTo(cn, alice, "x", "spaces/owned/y")); err != nil {
		t.Errorf("the yes to the new question: %v", err)
	}
}

// Each sentence of a folder's question names the space its pages leave,
// so pages leaving two spaces for one are told apart: a page the wiki's
// guide pulls in leaves the guide, said as what it is.
func TestEachSentenceNamesTheSpaceItsPagesLeave(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	alice := access.AsUser("alice")
	cn.Settings().Users["alice"].Role = people.RoleAdmin
	storeByHand(t, cn, storeRel(cn, filepath.Join(cn.Cfg.Data, access.GuideSlug+".md")), storeText("# Guide\n\n@docs/rules.md\n"))
	movesPage(t, cn, "docs/rules.md")
	movesPage(t, cn, "docs/other.md")
	_, err := cn.CheckFolderMove(alice, "docs", "spaces/dev/docs", "")
	q, _ := moveAsked(err)
	for _, want := range []string{"bob, dana and erin will no longer see “docs/other”, moved out of the main space: in dev, @dev sees it.",
		"bob, dana and erin will no longer see “docs/rules”, moved out of the wiki's guide, written by admins: in dev, @dev sees it."} {
		if !strings.Contains(q, want) {
			t.Errorf("docs → dev: %q, not %q", q, want)
		}
	}
}

// moveCrowdContent: alice and u01..u12, u01..u10 in the group crowd (its space
// spaces/crowd); a space big of alice and u01..u09 by name; a page in
// alice's personal space.
func moveCrowdContent(t *testing.T) *Content {
	t.Helper()
	cn := testContent(t, nil)
	users := []string{"alice"}
	for i := 1; i <= 12; i++ {
		u := fmt.Sprintf("u%02d", i)
		if i <= 10 {
			u += ":crowd"
		}
		users = append(users, u)
	}
	withGroups(t, cn, nil, users...)
	writeSpace(t, cn, "big", "members = alice:owns, u01, u02, u03, u04, u05, u06, u07, u08, u09\n")
	movesPage(t, cn, "spaces/~/alice/x.md")
	return cn
}

// More than eight people who gain the page are said by their number: one
// of them swapped for another since the question leaves its text as it
// was, but not its yes, which names who gains the page by name: moveAsked
// again.
func TestAYesGoesStaleWhenOneOfManyIsSwapped(t *testing.T) {
	t.Parallel()
	cn := moveCrowdContent(t)
	alice := access.AsUser("alice")
	yes := yesTo(cn, alice, "spaces/~/alice/x", "spaces/big/x")
	if yes == "" {
		t.Fatal("~alice → big: not asked")
	}
	writeSpace(t, cn, "big", "members = alice:owns, u01, u02, u03, u04, u05, u06, u07, u08, u10\n")
	if _, _, err := cn.CheckRename(alice, "spaces/~/alice/x", "spaces/big/x", yes); err == nil {
		t.Error("u09 swapped for u10 since the question: the old yes still moves the page")
	}
	if _, _, err := cn.CheckRename(alice, "spaces/~/alice/x", "spaces/big/x", yesTo(cn, alice, "spaces/~/alice/x", "spaces/big/x")); err != nil {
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
	yes := yesTo(cn, alice, "spaces/~/alice/x", "spaces/crowd/x")
	if yes == "" {
		t.Fatal("~alice → crowd: not asked")
	}
	s := cn.Settings()
	s.Users["u10"].Groups, s.Users["u11"].Groups = nil, []string{"crowd"}
	s.JoinGroups()
	if _, _, err := cn.CheckRename(alice, "spaces/~/alice/x", "spaces/crowd/x", yes); err == nil {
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
		movesPage(t, cn, "spaces/~/alice/f/"+p+".md")
	}
	yes := folderYes(cn, alice, "spaces/~/alice/f", "spaces/big/f")
	if yes == "" {
		t.Fatal("~alice/f → big: not asked")
	}
	storeByHand(t, cn, "spaces/~/alice/f/c.md", nil)
	movesPage(t, cn, "spaces/~/alice/f/secret.md")
	if _, err := cn.CheckFolderMove(alice, "spaces/~/alice/f", "spaces/big/f", yes); err == nil {
		t.Error("c swapped for secret since the question: the old yes still moves secret")
	}
}

// A role changed on the destination's list (bob writes → owns) changes
// nobody who sees the page, and so not the question's text; its yes was
// to the list with its roles: moveAsked again.
func TestAYesGoesStaleWhenARoleChanges(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withGroups(t, cn, nil, "alice", "bob")
	writeSpace(t, cn, "two", "members = alice:owns, bob:writes\n")
	movesPage(t, cn, "spaces/~/alice/x.md")
	alice := access.AsUser("alice")
	yes := yesTo(cn, alice, "spaces/~/alice/x", "spaces/two/x")
	if yes == "" {
		t.Fatal("~alice → two: not asked")
	}
	writeSpace(t, cn, "two", "members = alice:owns, bob:owns\n")
	if _, _, err := cn.CheckRename(alice, "spaces/~/alice/x", "spaces/two/x", yes); err == nil {
		t.Error("bob writes → owns since the question: the old yes still moves the page")
	}
}

// moveLinkContent: moveWiki with a page linking to spaces/dev/x (and to
// spaces/dev/f/a, a page of the folder spaces/dev/f) in dev, ops, far
// (bob's and @far's, which alice isn't in), owned (a space of alice's
// alone), alice's personal space and the main space; returns the pages'
// files by space.
func moveLinkContent(t *testing.T) (*Content, map[string]string) {
	t.Helper()
	cn := movesWiki(t)
	movesPage(t, cn, "spaces/dev/f/a.md")
	files := map[string]string{}
	for _, f := range []string{"dev", "ops", "far", "owned", "~alice", ""} {
		rel := "links.md"
		if f != "" {
			rel = place.AddressedFolder(f) + "/links.md"
		}
		files[f] = filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		storeByHand(t, cn, storeRel(cn, files[f]), storeText(moveLinkText))
	}
	return cn, files
}

const moveLinkText = "# Links\n\nSee [[spaces/dev/x]], [x](/page/spaces/dev/x) and [[spaces/dev/f/a]].\n"

// moveFollowed: which of the pages files has links that changed, by space.
func moveFollowed(t *testing.T, cn *Content, files map[string]string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for f, p := range files {
		if storeFile(t, cn, p) != moveLinkText {
			out[f] = true
		}
	}
	return out
}

// A page renamed out of garden into shed by alice: a page of cellar, which
// alice isn't in, links to it. Its link isn't rewritten (a write in
// alice's name into a space she isn't in), and frank, in cellar but in
// neither garden nor shed, doesn't learn of shed from it; shed's own page
// follows (Moving a page to another space, What a move does to links).
func TestARenameRepointsLinksOnlyInTheSpaceThePageEnters(t *testing.T) {
	t.Parallel()
	cn := moveGitOpsContent(t)
	writeSpace(t, cn, "shed", "members = alice:owns, bob\n")
	writeSpace(t, cn, "cellar", "members = bob:owns, frank\n")
	const text = "# Notes\n\nSee [[spaces/garden/beds]].\n"
	notes, tools := filepath.Join(cn.Cfg.Data, "spaces/cellar/notes.md"), filepath.Join(cn.Cfg.Data, "spaces/shed/tools.md")
	storeLand(t, cn, "bob", "Save", map[string]string{"spaces/cellar/notes.md": text, "spaces/shed/tools.md": text})
	alice := access.AsUser("alice")
	changed, _, err := cn.RenamePageOp(alice, "spaces/garden/beds", "spaces/shed/beds", "", yesTo(cn, alice, "spaces/garden/beds", "spaces/shed/beds"))
	if err != nil {
		t.Fatal(err)
	}
	got := storeFile(t, cn, notes)
	if got != text {
		t.Errorf("a page of cellar, which alice isn't in, was rewritten:\n%s", got)
	}
	if strings.Contains(got, "shed") {
		t.Errorf("frank, in cellar only, now reads the name of shed")
	}
	if e := movesLast(t, cn, "spaces/cellar/notes.md"); e.Author != "bob" || e.Msg != "Save" {
		t.Errorf("committed into cellar by %s: %s", e.Author, e.Msg)
	}
	if store.OpenStore == nil {
		if out, _ := exec.Command("git", "-C", cn.Cfg.Data, "log", "-1", "--format=%an", "--", "spaces/cellar/notes.md").Output(); strings.TrimSpace(string(out)) != "bob" {
			t.Errorf("committed into cellar by %s", out)
		}
	}
	if !strings.Contains(storeFile(t, cn, tools), "[[spaces/shed/beds]]") {
		t.Errorf("shed's page didn't follow:\n%s", storeFile(t, cn, tools))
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
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(alice, "spaces/dev/x", "spaces/ops/y", "", yesTo(cn, alice, "spaces/dev/x", "spaces/ops/y")); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowed(t, cn, files); len(got) != 3 || !got["ops"] || !got["~alice"] || !got["owned"] {
		t.Errorf("followed in %v: ops, owned and ~alice alone", got)
	}
	if got := storeFile(t, cn, files["ops"]); !strings.Contains(got, "[[spaces/ops/y]]") || !strings.Contains(got, "/page/spaces/ops/y)") {
		t.Errorf("ops's page:\n%s", got)
	}
}

// A move inside one space re-points the links on every page of it, and
// on no other space's but those whose readers all see it: the mover's
// personal one, and owned (alice's alone, who is in dev).
func TestAMoveInsideASpaceRepointsLinksAllOverIt(t *testing.T) {
	t.Parallel()
	cn, files := moveLinkContent(t)
	movesPage(t, cn, "spaces/dev/deep/more.md")
	more := filepath.Join(cn.Cfg.Data, "spaces/dev/deep/more.md")
	storeByHand(t, cn, storeRel(cn, more), storeText("[[spaces/dev/x]]\n"))
	if _, _, err := cn.RenamePageOp(access.AsUser("alice"), "spaces/dev/x", "spaces/dev/z", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowed(t, cn, files); len(got) != 3 || !got["dev"] || !got["~alice"] || !got["owned"] {
		t.Errorf("followed in %v: dev, owned and ~alice alone", got)
	}
	if got := storeFile(t, cn, more); got != "[[spaces/dev/z]]\n" {
		t.Errorf("dev's other page: %q", got)
	}
}

// A folder's move takes the links to its pages along in the space it
// enters, the mover's personal space and owned (whose one member sees
// ops), alone.
func TestAFolderMoveRepointsLinksOnlyInTheSpaceItEnters(t *testing.T) {
	t.Parallel()
	cn, files := moveLinkContent(t)
	alice := access.AsUser("alice")
	if _, _, _, err := cn.MoveFolderOp(alice, "spaces/dev/f", "spaces/ops/f", "", folderYes(cn, alice, "spaces/dev/f", "spaces/ops/f")); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowed(t, cn, files); len(got) != 3 || !got["ops"] || !got["~alice"] || !got["owned"] {
		t.Errorf("followed in %v: ops, owned and ~alice alone", got)
	}
	if got := storeFile(t, cn, files["ops"]); !strings.Contains(got, "[[spaces/ops/f/a]]") {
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
		alice := access.AsUser("alice")
		note := "spaces/~/alice/2026-12-01_10-00-00_idea"
		movesPage(t, cn, note+".md")
		text := "# Links\n\nSee [[" + note + "]].\n"
		files := map[string]string{}
		for _, f := range []string{"ops", "far", "dev", ""} {
			rel := "links.md"
			if f != "" {
				rel = place.AddressedFolder(f) + "/links.md"
			}
			files[f] = filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
			storeByHand(t, cn, storeRel(cn, files[f]), storeText(text))
		}
		var err error
		if appendIt {
			_, _, _, err = cn.AppendQuicknote(alice, note, "spaces/ops/x", "Idea", "")
		} else {
			_, _, err = cn.MoveQuicknote(alice, note, "spaces/ops", "idea", false, "", digestOf(cn.CheckQuicknoteMove(alice, note, "spaces/ops/idea", "")))
		}
		if err != nil {
			t.Fatal(err)
		}
		for f, p := range files {
			if got := storeFile(t, cn, p); (got != text) != (f == "ops") {
				t.Errorf("append %v: the page of %q:\n%s", appendIt, f, got)
			}
		}
	}
}

// A task's [[page]] follows a move into ops in ops: a task of far, which
// alice isn't in, and one of dev, whose members don't all see ops, keep
// the old address.
func TestATasksLinkFollowsAMoveOnlyInTheSpaceThePageEnters(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	tasks := map[string]*access.Task{}
	for _, c := range []struct {
		user  access.Asker
		space string
	}{{alice, "ops"}, {bob, "far"}, {alice, "dev"}} {
		list, err := cn.CreateListOp(c.user, c.space+"work", false, false, c.space, "")
		if err != nil {
			t.Fatal(err)
		}
		tasks[c.space] = newTestTask(t, cn, c.user.Name, "See [[spaces/dev/x]]", false, "list", list)
	}
	if _, _, err := cn.RenamePageOp(alice, "spaces/dev/x", "spaces/ops/y", "", yesTo(cn, alice, "spaces/dev/x", "spaces/ops/y")); err != nil {
		t.Fatal(err)
	}
	for space, task := range tasks {
		got := cn.TaskFiles.Find(task.ID)
		title := ""
		if got != nil {
			title = got.Title
		}
		if want := map[bool]string{true: "See [[spaces/ops/y]]", false: "See [[spaces/dev/x]]"}[space == "ops"]; title != want {
			t.Errorf("the task of %s: %q, not %q", space, title, want)
		}
	}
}

// The mover's own notes, pages and tasks keep their links alive: filing a
// note (Append to page, Move to wiki) re-points the link to it on
// another of her notes, and a rename in the main space the link on her
// personal page and in her own task.
func TestAMoveRepointsTheMoversOwnLinks(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"append", "move to wiki"} {
		cn := movesWiki(t)
		alice := access.AsUser("alice")
		note, err := cn.CreateQuicknote(alice, "idea", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		text := "See [[" + note + "]].\n"
		other, err := cn.CreateQuicknote(alice, "other", &text, "")
		if err != nil {
			t.Fatal(err)
		}
		if how == "append" {
			_, _, _, err = cn.AppendQuicknote(alice, note, "x", "Idea", "")
		} else {
			_, _, err = cn.MoveQuicknote(alice, note, "notes", "idea", false, "", digestOf(cn.CheckQuicknoteMove(alice, note, "notes/idea", "")))
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := wikiFile(cn, other+".md"); strings.Contains(got, "[["+note+"]]") {
			t.Errorf("%s: her other note still links the note's old name: %q", how, got)
		}
	}
	cn := movesWiki(t)
	alice := access.AsUser("alice")
	mine := filepath.Join(cn.Cfg.Data, "spaces/~/alice/mine.md")
	storeByHand(t, cn, storeRel(cn, mine), storeText("See [[x]].\n"))
	task := newTestTask(t, cn, "alice", "See [[x]]", true)
	if _, _, err := cn.RenamePageOp(alice, "x", "y", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, mine); !strings.Contains(got, "[[y]]") {
		t.Errorf("her personal page: %q", got)
	}
	if got := cn.TaskFiles.Find(task.ID); got == nil || got.Title != "See [[y]]" {
		t.Errorf("her own task: %+v", got)
	}
}

// A folder's move asks a disabled watcher as if signed in once, not once
// for each key that moved: the settings are copied once for carol, and her
// watches all follow.
func TestAWatchMoveForADisabledWatcherCopiesTheSettingsOnce(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	moves := map[string]string{}
	watch := map[string]int64{}
	for i := range 200 {
		from := fmt.Sprintf("big/p%03d", i)
		moves[from] = fmt.Sprintf("spaces/dev/big/p%03d", i)
		watch[from] = 1
	}
	cn.ChangeWatches("carol", func(w *shared.Watched) bool { w.Watch = watch; return true })
	cn.Settings().Users["carol"].Disabled = true
	before := cn.SignedInCopies.Load()
	cn.WatchesMoved(access.AsUser("alice"), moves, "big", "spaces/dev/big", false)
	if n := cn.SignedInCopies.Load() - before; n != 1 {
		t.Errorf("the settings copied %d times for one disabled watcher", n)
	}
	w := cn.WatchesOf("carol").Watch
	if _, ok := w["spaces/dev/big/p000"]; !ok || len(w) != 200 {
		t.Errorf("carol's watches didn't follow: %d", len(w))
	}
}

// What a move commits first of others' work lies only where it writes:
// a file left uncommitted in cellar, which the rename doesn't touch, stays
// uncommitted (not committed as Zonewiki's in a space alice isn't in).
func TestAMoveCommitsOthersWorkOnlyWhereItWrites(t *testing.T) {
	storeOnDiskOnly(t, "text left uncommitted on disk and git's status of it; SQLite's case: TestOnSQLiteAMoveCommitsOthersWorkOnlyWhereItWrites")
	t.Parallel()
	cn := moveGitOpsContent(t)
	writeSpace(t, cn, "shed", "members = alice:owns, bob\n")
	writeSpace(t, cn, "cellar", "members = bob:owns, frank\n")
	movesPage(t, cn, "spaces/cellar/draft.md")
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(alice, "spaces/garden/beds", "spaces/shed/beds", "", yesTo(cn, alice, "spaces/garden/beds", "spaces/shed/beds")); err != nil {
		t.Fatal(err)
	}
	left := map[string]bool{}
	for _, f := range must(cn.UncommittedFiles()) {
		left[f.Filepath] = true
	}
	if !left["spaces/cellar/draft.md"] {
		t.Error("cellar's uncommitted file was committed by a move that doesn't write there")
	}
}

// moveFollowedTo: the places of files whose page now links to target.
func moveFollowedTo(t *testing.T, cn *Content, files map[string]string, target string) []string {
	t.Helper()
	var out []string
	for f, p := range files {
		if strings.Contains(storeFile(t, cn, p), "[["+target+"]]") {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out
}

// A rename inside the main space takes the links to the page along
// wherever every reader sees the main space: on another user's personal
// page and in her private task too, though bob renames it and doesn't
// read there, and in a space whose members all see the main space.
func TestAMainSpaceRenameRepointsHerPrivateLink(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	files := placeLinks(t, cn, "x", "~alice", "dev", "")
	task := newTestTask(t, cn, "alice", "See [[x]]", true)
	if _, _, err := cn.RenamePageOp(access.AsUser("bob"), "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowedTo(t, cn, files, "x2"); !slices.Equal(got, []string{"", "dev", "~alice"}) {
		t.Errorf("followed in %q: the main space, dev and ~alice", got)
	}
	if got := cn.TaskFiles.Find(task.ID); got == nil || got.Title != "See [[x2]]" {
		t.Errorf("her private task: %+v", got)
	}
}

// A move into dev takes the links along in dev and in the personal space
// of a member of dev (carol), not in that of a user who isn't in dev
// (bob), nor in the main space, where not everyone sees dev.
func TestAMoveIntoASpaceRepointsLinksOfItsMembersAlone(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	files := placeLinks(t, cn, "x", "~carol", "~bob", "dev", "ops", "")
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(alice, "x", "spaces/dev/x2", "", yesTo(cn, alice, "x", "spaces/dev/x2")); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowedTo(t, cn, files, "spaces/dev/x2"); !slices.Equal(got, []string{"dev", "~carol"}) {
		t.Errorf("followed in %q: dev and ~carol", got)
	}
}

// A narrowed connection's rename writes nowhere it doesn't reach: alice's,
// given the main space and dev but not her private place, re-points the
// links of the main space and of dev, not of her own personal space, nor
// of carol's, nor of ops, which alice is in but wasn't given.
func TestANarrowedMoveWritesNowhereItDoesntReach(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	files := placeLinks(t, cn, "x", "~alice", "~carol", "dev", "ops", "")
	narrowed := access.Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main", "dev"})
	if _, _, err := cn.RenamePageOp(narrowed, "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowedTo(t, cn, files, "x2"); !slices.Equal(got, []string{"", "dev"}) {
		t.Errorf("followed in %q: the main space and dev", got)
	}
}

// A rename commits others' drafts first only in the files it writes: bob's
// main-space rename re-points the link on alice's page and in her task, so
// her draft of the page (an auto-save) and her task file's uncommitted
// change are committed first, in her name, then the links re-pointed in
// Zonewiki's commit (bob writes neither); her other draft, and a file of
// no known author in dev, whose links the rename doesn't change, stay as
// they lay, in no commit, though links follow in both places.
func TestARenameCommitsOthersDraftsOnlyOfWhatItWrites(t *testing.T) {
	storeOnDiskOnly(t, "text left uncommitted on disk and git's status of it; SQLite's case: TestOnSQLiteARenameCommitsOthersDraftsOnlyOfWhatItWrites")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := movesWiki(t)
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, cn, "alice", "See [[x]]", true)
	if r := cn.RunGit("status", "--porcelain"); r.Stdout != "" {
		t.Fatalf("not all committed: %s", r.Stdout)
	}
	files := placeLinks(t, cn, "x", "~alice")
	other := filepath.Join(cn.Cfg.Data, "spaces/~/alice/other.md")
	movesPage(t, cn, "spaces/~/alice/other.md")
	movesPage(t, cn, "spaces/dev/loose.md")
	for _, p := range []string{files["~alice"], other} {
		cn.NoteDraft(p, "alice")
	}
	t.Cleanup(func() { cn.ForgetDrafts("spaces/~/alice/links.md", "spaces/~/alice/other.md") })
	var taskFile string
	for _, f := range moveTaskFilesOf(t, cn, cn.TaskFiles.EveryOwner()) {
		if strings.Contains(storeFile(t, cn, f.Path), "See [[x]]") {
			taskFile = f.Path
		}
	}
	if err := os.WriteFile(taskFile, []byte(strings.Replace(storeFile(t, cn, taskFile), "See [[x]]", "See [[x]] soon", 1)), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := cn.RenamePageOp(access.AsUser("bob"), "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, files["~alice"]); !strings.Contains(got, "[[x2]]") {
		t.Fatalf("her page's link didn't follow: %q", got)
	}
	log := cn.RunGit("log", "--format=%an: %s", "--name-only").Stdout
	if !strings.Contains(log, "alice: Save spaces/~/alice/links\n\nspaces/~/alice/links.md") {
		t.Errorf("her draft of the page whose link follows isn't committed first, as hers:\n%s", log)
	}
	if got := strings.TrimSpace(cn.RunGit("log", "--format=%an", "--", taskFile).Stdout); got != "Zonewiki\nalice\nalice" {
		t.Errorf("her task file: by %q, not Zonewiki's re-pointing after her change, committed first, after her task's creation", got)
	}
	left := map[string]bool{}
	for _, f := range must(cn.UncommittedFiles()) {
		left[f.Filepath] = true
	}
	if !left["spaces/~/alice/other.md"] || !left["spaces/dev/loose.md"] || len(left) != 2 {
		t.Errorf("left uncommitted: %v; want her other draft and dev's loose file alone", left)
	}
}

// Bob's undo of his own rename answers alike whether a page he doesn't see
// (alice's personal one) linked to the renamed page or not: her link is
// re-pointed in Zonewiki's commit, not his, which holds nothing hidden
// from him; Zonewiki's he can't undo, as a commit that isn't there.
func TestUndoOfARenameTellsNothingOfHiddenLinks(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t, "~alice")
	bob := access.AsUser("bob")
	undo := func(sha string) string {
		short := sha[:min(7, len(sha))]
		_, err := cn.UndoChangesOp(bob, []string{short}, "", nil)
		if err == nil {
			t.Fatalf("the undo of %s went through", sha)
		}
		return strings.ReplaceAll(err.Error(), short, "SHA")
	}
	var said []string
	for _, slug := range []string{"y", "x"} {
		if _, _, err := cn.RenamePageOp(bob, slug, slug+"2", "", ""); err != nil {
			t.Fatal(err)
		}
		said = append(said, undo(movesLast(t, cn, slug+"2.md").Sha))
	}
	if said[0] != said[1] {
		t.Errorf("undo says %q where nothing hidden links, %q where alice's private page does", said[0], said[1])
	}
	theirs := movesLast(t, cn, "spaces/~/alice/links.md")
	if theirs.Author == "" {
		theirs.Author = "Zonewiki" // the history names no author of Zonewiki's own
	}
	if mine := movesLast(t, cn, "x2.md"); theirs.Author+"|"+theirs.Msg != "Zonewiki|Re-point links to x2" || mine.Author+"|"+mine.Msg != "bob|Rename x to x2" {
		t.Fatalf("the two commits: %s|%s, %s|%s", theirs.Author, theirs.Msg, mine.Author, mine.Msg)
	}
	if store.OpenStore == nil {
		if got := cn.RunGit("log", "-2", "--format=%an|%s", "--name-only").Stdout; !strings.Contains(got, "Zonewiki|Re-point links to x2\n\nspaces/~/alice/links.md\n") || !strings.Contains(got, "bob|Rename x to x2") {
			t.Fatalf("the two commits:\n%s", got)
		}
	}
	if got, none := undo(theirs.Sha), undo("0123456789abcdef"); !strings.HasPrefix(got, "No change") || !strings.HasPrefix(none, "No change") {
		t.Errorf("an undo of Zonewiki's commit says %q, of one that isn't there %q", got, none)
	}
}

// In bob's Changes his rename is listed, in sharing mode too, whether or
// not a page he doesn't see linked to it, and Zonewiki's commit that
// re-points alice's link isn't (he sees none of its files); alice sees it,
// with her page alone.
func TestChangesTellNothingOfHiddenLinks(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t, "~alice")
	for _, s := range []string{"y", "x"} {
		if _, _, err := cn.RenamePageOp(access.AsUser("bob"), s, s+"2", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	msgs := func(user string, sharing bool) string {
		var out []string
		for _, e := range must(cn.WikiChanges(access.AsUser(user), history.ChangesOf{Sharing: sharing}, 10)) {
			out = append(out, e.Msg+" "+strings.Join(e.Files, ","))
		}
		return strings.Join(out, " | ")
	}
	for _, sharing := range []bool{false, true} {
		got := msgs("bob", sharing)
		if !strings.Contains(got, "Rename y to y2") || !strings.Contains(got, "Rename x to x2") || strings.Contains(got, "Re-point") {
			t.Errorf("bob's Changes (sharing %v): %q", sharing, got)
		}
	}
	if got := msgs("alice", false); !strings.Contains(got, "Re-point links to x2 spaces/~/alice/links.md |") {
		t.Errorf("alice's Changes: %q", got)
	}
}

// A draft in a space bob isn't in that can't be committed first stops his
// rename with a sentence that names neither the draft's author nor its
// page.
func TestADraftNotCommittedFirstIsNotNamedToWhoDoesntSeeIt(t *testing.T) {
	t.Parallel()
	cn, files := gitMoveWiki(t, "dev")
	if store.OpenStore != nil { // carol's draft, whose commit the store's commit step refuses
		writersLand(t, cn, "carol", storeRel(cn, files["dev"]), "Secret plan, see [[x]].\n", true)
		x3RefuseCommits(t, cn, func(l store.Landing) bool { return l.User == "carol" })
	} else {
		storeByHand(t, cn, storeRel(cn, files["dev"]), storeText("Secret plan, see [[x]].\n"))
		cn.NoteDraft(files["dev"], "carol")
		t.Cleanup(func() { cn.ForgetDrafts("spaces/dev/links.md") })
		hook := filepath.Join(cn.Cfg.Data, ".git", "hooks", "pre-commit")
		_ = os.MkdirAll(filepath.Dir(hook), 0o777)
		if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err := cn.RenamePageOp(access.AsUser("bob"), "x", "x2", "", "")
	if err == nil || strings.Contains(err.Error(), "dev") || strings.Contains(err.Error(), "carol") || !strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("bob, not in dev, is told: %v", err)
	}
	if !x3PageThere(t, cn, "x") || x3PageThere(t, cn, "x2") {
		t.Error("the rename was made")
	}
}

// A main space narrowed to @dev: alice's rename re-points no link in the
// personal space of erin (outside the main space), nor in a removed
// user's leftover folder, nor in a task of erin's; it does in carol's.
func TestANarrowedMainSpaceKeepsOutsidersLinks(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	writeSpace(t, cn, "main", "members = @dev:writes\n")
	files := placeLinks(t, cn, "x", "~erin", "~carol", "~ghost", "far")
	newTestTask(t, cn, "erin", "See [[x]]", true)
	if _, _, err := cn.RenamePageOp(access.AsUser("alice"), "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := moveFollowedTo(t, cn, files, "x2"); !slices.Equal(got, []string{"~carol"}) {
		t.Errorf("followed in %q: ~carol alone", got)
	}
	for _, f := range moveTaskFilesOf(t, cn, cn.TaskFiles.EveryOwner()) {
		if strings.Contains(storeFile(t, cn, f.Path), "[[x2]]") {
			t.Errorf("task file %s re-pointed", f.Path)
		}
	}
}

// carol, not in the main space (narrowed to alice), moves her page into
// dev: a main-space page's link follows, and its uncommitted text of no
// known author goes into Zonewiki's commit with it, not into hers.
func TestAMoverOutsideTheMainSpaceCommitsNoneOfItsText(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := movesWiki(t)
	writeSpace(t, cn, "main", "members = alice:writes\n")
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	movesPage(t, cn, "spaces/~/carol/p.md")
	files := placeLinks(t, cn, "spaces/~/carol/p", "")
	if store.OpenStore == nil {
		if err := cn.GitCommit("alice", "The links", cn.Cfg.Data); err != nil {
			t.Fatal(err)
		}
	}
	carol := access.AsUser("carol")
	if cn.Sees(place.Everyone(), carol) {
		t.Fatal("carol sees the main space")
	}
	// Text of no known author not in a version yet: on the SQLite store a
	// draft of no writer, as git's uncommitted file is.
	x3Draft(t, cn, storeRel(cn, files[""]), "Alice's secret, see [[spaces/~/carol/p]].\n")
	if _, _, err := cn.RenamePageOp(carol, "spaces/~/carol/p", "spaces/dev/p", "", yesTo(cn, carol, "spaces/~/carol/p", "spaces/dev/p")); err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, files[""]); got != "Alice's secret, see [[spaces/dev/p]].\n" {
		t.Fatalf("the main space's page: %q", got)
	}
	if store.OpenStore != nil {
		if e := movesLast(t, cn, "links.md"); e.Msg != "Re-point links to spaces/dev/p" || e.Author == "carol" {
			t.Errorf("the main space's page's newest version: %s|%s", e.Author, e.Msg)
		}
		err := cn.HistoryStore().Log(context.Background(), storage.LogAsk{Rel: "links.md"}, func(c storage.Change) bool {
			if c.Author == "carol" {
				t.Errorf("carol's version %s of links.md: %q", c.ID, c.Message)
			}
			return true
		})
		if err != nil {
			t.Fatal(err)
		}
	} else if got := cn.RunGit("log", "--format=%an|%s", "--", "links.md").Stdout; !strings.HasPrefix(got, "Zonewiki|Re-point links to spaces/dev/p\n") || strings.Contains(got, "carol") {
		t.Errorf("the main space's page's commits:\n%s", got)
	}
}

// bob, no admin, renames a main-space page: the wiki's guide's link to it
// stays as it was (the guide is an admin's to write), and no commit, his
// or Zonewiki's, writes the guide; an admin's rename re-points it.
func TestARenameRepointsAGuideOnlyForWhoWritesIt(t *testing.T) {
	t.Parallel()
	cn := movesWiki(t)
	guide := filepath.Join(cn.Cfg.Data, "wiki-guide.md")
	storeByHand(t, cn, storeRel(cn, guide), storeText("See [[x]].\n"))
	if !cn.GuidePage("wiki-guide") {
		t.Fatal("not the guide")
	}
	if _, _, err := cn.RenamePageOp(access.AsUser("bob"), "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, guide); got != "See [[x]].\n" {
		t.Errorf("bob's rename wrote the wiki's guide: %q", got)
	}
	storeByHand(t, cn, storeRel(cn, guide), storeText("See [[x2]].\n"))
	if _, _, err := cn.RenamePageOp(access.AsUser("dana"), "x2", "x3", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, guide); got != "See [[x3]].\n" {
		t.Errorf("dana's rename, an admin's, left the guide: %q", got)
	}
}

// alice (in dev and ops) renames two main-space pages: y is linked from a
// dev page and her own, x from those and an ops page too. Her commit
// holds the move alone, and every link is re-pointed in Zonewiki's
// commits, one per place, though she writes them all: so carol (dev, not
// ops) is told the same of both renames, by undo and by Changes in
// sharing mode, and nothing of the ops page.
func TestAMoversCommitHoldsOnlyTheLinksWhereThePageWent(t *testing.T) {
	t.Parallel()
	cn, files := gitMoveWiki(t, "~alice")
	dev := filepath.Join(cn.Cfg.Data, "spaces/dev/links.md")
	ops := filepath.Join(cn.Cfg.Data, "spaces/ops/links.md")
	storeByHand(t, cn, storeRel(cn, dev), storeText("See [[y]] and [[x]].\n"))
	storeByHand(t, cn, storeRel(cn, ops), storeText("See [[x]].\n"))
	storeByHand(t, cn, storeRel(cn, files["~alice"]), storeText("See [[y]] and [[x]].\n"))
	if store.OpenStore != nil {
		storeLand(t, cn, "alice", "More links", map[string]string{storeRel(cn, dev): "See [[y]] and [[x]].\n", storeRel(cn, ops): "See [[x]].\n", storeRel(cn, files["~alice"]): "See [[y]] and [[x]].\n"})
	} else if err := cn.GitCommit("alice", "More links", dev, ops, files["~alice"]); err != nil {
		t.Fatal(err)
	}
	alice, carol := access.AsUser("alice"), access.AsUser("carol")
	var said []string
	for _, s := range []string{"y", "x"} {
		if _, _, err := cn.RenamePageOp(alice, s, s+"2", "", ""); err != nil {
			t.Fatal(err)
		}
		sha, got := movesCommitOf(t, cn, "alice")
		if !slices.Equal(got, []string{s + ".md", s + "2.md"}) {
			t.Errorf("alice's rename of %s holds %q", s, got)
		}
		said = append(said, strings.ReplaceAll(cn.CheckUndo(carol, []string{sha[:min(7, len(sha))]}).Error(), sha[:min(7, len(sha))], "SHA"))
	}
	if said[0] != said[1] {
		t.Errorf("carol's undo of alice's rename says %q (dev's link) and %q (ops's too)", said[0], said[1])
	}
	if n := movesRepoints(t, cn, 3); n != 3 {
		t.Errorf("x's links, a commit per place: %d of Zonewiki's", n)
	}
	var got []string
	for _, e := range must(cn.WikiChanges(carol, history.ChangesOf{Sharing: true}, 20)) {
		got = append(got, e.Msg)
	}
	if j := strings.Join(got, " | "); !strings.Contains(j, "Rename y to y2") || !strings.Contains(j, "Rename x to x2") || strings.Count(j, "Re-point") != 2 {
		t.Errorf("carol's sharing-mode Changes: %q", j)
	}
}

// bob's own commit of his rename fails: Zonewiki's commits of the links
// aren't made either, and he is told of his commit.
func TestAFailedMoveCommitMakesNoneOfZonewikis(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t, "~alice")
	if store.OpenStore != nil {
		x3RefuseCommits(t, cn, func(l store.Landing) bool { return l.User == "bob" })
	} else {
		gitHook(t, cn, "pre-commit", `[ "$GIT_AUTHOR_NAME" = bob ] && exit 1`)
	}
	_, _, err := cn.RenamePageOp(access.AsUser("bob"), "x", "x2", "", "")
	told := "not committed" // git's: the move is on disk
	if store.OpenStore != nil {
		told = "nothing was moved" // the SQLite store lands all or none
		if !x3PageThere(t, cn, "x") || x3PageThere(t, cn, "x2") {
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
	said := map[string]string{}
	for _, place := range []string{"", "~alice", "~bob"} {
		var places []string
		if place != "" {
			places = []string{place}
		}
		cn, files := gitMoveWiki(t, places...)
		if store.OpenStore != nil {
			x3RefuseCommits(t, cn, func(l store.Landing) bool { return strings.HasPrefix(l.Message, "Re-point") })
		} else {
			gitHook(t, cn, "commit-msg", `grep -q "^Re-point" "$1" && exit 1`)
		}
		_, _, err := cn.RenamePageOp(access.AsUser("bob"), "x", "x2", "", "")
		said[place] = fmt.Sprint(err)
		// On disk either way on git; on the SQLite store, which lands all
		// or none, not re-pointed.
		if repointed := strings.Contains(storeFile(t, cn, files[place]), "[[x2]]"); place != "" && repointed != (store.OpenStore == nil) {
			t.Errorf("the link on %s's page re-pointed: %v", place, repointed)
		}
	}
	if said[""] != "<nil>" || said["~alice"] != "<nil>" {
		t.Errorf("bob is told %q where nothing else links, %q where alice's page does", said[""], said["~alice"])
	}
	if got := said["~bob"]; store.OpenStore == nil && (!strings.Contains(got, "re-pointed on pages you see but not committed yet") || strings.Contains(got, "check_links")) {
		t.Errorf("bob is told of his own page: %q", got)
	} else if store.OpenStore != nil && !strings.Contains(got, "not every link to it could be re-pointed") {
		t.Errorf("bob is told of his own page: %q", got)
	}
}

// What does go into the mover's commit: the links beside the page where
// it went that they write, for a rename, a folder move and an append
// alike (the note taken away too, though it lies in alice's personal
// space); the links in her personal space and in dev are Zonewiki's.
func TestAMoversCommitHoldsTheLinksBesideThePage(t *testing.T) {
	t.Parallel()
	cn, _ := gitMoveWiki(t)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	movesPage(t, cn, "f/p.md")
	links := "See [[x]], [[f/p]] and [[" + note + "]].\n"
	for _, rel := range []string{"links.md", "spaces/~/alice/links.md", "spaces/dev/links.md"} {
		path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(path), 0o777)
		storeByHand(t, cn, storeRel(cn, path), storeText(links))
	}
	if store.OpenStore == nil {
		if err := cn.GitCommit("alice", "More links", cn.Cfg.Data); err != nil {
			t.Fatal(err)
		}
	}
	notePath, _ := cn.WikiRel(cn.SafePath(note))
	if store.OpenStore != nil {
		notePath = note + ".md" // no path on disk for SafePath to give
	}
	steps := []struct {
		name string
		do   func() error
		want []string
	}{
		{"rename", func() error { _, _, err := cn.RenamePageOp(alice, "x", "x2", "", ""); return err },
			[]string{"links.md", "x.md", "x2.md"}},
		{"folder move", func() error { _, _, _, err := cn.MoveFolderOp(alice, "f", "g", "", ""); return err },
			[]string{"f/p.md", "g/p.md", "links.md"}},
		{"append", func() error { _, _, _, err := cn.AppendQuicknote(alice, note, "y", "Idea", ""); return err },
			[]string{"links.md", notePath, "y.md"}},
	}
	for _, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		_, got := movesCommitOf(t, cn, "alice")
		want := slices.Sorted(slices.Values(s.want))
		if !slices.Equal(got, want) {
			t.Errorf("alice's %s holds %q, not %q", s.name, got, want)
		}
		if n := movesRepoints(t, cn, 3); n != 2 {
			t.Errorf("after alice's %s, %d Re-point commits of Zonewiki's, not 2", s.name, n)
		}
	}
}

// A page or a task file whose links can't be re-pointed (a folder that
// can't be written, a task file that can't be read) is told to bob only in
// a place he sees, his own personal space, never in alice's, where being
// told would say that a page or a task of hers linked: for a rename, a
// folder move and an append alike, as for nothing failing at all.
func TestALinkThatCantBeRepointedIsToldOnlyWhereTheMoverSees(t *testing.T) {
	storeOnDiskOnly(t, "a folder made read-only on disk")
	t.Parallel()
	type door struct {
		name string
		do   func(cn *Content, note string) error
	}
	bob := access.AsUser("bob")
	doors := []door{
		{"rename", func(cn *Content, _ string) error { _, _, err := cn.RenamePageOp(bob, "x", "x2", "", ""); return err }},
		{"folder move", func(cn *Content, _ string) error { _, _, _, err := cn.MoveFolderOp(bob, "f", "g", "", ""); return err }},
		{"append", func(cn *Content, note string) error {
			_, _, _, err := cn.AppendQuicknote(bob, note, "y", "Idea", "")
			return err
		}},
	}
	for _, kind := range []string{"page", "task"} {
		if kind == "page" && !modetest.FolderModeHolds(t) {
			t.Log("pages not tried: this process writes into a read-only folder")
			continue
		}
		for _, d := range doors {
			said := map[string]string{}
			for _, where := range []string{"", "~alice", "~bob"} {
				cn, _ := gitMoveWiki(t)
				note, err := cn.CreateQuicknote(bob, "idea", nil, "")
				if err != nil {
					t.Fatal(err)
				}
				movesPage(t, cn, "f/p.md")
				newTestTask(t, cn, "bob", "See [[x]], [[f/p]] and [["+note+"]]", true)
				var locked string
				if where != "" {
					dir := filepath.Join(cn.Cfg.Data, filepath.FromSlash(place.AddressedFolder(where)))
					switch kind {
					case "page":
						locked = filepath.Join(dir, "sub")
						_ = os.MkdirAll(locked, 0o777)
						storeByHand(t, cn, storeRel(cn, filepath.Join(locked, "links.md")), storeText("See [[x]], [[f/p]] and [["+note+"]].\n"))
					case "task":
						_ = os.MkdirAll(filepath.Join(dir, "_tasks"), 0o777)
						if err := os.WriteFile(filepath.Join(dir, "_tasks", "tasks.json"), []byte("{not json"), 0o666); err != nil {
							t.Fatal(err)
						}
					}
				}
				if err := cn.GitCommit("alice", "More", cn.Cfg.Data); err != nil {
					t.Fatal(err)
				}
				if locked != "" {
					if err := os.Chmod(locked, 0o555); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
				}
				said[where] = fmt.Sprint(d.do(cn, note))
				old := map[string]string{"rename": "[[x]]", "folder move": "[[f/p]]", "append": "[[" + note + "]]"}[d.name]
				var tasks string
				_ = filepath.WalkDir(filepath.Join(cn.Cfg.Data, "spaces/~/bob/_tasks"), func(p string, e fs.DirEntry, err error) error {
					if err == nil && e.Name() == "tasks.json" {
						tasks += storeFile(t, cn, p)
					}
					return nil
				})
				if where != "~bob" && (!strings.Contains(tasks, "See [[") || strings.Contains(tasks, old)) {
					t.Errorf("%s, a %s failing in %q: bob's own task kept its link", d.name, kind, where)
				}
			}
			if said[""] != "<nil>" || said["~alice"] != "<nil>" {
				t.Errorf("%s, a %s: bob is told %q where nothing fails, %q where alice's fails", d.name, kind, said[""], said["~alice"])
			}
			if !strings.Contains(said["~bob"], "not every link to it could be re-pointed") {
				t.Errorf("%s, a %s: bob is told of his own: %q", d.name, kind, said["~bob"])
			}
		}
	}
}

// A page that moves to another space shows the lists it showed where
// every reader of its new place sees them: its embeds' plain names that
// named a list of the space it leaves become that list's address (dev/todo
// in alice's own space, main/todo in dev); a name no list had, an address
// with its space, a link and code stay. Moved where some readers don't see
// the space it left (dev's page and alice's own into the main space), a
// plain name stays plain: Zonewiki writes no space's name, nor its list's,
// on a page read by people outside it. One page's move, a folder's and
// one out of a personal space alike.
func TestAMovedPageKeepsItsLists(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	mustList(t, cn, "alice", "todo", false)
	mustList(t, cn, "alice", "jam", true)
	for _, name := range []string{"todo", "board"} {
		if _, err := cn.CreateListOp(alice, name, false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	}
	plan := "# Plan\n\n[[tasks: list=todo]] [[tasks: list=Board view=open]] [[tasks: list=gone]] [[tasks: list=main/todo]]\n\n" +
		"[go](/tasks?list=todo) `[[tasks: list=todo]]`\n"
	moveWriteFiles(t, cn, "Pages", "spaces/dev/plan.md", plan, "spaces/dev/out.md", plan, "notes/a.md", "# A\n\n[[tasks: list=todo]]\n",
		"spaces/~/alice/mine.md", "# Mine\n\n[[tasks: list=jam]] [[tasks: list=todo]]\n")
	for _, m := range [][2]string{{"spaces/dev/plan", "spaces/~/alice/plan"}, {"spaces/dev/out", "out"}, {"spaces/~/alice/mine", "mine"}} {
		if _, _, err := cn.RenamePageOp(alice, m[0], m[1], "", yesTo(cn, alice, m[0], m[1])); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, err := cn.MoveFolderOp(alice, "notes", "spaces/dev/notes", "", folderYes(cn, alice, "notes", "spaces/dev/notes")); err != nil {
		t.Fatal(err)
	}
	for slug, want := range map[string]string{
		"spaces/~/alice/plan.md": "# Plan\n\n[[tasks: list=dev/todo]] [[tasks: list=dev/board view=open]] [[tasks: list=gone]] [[tasks: list=main/todo]]\n\n" +
			"[go](/tasks?list=todo) `[[tasks: list=todo]]`\n",
		"out.md":                plan,
		"mine.md":               "# Mine\n\n[[tasks: list=jam]] [[tasks: list=todo]]\n",
		"spaces/dev/notes/a.md": "# A\n\n[[tasks: list=main/todo]]\n",
	} {
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, slug)); got != want {
			t.Errorf("%s reads:\n%s", slug, got)
		}
	}
}

// A note's text appended to a page of another space keeps its lists as a
// moved page does: its plain jam, alice's own list, stays plain in the
// main space's page, which others read (private/jam would show each reader
// a list of their own).
func TestAnAppendedNoteKeepsItsLists(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	mustList(t, cn, "alice", "jam", true)
	content := "[[tasks: list=jam]] [[tasks: list=gone]]\n"
	note, err := cn.CreateQuicknote(alice, "Idea", &content, "")
	if err != nil {
		t.Fatal(err)
	}
	moveWriteFiles(t, cn, "Page", "pantry.md", "# Pantry\n")
	if _, _, _, err := cn.AppendQuicknote(alice, note, "pantry", "Jam", ""); err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, "pantry.md")); !strings.Contains(got, "[[tasks: list=jam]] [[tasks: list=gone]]") {
		t.Errorf("the page reads:\n%s", got)
	}
}

// A moved page and an appended note keep their lists through the registry
// of kinds New hands the pages (Kinds: the tasks' two, [[tasks: …]] then
// [[task:…]]): movedText and AppendAsked ask the kinds for the text, each
// with the page's old and new slug (a moved page with the move's pages and
// whether its place follows them), and land what they give; a page that
// stays isn't asked. With the tasks' kinds back, the moved page's plain
// list name becomes the list's address, as TestAMovedPageKeepsItsLists says.
func TestAMovedPageAndANoteKeepTheirListsThroughTheKinds(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	alice := access.AsUser("alice")
	if got := cn.Kinds.Has("[[tasks: list=todo]] [[task:abcd1234]]"); !slices.Equal(got, []string{"tasks", "task"}) {
		t.Fatalf("New's kinds: %v", got)
	}
	if _, err := cn.CreateListOp(alice, "todo", false, false, "dev", ""); err != nil {
		t.Fatal(err)
	}
	text := "# Plan\n\n[[tasks: list=todo]] [Plan](/page/spaces/dev/plan)\n"
	moveWriteFiles(t, cn, "Pages", "spaces/dev/plan.md", text, "spaces/dev/other.md", text, "pantry.md", "# Pantry\n")
	tasksKinds := cn.Kinds
	rec := &kindsRecorder{}
	cn.Kinds = embeds.Of(rec)
	if _, _, err := cn.RenamePageOp(alice, "spaces/dev/plan", "spaces/~/alice/plan", "", yesTo(cn, alice, "spaces/dev/plan", "spaces/~/alice/plan")); err != nil {
		t.Fatal(err)
	}
	content := "[[tasks: list=jam]]\n"
	note, err := cn.CreateQuicknote(alice, "Idea", &content, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := cn.AppendQuicknote(alice, note, "pantry", "Jam", ""); err != nil {
		t.Fatal(err)
	}
	want := []embeds.Move{{Slug: "spaces/dev/plan", NewSlug: "spaces/~/alice/plan", Moves: map[string]string{"spaces/dev/plan": "spaces/~/alice/plan"}, Follows: true},
		{Slug: note, NewSlug: "pantry"}}
	if !reflect.DeepEqual(rec.moves, want) {
		t.Errorf("the kinds were asked for %+v, want %+v", rec.moves, want)
	}
	for slug, want := range map[string]string{"spaces/~/alice/plan.md": "[[tasks: list=todo]] [Plan](/page/spaces/~/alice/plan)" + kindsRecorderMark,
		"pantry.md": "[[tasks: list=jam]]" + kindsRecorderMark} {
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, slug)); !strings.Contains(got, want) {
			t.Errorf("%s reads:\n%s", slug, got)
		}
	}
	cn.Kinds = tasksKinds
	if _, _, err := cn.RenamePageOp(alice, "spaces/dev/other", "spaces/~/alice/other", "", yesTo(cn, alice, "spaces/dev/other", "spaces/~/alice/other")); err != nil {
		t.Fatal(err)
	}
	if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, "spaces/~/alice/other.md")); !strings.Contains(got, "[[tasks: list=dev/todo]]") || strings.Contains(got, kindsRecorderMark) {
		t.Errorf("moved with the tasks' kinds, the page reads:\n%s", got)
	}
}

// kindsRecorder: a kind of embed for TestAMovedPageAndANoteKeepTheirListsThroughTheKinds
// that records each move it is asked to rewrite a text for, and marks the
// text it gives back (kindsRecorderMark).
type kindsRecorder struct{ moves []embeds.Move }

const kindsRecorderMark = "<!-- rewritten by the kinds -->"

func (*kindsRecorder) Name() string { return "recorded" }
func (*kindsRecorder) Pattern() *regexp.Regexp {
	return regexp.MustCompile(`\[\[recorded:([^\]]*)\]\]`)
}
func (*kindsRecorder) Refs(string) []embeds.Ref                { return nil }
func (*kindsRecorder) Words(_ embeds.Site, text string) string { return text }
func (*kindsRecorder) ForReaders() bool                        { return false }
func (*kindsRecorder) Inline() bool                            { return false }
func (k *kindsRecorder) Rewrite(text string, m embeds.Move) string {
	k.moves = append(k.moves, m)
	return strings.TrimRight(text, "\n") + kindsRecorderMark + "\n"
}

// The helpers of the wiki's other test files the moved tests call, copied
// with a *Content: opsWiki and gitOpsWiki (spaceops_test.go), taskFilesOf
// (unlistedlists_test.go), writeWikiFiles (wikifiles_test.go).

// moveGitOpsContent: membersWiki (alice in dev and ops, bob in design,
// carol in dev and disabled, dana an admin in no group, vera a viewer in
// ops) with frank, an editor in no group, and the space garden that alice
// owns and bob writes in, with a page; with git, garden's page committed.
func moveGitOpsContent(t *testing.T) *Content {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := membersWiki(t)
	cn.Settings().Users["frank"] = &people.User{Name: "frank"}
	writeSpace(t, cn, "garden", "title = The garden\nmembers = alice:owns, bob:writes\n")
	cn.Cfg.Caps.History = true
	if store.OpenStore != nil {
		storeLand(t, cn, "alice", "Save", map[string]string{"spaces/garden/beds.md": "# P\n"})
		return cn
	}
	movesPage(t, cn, "spaces/garden/beds.md")
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	if err := cn.GitCommit("alice", "Save", filepath.Join(cn.Cfg.Data, "spaces/garden/beds.md")); err != nil {
		t.Fatal(err)
	}
	return cn
}

// moveTaskFilesOf: TaskFiles.Files of owners, every folder listed.
func moveTaskFilesOf(t *testing.T, cn *Content, owners []access.Owner) []taskfiles.File {
	t.Helper()
	files, err := cn.TaskFiles.Files(owners)
	if err != nil {
		t.Fatal(err)
	}
	return files
}

// moveWriteFiles writes each path's text (path, text, path, text …) into
// the wiki, and commits them when message is given.
func moveWriteFiles(t *testing.T, cn *Content, message string, files ...string) {
	t.Helper()
	if message != "" && store.OpenStore != nil { // landed through the store, which can't commit files on disk
		texts := map[string]string{}
		for i := 0; i+1 < len(files); i += 2 {
			texts[files[i]] = files[i+1]
		}
		storeLand(t, cn, "", message, texts)
		return
	}
	var paths []string
	for i := 0; i+1 < len(files); i += 2 {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(files[i]))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		storeByHand(t, cn, storeRel(cn, p), storeText(files[i+1]))
		paths = append(paths, p)
	}
	if message != "" {
		if err := cn.GitCommit("", message, paths...); err != nil {
			t.Fatal(err)
		}
	}
}

// movesLast: the newest version of rel, a file of cn's wiki, as its
// store's history lists it.
func movesLast(t *testing.T, cn *Content, rel string) history.GitEntry {
	t.Helper()
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), 1)
	if err != nil || len(log) == 0 {
		t.Fatalf("%s's history: %v, %d versions", rel, err, len(log))
	}
	return log[0]
}

// movesNewest: the newest change of cn's wiki as user's Changes list it
// (its files those user sees), from the store's history.
func movesNewest(t *testing.T, cn *Content, user string) history.LogEntry {
	t.Helper()
	entries, err := cn.WikiChanges(access.AsUser(user), history.ChangesOf{}, 1)
	if err != nil || len(entries) == 0 {
		t.Fatalf("%s's newest change: %v, %d listed", user, err, len(entries))
	}
	return entries[0]
}

// movesCommitOf: the newest version user made, and its files (sorted):
// git's show of it, or the store's history as user's Changes list it.
func movesCommitOf(t *testing.T, cn *Content, user string) (string, []string) {
	t.Helper()
	if store.OpenStore == nil {
		sha := strings.TrimSpace(cn.RunGit("log", "-1", "--author="+user, "--format=%H").Stdout)
		got := strings.Fields(cn.RunGit("show", "--no-renames", "--name-only", "--format=", sha).Stdout)
		slices.Sort(got)
		return sha, got
	}
	for _, e := range must(cn.WikiChanges(access.AsUser(user), history.ChangesOf{}, 20)) {
		if e.Author == user {
			return e.Sha, slices.Sorted(slices.Values(e.Files))
		}
	}
	t.Fatalf("no version of %s's", user)
	return "", nil
}

// movesRepoints: how many of the newest n versions are Zonewiki's
// re-pointing of links (in the store's history: no user's, as alice's
// Changes list them; Zonewiki's own versions name no author there).
func movesRepoints(t *testing.T, cn *Content, n int) int {
	t.Helper()
	if store.OpenStore == nil {
		return strings.Count(cn.RunGit("log", "-"+fmt.Sprint(n), "--format=%an|%s").Stdout, "Zonewiki|Re-point")
	}
	count := 0
	for _, e := range must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{}, n)) {
		if (e.Author == "" || e.Author == "Zonewiki") && strings.HasPrefix(e.Msg, "Re-point") {
			count++
		}
	}
	return count
}

// movesPage: a page "# P" at rel in cn's wiki, put there by hand
// (storeByHand: on disk, or through the SQLite store's own handle).
func movesPage(t *testing.T, cn *Content, rel string) {
	t.Helper()
	storeByHand(t, cn, rel, storeText("# P\n"))
}

// movesPutFile: data at rel in cn's wiki, put there by hand.
func movesPutFile(t *testing.T, cn *Content, rel string, data []byte) {
	t.Helper()
	storeByHand(t, cn, rel, storeText(string(data)))
}

// movesWiki: moveWiki, its pages x put by hand in the wiki's store too
// where that isn't the files on disk (the SQLite store).
func movesWiki(t *testing.T) *Content {
	t.Helper()
	cn := moveWiki(t)
	if store.OpenStore != nil {
		for _, f := range []string{"", "spaces/~/alice/", "spaces/dev/", "spaces/ops/", "spaces/far/", "spaces/owned/",
			"spaces/written/", "spaces/twin/", "spaces/nobody/"} {
			movesPage(t, cn, f+"x.md")
		}
	}
	return cn
}

// A move with no page of its own to move (its pairs none: the page went
// before) re-points the links to it all the same: those beside where the
// page is in the move's own landing, every other place's in Zonewiki's
// landing of that place alone; nothing else is written. On either store.
func TestAMoveOfNoPageOnlyRepointsTheLinks(t *testing.T) {
	t.Parallel()
	cn, files := gitMoveWiki(t, "~alice", "dev", "")
	to := filepath.Join(cn.Cfg.Data, "x2.md")
	changed, linkErr, err := cn.MoveWithLinks(access.AsUser("alice"), nil, map[string]string{"x": "x2"}, map[string]string{"x2": to}, "Rename x to x2", "x2", nil)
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
		if got := storeFile(t, cn, path); got != "See [[x2]].\n" {
			t.Errorf("%q's page: %q", place, got)
		}
		want := "|Re-point links to x2" // Zonewiki's, in a place apart
		if place == "" {
			want = "alice|Rename x to x2" // beside where the page is: the move's own landing
		}
		if e := movesLast(t, cn, storeRel(cn, path)); e.Author+"|"+e.Msg != want && "Zonewiki"+want != e.Author+"|"+e.Msg {
			t.Errorf("%q's page's newest version: %s|%s, want %s", place, e.Author, e.Msg, want)
		}
	}
	if storeFile(t, cn, filepath.Join(cn.Cfg.Data, "x.md")) != "# P\n" || storeFile(t, cn, to) != "" {
		t.Error("a page moved, or one made, by a move of none")
	}
}
