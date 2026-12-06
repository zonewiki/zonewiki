package wiki

// Who may move a page to another space, and what the move asks first
// (docs/spec/users.md, Who may move a page to another space): whoever
// writes in the space the page leaves and in the one it enters, asked
// first whenever the two differ; no further rule for a move to fewer
// people, an admin's too.

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// moveWiki: alice in dev and ops, carol in dev, bob in ops and far, erin
// in none, dana an admin in none, vera a viewer in dev; the spaces dev
// (@dev), ops (@ops: overlapping dev), far (@far: disjoint from dev),
// owned (alice:owns, no one else), written (alice:writes, carol:owns),
// twin (@dev again, titled "Twin team"); spaces/nobody has no file. A page
// x in each, and one in alice's personal space and in the main space.
func moveWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:dev,ops", "carol:dev", "bob:ops,far", "erin", "dana", "vera:dev")
	wk.Settings().Users["dana"].Role = RoleAdmin
	wk.Settings().Users["vera"].Role = RoleViewer
	writeSpace(t, wk, "owned", "members = alice:owns\n")
	writeSpace(t, wk, "written", "members = alice:writes, carol:owns\n")
	writeSpace(t, wk, "twin", "title = Twin team\nmembers = @dev:owns\n")
	for _, f := range []string{"", "spaces/~/alice/", "spaces/dev/", "spaces/ops/", "spaces/far/", "spaces/owned/",
		"spaces/written/", "spaces/twin/", "spaces/nobody/"} {
		writeTestPage(t, wk, f+"x.md")
	}
	return wk
}

// yesTo: the door's yes to what moving the page slug to newSlug asks of
// user now (AskError.Digest; "" where it asks none).
func yesTo(wk *Wiki, user Asker, slug, newSlug string) string {
	_, _, err := wk.CheckRename(user, slug, newSlug, "")
	return digestOf(err)
}

// folderYes: the same of moving folder to newFolder.
func folderYes(wk *Wiki, user Asker, folder, newFolder string) string {
	_, err := wk.CheckFolderMove(user, folder, newFolder, "")
	return digestOf(err)
}

func digestOf(err error) string {
	var ask *AskError
	if errors.As(err, &ask) {
		return ask.Digest()
	}
	return ""
}

// asked: the move was held for its question, which is returned.
func asked(err error) (string, bool) {
	var ask *AskError
	if errors.As(err, &ask) {
		return ask.Text(), true
	}
	return "", false
}

// Over the pairs of places, as alice: a move inside one asks nothing; a
// move between two she writes in asks, whichever way it goes (to fewer
// people too), and goes once asked; one to or from where she doesn't
// write (another's space, no one's) is refused, asked or not, the same
// as a move to a space that isn't there, or of a page that isn't.
func TestAMoveBetweenSpacesIsAskedOfWhoWritesInBoth(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	alice := AsUser("alice")
	mine := []string{"", "spaces/~/alice/", "spaces/dev/", "spaces/ops/", "spaces/owned/", "spaces/written/", "spaces/twin/"}
	for _, from := range mine {
		for _, to := range mine {
			_, _, err := wk.CheckRename(alice, from+"x", to+"y", "")
			q, ok := asked(err)
			switch {
			case from == to && err != nil:
				t.Errorf("%sx → %sy, inside one space: %v", from, to, err)
			case from != to && (!ok || q == ""):
				t.Errorf("%sx → %sy, between two: %v, not asked", from, to, err)
			}
			if _, _, err := wk.CheckRename(alice, from+"x", to+"y", yesTo(wk, alice, from+"x", to+"y")); err != nil {
				t.Errorf("%sx → %sy, asked: %v", from, to, err)
			}
		}
	}
	notThere := func(err error, name string) string { return strings.ReplaceAll(err.Error(), name, "NAME") }
	for _, from := range mine {
		_, _, gone := wk.CheckRename(alice, from+"x", "spaces/gone/y", yesTo(wk, alice, from+"x", "spaces/gone/y"))
		for _, to := range []string{"spaces/far/", "spaces/nobody/", "spaces/~/bob/"} {
			_, _, err := wk.CheckRename(alice, from+"x", to+"y", yesTo(wk, alice, from+"x", to+"y"))
			if _, ok := asked(err); err == nil || ok {
				t.Errorf("%sx → %sy: %v", from, to, err)
				continue
			}
			if name := strings.Split(to, "/")[1]; !strings.HasPrefix(name, "~") && notThere(err, name) != notThere(gone, "gone") {
				t.Errorf("%sx → %sy says what is there: %q, not %q", from, to, err, gone)
			}
		}
	}
	_, _, gone := wk.CheckRename(alice, "spaces/gone/x", "y", yesTo(wk, alice, "spaces/gone/x", "y"))
	for _, from := range []string{"spaces/far/", "spaces/nobody/", "spaces/~/bob/"} {
		_, _, err := wk.CheckRename(alice, from+"x", "y", yesTo(wk, alice, from+"x", "y"))
		if err == nil || notThere(err, from) != notThere(gone, "spaces/gone/") {
			t.Errorf("%sx → y: %v, not %v", from, err, gone)
		}
	}
}

// An admin moves as anyone does, where they write on both sides: no more
// (not into a space they aren't in, refused as one that isn't there), and
// no less (out of the main space into their own, asked as anyone is).
// Nor does a page's sharer take it back by a rule of their own: an editor
// moves a page out of the main space into their own as an admin does.
func TestAnAdminHasNoSayOfTheirOwn(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	dana := AsUser("dana")
	_, _, gone := wk.CheckRename(dana, "x", "spaces/gone/x", yesTo(wk, dana, "x", "spaces/gone/x"))
	for _, to := range []string{"spaces/dev/", "spaces/owned/"} {
		_, _, err := wk.CheckRename(dana, "x", to+"x", yesTo(wk, dana, "x", to+"x"))
		if err == nil || strings.ReplaceAll(err.Error(), to, "spaces/gone/") != gone.Error() {
			t.Errorf("dana: x → %sx: %v", to, err)
		}
	}
	for _, who := range []string{"dana", "erin"} {
		_, _, err := wk.CheckRename(AsUser(who), "x", UserFolder(who)+"/x", "")
		if q, ok := asked(err); !ok || !strings.Contains(q, "will no longer see “x”") {
			t.Errorf("%s: x → own: %v", who, err)
		}
		if _, _, err := wk.CheckRename(AsUser(who), "x", UserFolder(who)+"/x", yesTo(wk, AsUser(who), "x", UserFolder(who)+"/x")); err != nil {
			t.Errorf("%s: x → own, asked: %v", who, err)
		}
	}
}

// A viewer and a read-only connection move nothing, asked or not, not
// even inside a space; a connection given only some of its user's spaces
// moves nothing between one it was given and one it wasn't, refused as a
// space or a page that isn't there.
func TestWhoChangesNothingMovesNothing(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	readOnly := AsUser("alice")
	readOnly.ReadOnly = true
	for _, who := range []Asker{AsUser("vera"), readOnly} {
		for _, m := range [][2]string{{"spaces/dev/x", "spaces/dev/y"}, {"spaces/dev/x", "y"}, {"x", "spaces/dev/y"}} {
			if _, _, err := wk.CheckRename(who, m[0], m[1], yesTo(wk, who, m[0], m[1])); err == nil {
				t.Errorf("%s (read-only %v): %s → %s", who.Name, who.ReadOnly, m[0], m[1])
			}
		}
	}
	onlyDev := AsUser("alice")
	onlyDev.NoPrivate, onlyDev.OnlySpaces, onlyDev.Spaces = true, true, []string{"dev", "main"}
	_, _, err := wk.CheckRename(onlyDev, "spaces/dev/x", "spaces/ops/x", yesTo(wk, onlyDev, "spaces/dev/x", "spaces/ops/x"))
	_, _, gone := wk.CheckRename(onlyDev, "spaces/dev/x", "spaces/gone/x", yesTo(wk, onlyDev, "spaces/dev/x", "spaces/gone/x"))
	if err == nil || strings.ReplaceAll(err.Error(), "ops", "gone") != gone.Error() {
		t.Errorf("dev → ops, given dev alone: %v, not %v", err, gone)
	}
	_, _, err = wk.CheckRename(onlyDev, "spaces/ops/x", "spaces/dev/y", yesTo(wk, onlyDev, "spaces/ops/x", "spaces/dev/y"))
	_, _, gone = wk.CheckRename(onlyDev, "spaces/gone/x", "spaces/dev/y", yesTo(wk, onlyDev, "spaces/gone/x", "spaces/dev/y"))
	if err == nil || strings.ReplaceAll(err.Error(), "ops", "gone") != gone.Error() {
		t.Errorf("ops → dev, given dev alone: %v, not %v", err, gone)
	}
	for _, to := range []string{"spaces/~/alice/x", "spaces/far/x"} { // given the main space too, which is no other space
		if _, _, err := wk.CheckRename(onlyDev, "spaces/dev/x", to, yesTo(wk, onlyDev, "spaces/dev/x", to)); err == nil {
			t.Errorf("dev → %s, given dev alone", to)
		}
	}
	if _, _, err := wk.CheckRename(onlyDev, "spaces/dev/x", "spaces/dev/y", ""); err != nil {
		t.Errorf("inside dev, given dev: %v", err)
	}
}

// A folder moved into or out of a space its mover reads alone is refused
// as that space refuses them (ReadOnlyWhy), not as a space they aren't in;
// to one who isn't in it the refusal stays what a space that isn't there
// answers.
func TestAFolderMoveTellsWhoReadsThatTheyReadAlone(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	writeSpace(t, wk, "read", "members = alice:owns, bob:reads\n")
	writeTestPage(t, wk, "f/a.md")
	writeTestPage(t, wk, "spaces/read/f/a.md")
	bob := AsUser("bob")
	want := wk.ReadOnlyWhy(bob, "spaces/read/f/a").String()
	for _, m := range [][2]string{{"f", "spaces/read/f"}, {"spaces/read/f", "g"}} {
		if _, err := wk.CheckFolderMove(bob, m[0], m[1], folderYes(wk, bob, m[0], m[1])); err == nil || err.Error() != want {
			t.Errorf("bob, who reads read: %s → %s: %v, not %q", m[0], m[1], err, want)
		}
	}
	erin := AsUser("erin")
	_, err := wk.CheckFolderMove(erin, "f", "spaces/read/f", folderYes(wk, erin, "f", "spaces/read/f"))
	_, gone := wk.CheckFolderMove(erin, "f", "spaces/gone/f", folderYes(wk, erin, "f", "spaces/gone/f"))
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
	wk := moveWiki(t)
	alice := AsUser("alice")
	ask := func(from, to string) string {
		t.Helper()
		_, _, err := wk.CheckRename(alice, from, to, "")
		q, ok := asked(err)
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
	writeTestPage(t, wk, "spaces/dev/f/a.md")
	writeTestPage(t, wk, "spaces/dev/f/b.md")
	_, err := wk.CheckFolderMove(alice, "spaces/dev/f", "f", "")
	if q, ok := asked(err); !ok || !strings.HasPrefix(q, "“spaces/dev/f/a”") && !strings.Contains(q, "2 pages (spaces/dev/f/a …)") {
		t.Errorf("a folder: %v", err)
	}
	if _, err := wk.CheckFolderMove(alice, "spaces/dev/f", "f", folderYes(wk, alice, "spaces/dev/f", "f")); err != nil {
		t.Errorf("a folder, asked: %v", err)
	}
	// The wiki's guide by its own words, not as nobody's.
	_, _, err = wk.CheckRename(AsUser("dana"), "x", "AGENTS", "")
	if q, ok := asked(err); !ok || !strings.Contains(q, "moves to the wiki's guide, written by admins, and the same people see it there: every user reads it") {
		t.Errorf("an admin's x → AGENTS: %v", err)
	}
	for i := range 9 {
		wk.Settings().Users["user"+string(rune('a'+i))] = &User{Name: "user" + string(rune('a'+i))}
	}
	if got := ask("x", "spaces/~/alice/y"); !strings.HasPrefix(got, "14 people will no longer see “x”") {
		t.Errorf("many: %q", got)
	}
}

// A folder whose pages land in different spaces (a main-space folder
// holding dev/ and ops/, moved to spaces) is asked once, naming each space
// with its own pages and who loses them there; one yes moves them all.
func TestAFolderMovedIntoSeveralSpacesNamesEach(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	writeTestPage(t, wk, "foo/dev/a.md")
	writeTestPage(t, wk, "foo/dev/b.md")
	writeTestPage(t, wk, "foo/ops/c.md")
	alice := AsUser("alice")
	_, err := wk.CheckFolderMove(alice, "foo", "spaces", "")
	q, ok := asked(err)
	if !ok {
		t.Fatalf("foo → spaces: %v, not asked", err)
	}
	for _, want := range []string{"bob, dana and erin will no longer see 2 pages (foo/dev/a …), moved out of the main space: in dev, @dev sees it.",
		"carol, dana, erin and vera will no longer see “foo/ops/c”, moved out of the main space: in ops, @ops sees it."} {
		if !strings.Contains(q, want) {
			t.Errorf("foo → spaces: %q, not %q", q, want)
		}
	}
	if _, err := wk.CheckFolderMove(alice, "foo", "spaces", folderYes(wk, alice, "foo", "spaces")); err != nil {
		t.Errorf("foo → spaces, asked: %v", err)
	}
}

// A guide is written only by who may write it, so a page goes to a
// guide's name, leaves one or makes a folder of guides move only by them:
// an editor renames neither the wiki's guide nor a page to AGENTS.md in
// the main space (its owners', the admins') or in a made space she doesn't
// own, nor moves a folder of the main space that holds a guide; in a space
// she owns she does, asked first between spaces, and an admin, an owner of
// the main space, moves its folder with a guide into a space she owns.
func TestAMoveKeepsAGuidesRule(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	writeTestPage(t, wk, GuideSlug+".md")
	writeTestPage(t, wk, "docs/AGENTS.md")
	writeTestPage(t, wk, "docs/a.md")
	alice := AsUser("alice")
	for _, m := range [][2]string{{GuideSlug, "old-guide"}, {"x", "AGENTS"}, {"x", "notes/CLAUDE"}, {"spaces/dev/x", "spaces/dev/AGENTS"},
		{"spaces/~/alice/x", "AGENTS"}, {"docs/AGENTS", "spaces/~/alice/AGENTS"}, {"x", "spaces/dev/AGENTS"}} {
		if _, _, err := wk.CheckRename(alice, m[0], m[1], yesTo(wk, alice, m[0], m[1])); err == nil {
			t.Errorf("alice: %s → %s", m[0], m[1])
		}
	}
	if _, err := wk.CheckFolderMove(alice, "docs", "spaces/owned/docs", folderYes(wk, alice, "docs", "spaces/owned/docs")); err == nil {
		t.Error("alice moved a folder with the main space's guide")
	}
	// Her own personal space's guide is hers alone, and a space she owns hers to write.
	if _, _, err := wk.CheckRename(alice, "spaces/~/alice/x", "spaces/~/alice/AGENTS", ""); err != nil {
		t.Errorf("alice: her own guide: %v", err)
	}
	if _, _, err := wk.CheckRename(alice, "x", "spaces/owned/AGENTS", ""); err == nil {
		t.Error("a guide made in owned unasked")
	} else if _, ok := asked(err); !ok {
		t.Errorf("alice: x → spaces/owned/AGENTS: %v", err)
	}
	wk.Settings().Users["alice"].Role = RoleAdmin
	if _, err := wk.CheckFolderMove(alice, "docs", "spaces/owned/docs", folderYes(wk, alice, "docs", "spaces/owned/docs")); err != nil {
		t.Errorf("an admin's folder with the main space's guide, into a space she owns: %v", err)
	}
	if _, _, err := wk.CheckRename(alice, "x", "spaces/dev/AGENTS", yesTo(wk, alice, "x", "spaces/dev/AGENTS")); err == nil {
		t.Error("an admin made a guide in a space she doesn't own")
	}
}

// A folder of spaces the mover isn't in (spaces/ itself, with pages they
// don't see) is refused without saying what is in it; a folder of a space
// they aren't in as one that isn't there.
func TestAFolderMoveSaysNothingOfWhatItDoesntSee(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	erin := AsUser("erin")
	_, gone := wk.CheckFolderMove(erin, "spaces/gone", "f", folderYes(wk, erin, "spaces/gone", "f"))
	for _, f := range []string{"spaces/far", "spaces/nobody", "spaces/~/alice"} {
		_, err := wk.CheckFolderMove(erin, f, "f", folderYes(wk, erin, f, "f"))
		if err == nil || strings.ReplaceAll(err.Error(), f, "spaces/gone") != gone.Error() {
			t.Errorf("erin moves %s: %v, not %v", f, err, gone)
		}
	}
	if _, err := wk.CheckFolderMove(AsUser("alice"), "spaces", "f", folderYes(wk, AsUser("alice"), "spaces", "f")); err == nil {
		t.Error("alice moved spaces/ itself, with others' pages in it")
	}
}

// A main space everyone isn't in (alice and carol): who isn't in it moves
// nothing into it or out of it, and is told nothing of who is; who is moves
// asked first, the question naming its list as written and its people.
func TestAMoveToAndFromANarrowedMainSpace(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	writeSpace(t, wk, mainSpaceFile, "members = alice, carol:owns\n")
	erin := AsUser("erin")
	_, _, err := wk.CheckRename(erin, "spaces/~/erin/x", "y", yesTo(wk, erin, "spaces/~/erin/x", "y"))
	if err == nil || strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "carol") {
		t.Errorf("erin into the main space: %v", err)
	}
	writeTestPage(t, wk, "spaces/~/erin/x.md")
	if _, _, err := wk.CheckRename(erin, "spaces/~/erin/x", "y", yesTo(wk, erin, "spaces/~/erin/x", "y")); err == nil {
		t.Error("erin moved a page into a main space she isn't in")
	}
	_, _, err = wk.CheckRename(erin, "x", "spaces/~/erin/y", yesTo(wk, erin, "x", "spaces/~/erin/y"))
	_, _, gone := wk.CheckRename(erin, "gone", "spaces/~/erin/y", yesTo(wk, erin, "gone", "spaces/~/erin/y"))
	if err == nil || strings.ReplaceAll(err.Error(), `"x"`, `"gone"`) != gone.Error() {
		t.Errorf("erin out of the main space: %v, not %v", err, gone)
	}
	alice := AsUser("alice")
	for _, c := range []struct{ from, to, want string }{
		{"x", "spaces/dev/y", "“x” will be seen by @dev (dev). Now alice and carol see it. New to it: vera."},
		{"spaces/dev/x", "y", "vera will no longer see “spaces/dev/x”, moved out of dev: in the main space, alice and carol see it."},
		{"x", "spaces/ops/y", "carol will no longer see “x”, moved out of the main space, and bob will: in ops, @ops sees it."},
	} {
		_, _, err := wk.CheckRename(alice, c.from, c.to, "")
		if q, _ := asked(err); !strings.HasPrefix(q, c.want) {
			t.Errorf("%s → %s: %v, not %q", c.from, c.to, err, c.want)
		}
	}
	writeSpace(t, wk, mainSpaceFile, "title = Handbook\nmembers = alice, carol:owns\n")
	_, _, err = wk.CheckRename(alice, "spaces/dev/x", "y", "")
	if q, _ := asked(err); !strings.Contains(q, "in Handbook, alice and carol see it.") {
		t.Errorf("a titled main space: %v", err)
	}
}

// A yes is to the question it answers: a page put into the folder after
// it was asked, landing in a space the question never named, makes the
// old yes ask again, with the new question; its yes moves them all.
func TestAYesCoversOnlyTheFolderAsked(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	writeTestPage(t, wk, "foo/dev/a.md")
	alice := AsUser("alice")
	yes := folderYes(wk, alice, "foo", "spaces")
	if yes == "" {
		t.Fatal("foo → spaces: not asked")
	}
	writeTestPage(t, wk, "foo/ops/secret.md")
	_, err := wk.CheckFolderMove(alice, "foo", "spaces", yes)
	q, ok := asked(err)
	if !ok || !strings.Contains(q, "“foo/ops/secret”") {
		t.Fatalf("the old yes, a page added since: %v, not asked again", err)
	}
	if _, err := wk.CheckFolderMove(alice, "foo", "spaces", folderYes(wk, alice, "foo", "spaces")); err != nil {
		t.Errorf("the yes to the new question: %v", err)
	}
}

// The same of a page whose space's member list changes between the
// question and the yes: asked again, with who loses it now.
func TestAYesGoesStaleWithTheList(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	alice := AsUser("alice")
	yes := yesTo(wk, alice, "x", "spaces/owned/y")
	if yes == "" {
		t.Fatal("x → owned: not asked")
	}
	writeSpace(t, wk, "owned", "members = alice:owns, bob:writes\n")
	_, _, err := wk.CheckRename(alice, "x", "spaces/owned/y", yes)
	if q, ok := asked(err); !ok || !strings.HasPrefix(q, "carol, dana, erin and vera will no longer see") {
		t.Fatalf("the old yes, the list changed: %v, not asked again", err)
	}
	if _, _, err := wk.CheckRename(alice, "x", "spaces/owned/y", yesTo(wk, alice, "x", "spaces/owned/y")); err != nil {
		t.Errorf("the yes to the new question: %v", err)
	}
}

// Each sentence of a folder's question names the space its pages leave,
// so pages leaving two spaces for one are told apart: a page the wiki's
// guide pulls in leaves the guide, said as what it is.
func TestEachSentenceNamesTheSpaceItsPagesLeave(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	alice := AsUser("alice")
	wk.Settings().Users["alice"].Role = RoleAdmin
	if err := os.WriteFile(filepath.Join(wk.Cfg.Data, GuideSlug+".md"), []byte("# Guide\n\n@docs/rules.md\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, wk, "docs/rules.md")
	writeTestPage(t, wk, "docs/other.md")
	_, err := wk.CheckFolderMove(alice, "docs", "spaces/dev/docs", "")
	q, _ := asked(err)
	for _, want := range []string{"bob, dana and erin will no longer see “docs/other”, moved out of the main space: in dev, @dev sees it.",
		"bob, dana and erin will no longer see “docs/rules”, moved out of the wiki's guide, written by admins: in dev, @dev sees it."} {
		if !strings.Contains(q, want) {
			t.Errorf("docs → dev: %q, not %q", q, want)
		}
	}
}

// crowdWiki: alice and u01..u12, u01..u10 in the group crowd (its space
// spaces/crowd); a space big of alice and u01..u09 by name; a page in
// alice's personal space.
func crowdWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := testWiki(t, nil)
	users := []string{"alice"}
	for i := 1; i <= 12; i++ {
		u := fmt.Sprintf("u%02d", i)
		if i <= 10 {
			u += ":crowd"
		}
		users = append(users, u)
	}
	withGroups(t, wk, nil, users...)
	writeSpace(t, wk, "big", "members = alice:owns, u01, u02, u03, u04, u05, u06, u07, u08, u09\n")
	writeTestPage(t, wk, "spaces/~/alice/x.md")
	return wk
}

// More than eight people who gain the page are said by their number: one
// of them swapped for another since the question leaves its text as it
// was, but not its yes, which names who gains the page by name: asked
// again.
func TestAYesGoesStaleWhenOneOfManyIsSwapped(t *testing.T) {
	t.Parallel()
	wk := crowdWiki(t)
	alice := AsUser("alice")
	yes := yesTo(wk, alice, "spaces/~/alice/x", "spaces/big/x")
	if yes == "" {
		t.Fatal("~alice → big: not asked")
	}
	writeSpace(t, wk, "big", "members = alice:owns, u01, u02, u03, u04, u05, u06, u07, u08, u10\n")
	if _, _, err := wk.CheckRename(alice, "spaces/~/alice/x", "spaces/big/x", yes); err == nil {
		t.Error("u09 swapped for u10 since the question: the old yes still moves the page")
	}
	if _, _, err := wk.CheckRename(alice, "spaces/~/alice/x", "spaces/big/x", yesTo(wk, alice, "spaces/~/alice/x", "spaces/big/x")); err != nil {
		t.Errorf("the yes to the new question: %v", err)
	}
}

// The same of one of a group's many members, the space's list unchanged.
func TestAYesGoesStaleWhenAGroupsMemberIsSwapped(t *testing.T) {
	t.Parallel()
	wk := crowdWiki(t)
	alice := AsUser("alice")
	wk.Settings().Users["alice"].Groups = []string{"crowd"}
	wk.Settings().JoinGroups()
	yes := yesTo(wk, alice, "spaces/~/alice/x", "spaces/crowd/x")
	if yes == "" {
		t.Fatal("~alice → crowd: not asked")
	}
	s := wk.Settings()
	s.Users["u10"].Groups, s.Users["u11"].Groups = nil, []string{"crowd"}
	s.JoinGroups()
	if _, _, err := wk.CheckRename(alice, "spaces/~/alice/x", "spaces/crowd/x", yes); err == nil {
		t.Error("u10 swapped for u11 in crowd since the question: the old yes still moves the page")
	}
}

// A folder's question names its first page and how many: a page taken
// out and another put in since leaves its text as it was, but not its
// yes, which covers every page by name: asked again.
func TestAFolderYesGoesStaleWhenAPageIsSwapped(t *testing.T) {
	t.Parallel()
	wk := crowdWiki(t)
	alice := AsUser("alice")
	for _, p := range []string{"a", "b", "c"} {
		writeTestPage(t, wk, "spaces/~/alice/f/"+p+".md")
	}
	yes := folderYes(wk, alice, "spaces/~/alice/f", "spaces/big/f")
	if yes == "" {
		t.Fatal("~alice/f → big: not asked")
	}
	if err := os.Remove(filepath.Join(wk.Cfg.Data, "spaces/~/alice/f/c.md")); err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, wk, "spaces/~/alice/f/secret.md")
	if _, err := wk.CheckFolderMove(alice, "spaces/~/alice/f", "spaces/big/f", yes); err == nil {
		t.Error("c swapped for secret since the question: the old yes still moves secret")
	}
}

// A role changed on the destination's list (bob writes → owns) changes
// nobody who sees the page, and so not the question's text; its yes was
// to the list with its roles: asked again.
func TestAYesGoesStaleWhenARoleChanges(t *testing.T) {
	t.Parallel()
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice", "bob")
	writeSpace(t, wk, "two", "members = alice:owns, bob:writes\n")
	writeTestPage(t, wk, "spaces/~/alice/x.md")
	alice := AsUser("alice")
	yes := yesTo(wk, alice, "spaces/~/alice/x", "spaces/two/x")
	if yes == "" {
		t.Fatal("~alice → two: not asked")
	}
	writeSpace(t, wk, "two", "members = alice:owns, bob:owns\n")
	if _, _, err := wk.CheckRename(alice, "spaces/~/alice/x", "spaces/two/x", yes); err == nil {
		t.Error("bob writes → owns since the question: the old yes still moves the page")
	}
}

// Share…'s yes, put with its dialog, is the one the move takes.
func TestShareTargetsYesIsTheMovesYes(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	writeTestPage(t, wk, "spaces/dev/y.md")
	alice := AsUser("alice")
	targets := wk.ShareTargets(alice, "spaces/dev/y")
	if len(targets) == 0 {
		t.Fatal("spaces/dev/y: no Share… targets")
	}
	for _, st := range targets {
		if st.Confirm != st.Slug+"#"+yesTo(wk, alice, "spaces/dev/y", st.Slug) {
			t.Errorf("%s: Share…'s yes %q, not the move's", st.Slug, st.Confirm)
		}
	}
}

// linkWiki: moveWiki with a page linking to spaces/dev/x (and to
// spaces/dev/f/a, a page of the folder spaces/dev/f) in dev, ops, far
// (bob's and @far's, which alice isn't in), owned (a space of alice's
// alone), alice's personal space and the main space; returns the pages'
// files by space.
func linkWiki(t *testing.T) (*Wiki, map[string]string) {
	t.Helper()
	wk := moveWiki(t)
	writeTestPage(t, wk, "spaces/dev/f/a.md")
	files := map[string]string{}
	for _, f := range []string{"dev", "ops", "far", "owned", "~alice", ""} {
		rel := "links.md"
		if f != "" {
			rel = AddressedFolder(f) + "/links.md"
		}
		files[f] = filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if err := os.WriteFile(files[f], []byte(linkText), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return wk, files
}

const linkText = "# Links\n\nSee [[spaces/dev/x]], [x](/page/spaces/dev/x) and [[spaces/dev/f/a]].\n"

// followed: which of the pages files has links that changed, by space.
func followed(t *testing.T, files map[string]string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for f, p := range files {
		if fileText(t, p) != linkText {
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
	wk := gitOpsWiki(t)
	writeSpace(t, wk, "shed", "members = alice:owns, bob\n")
	writeSpace(t, wk, "cellar", "members = bob:owns, frank\n")
	const text = "# Notes\n\nSee [[spaces/garden/beds]].\n"
	notes, tools := filepath.Join(wk.Cfg.Data, "spaces/cellar/notes.md"), filepath.Join(wk.Cfg.Data, "spaces/shed/tools.md")
	for _, f := range []string{notes, tools} {
		_ = os.MkdirAll(filepath.Dir(f), 0o777)
		if err := os.WriteFile(f, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := wk.GitCommit("bob", "Save", notes, tools); err != nil {
		t.Fatal(err)
	}
	alice := AsUser("alice")
	changed, _, err := wk.RenamePageOp(alice, "spaces/garden/beds", "spaces/shed/beds", "", yesTo(wk, alice, "spaces/garden/beds", "spaces/shed/beds"))
	if err != nil {
		t.Fatal(err)
	}
	got := fileText(t, notes)
	if got != text {
		t.Errorf("a page of cellar, which alice isn't in, was rewritten:\n%s", got)
	}
	if strings.Contains(got, "shed") {
		t.Errorf("frank, in cellar only, now reads the name of shed")
	}
	if out, _ := exec.Command("git", "-C", wk.Cfg.Data, "log", "-1", "--format=%an", "--", "spaces/cellar/notes.md").Output(); strings.TrimSpace(string(out)) != "bob" {
		t.Errorf("committed into cellar by %s", out)
	}
	if !strings.Contains(fileText(t, tools), "[[spaces/shed/beds]]") {
		t.Errorf("shed's page didn't follow:\n%s", fileText(t, tools))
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
	wk, files := linkWiki(t)
	alice := AsUser("alice")
	if _, _, err := wk.RenamePageOp(alice, "spaces/dev/x", "spaces/ops/y", "", yesTo(wk, alice, "spaces/dev/x", "spaces/ops/y")); err != nil {
		t.Fatal(err)
	}
	if got := followed(t, files); len(got) != 3 || !got["ops"] || !got["~alice"] || !got["owned"] {
		t.Errorf("followed in %v: ops, owned and ~alice alone", got)
	}
	if got := fileText(t, files["ops"]); !strings.Contains(got, "[[spaces/ops/y]]") || !strings.Contains(got, "/page/spaces/ops/y)") {
		t.Errorf("ops's page:\n%s", got)
	}
}

// A move inside one space re-points the links on every page of it, and
// on no other space's but those whose readers all see it: the mover's
// personal one, and owned (alice's alone, who is in dev).
func TestAMoveInsideASpaceRepointsLinksAllOverIt(t *testing.T) {
	t.Parallel()
	wk, files := linkWiki(t)
	writeTestPage(t, wk, "spaces/dev/deep/more.md")
	more := filepath.Join(wk.Cfg.Data, "spaces/dev/deep/more.md")
	if err := os.WriteFile(more, []byte("[[spaces/dev/x]]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := wk.RenamePageOp(AsUser("alice"), "spaces/dev/x", "spaces/dev/z", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := followed(t, files); len(got) != 3 || !got["dev"] || !got["~alice"] || !got["owned"] {
		t.Errorf("followed in %v: dev, owned and ~alice alone", got)
	}
	if got := fileText(t, more); got != "[[spaces/dev/z]]\n" {
		t.Errorf("dev's other page: %q", got)
	}
}

// A folder's move takes the links to its pages along in the space it
// enters, the mover's personal space and owned (whose one member sees
// ops), alone.
func TestAFolderMoveRepointsLinksOnlyInTheSpaceItEnters(t *testing.T) {
	t.Parallel()
	wk, files := linkWiki(t)
	alice := AsUser("alice")
	if _, _, _, err := wk.MoveFolderOp(alice, "spaces/dev/f", "spaces/ops/f", "", folderYes(wk, alice, "spaces/dev/f", "spaces/ops/f")); err != nil {
		t.Fatal(err)
	}
	if got := followed(t, files); len(got) != 3 || !got["ops"] || !got["~alice"] || !got["owned"] {
		t.Errorf("followed in %v: ops, owned and ~alice alone", got)
	}
	if got := fileText(t, files["ops"]); !strings.Contains(got, "[[spaces/ops/f/a]]") {
		t.Errorf("ops's page:\n%s", got)
	}
}

// A note's Move to wiki and its Append to page take the links to it along
// in the space it goes to, ops, and not in dev, far or the main space,
// whose readers don't all see ops.
func TestANotesMoveRepointsLinksOnlyInTheSpaceItGoesTo(t *testing.T) {
	t.Parallel()
	for _, appendIt := range []bool{false, true} {
		wk := moveWiki(t)
		alice := AsUser("alice")
		note := "spaces/~/alice/2026-12-01_10-00-00_idea"
		writeTestPage(t, wk, note+".md")
		text := "# Links\n\nSee [[" + note + "]].\n"
		files := map[string]string{}
		for _, f := range []string{"ops", "far", "dev", ""} {
			rel := "links.md"
			if f != "" {
				rel = AddressedFolder(f) + "/links.md"
			}
			files[f] = filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
			if err := os.WriteFile(files[f], []byte(text), 0o666); err != nil {
				t.Fatal(err)
			}
		}
		var err error
		if appendIt {
			_, _, _, err = wk.AppendQuicknote(alice, note, "spaces/ops/x", "Idea", "")
		} else {
			_, _, err = wk.MoveQuicknote(alice, note, "spaces/ops", "idea", false, "", digestOf(wk.CheckQuicknoteMove(alice, note, "spaces/ops/idea", "")))
		}
		if err != nil {
			t.Fatal(err)
		}
		for f, p := range files {
			if got := fileText(t, p); (got != text) != (f == "ops") {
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
	wk := moveWiki(t)
	alice, bob := AsUser("alice"), AsUser("bob")
	tasks := map[string]*Task{}
	for _, c := range []struct {
		user  Asker
		space string
	}{{alice, "ops"}, {bob, "far"}, {alice, "dev"}} {
		list, err := wk.CreateListOp(c.user, c.space+"work", false, false, c.space, "")
		if err != nil {
			t.Fatal(err)
		}
		tasks[c.space] = newTestTask(t, wk, c.user.Name, "See [[spaces/dev/x]]", false, "list", list)
	}
	if _, _, err := wk.RenamePageOp(alice, "spaces/dev/x", "spaces/ops/y", "", yesTo(wk, alice, "spaces/dev/x", "spaces/ops/y")); err != nil {
		t.Fatal(err)
	}
	for space, task := range tasks {
		got := wk.TaskFiles.Find(task.ID)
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
		wk := moveWiki(t)
		alice := AsUser("alice")
		note, err := wk.CreateQuicknote(alice, "idea", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		text := "See [[" + note + "]].\n"
		other, err := wk.CreateQuicknote(alice, "other", &text, "")
		if err != nil {
			t.Fatal(err)
		}
		if how == "append" {
			_, _, _, err = wk.AppendQuicknote(alice, note, "x", "Idea", "")
		} else {
			_, _, err = wk.MoveQuicknote(alice, note, "notes", "idea", false, "", digestOf(wk.CheckQuicknoteMove(alice, note, "notes/idea", "")))
		}
		if err != nil {
			t.Fatal(err)
		}
		if got := wikiFile(wk, other+".md"); strings.Contains(got, "[["+note+"]]") {
			t.Errorf("%s: her other note still links the note's old name: %q", how, got)
		}
	}
	wk := moveWiki(t)
	alice := AsUser("alice")
	mine := filepath.Join(wk.Cfg.Data, "spaces/~/alice/mine.md")
	if err := os.WriteFile(mine, []byte("See [[x]].\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	task := newTestTask(t, wk, "alice", "See [[x]]", true)
	if _, _, err := wk.RenamePageOp(alice, "x", "y", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, mine); !strings.Contains(got, "[[y]]") {
		t.Errorf("her personal page: %q", got)
	}
	if got := wk.TaskFiles.Find(task.ID); got == nil || got.Title != "See [[y]]" {
		t.Errorf("her own task: %+v", got)
	}
}

// A watch follows a move only for who sees the page where it went: bob
// watches x, which alice moves into dev, where bob isn't; his watch is
// dropped, with what he saw of x and his unread mention on it, under the
// new name and the old. alice's follows.
func TestAWatchFollowsAMoveOnlyForWhoSeesTheNewPlace(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	alice, bob := AsUser("alice"), AsUser("bob")
	wk.SetWatch(bob, "x", true)
	wk.SetWatch(alice, "x", true)
	wk.changeWatches("bob", func(w *Watched) bool {
		if w.Seen == nil {
			w.Seen = map[string]SeenAt{}
		}
		w.Seen["x"] = SeenAt{At: 1}
		if w.Mentions == nil {
			w.Mentions = map[string]PageMention{}
		}
		w.Mentions["x"] = PageMention{}
		return true
	})
	if _, _, err := wk.RenamePageOp(alice, "x", "spaces/dev/x2", "", yesTo(wk, alice, "x", "spaces/dev/x2")); err != nil {
		t.Fatal(err)
	}
	w := wk.WatchesOf("bob")
	if len(w.Watch) != 0 || len(w.Seen) != 0 || len(w.Mentions) != 0 {
		t.Errorf("bob keeps watches %v, seen %v, mentions %v", w.Watch, w.Seen, w.Mentions)
	}
	if _, ok := wk.WatchesOf("alice").Watch["spaces/dev/x2"]; !ok {
		t.Errorf("alice's watch didn't follow: %v", wk.WatchesOf("alice").Watch)
	}
}

// A watch follows a move for who would see the new place once they can
// sign in again: carol, in dev and disabled while alice moves x into dev,
// finds her watch under the new name when she is back (under the old one
// it would watch a page made there later). bob, disabled too and not in
// dev, and dana, an admin dev's list doesn't take in, lose theirs.
func TestAWatchFollowsAMoveForWhoIsDisabledMeanwhile(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	alice := AsUser("alice")
	for _, name := range []string{"carol", "bob", "dana"} {
		wk.SetWatch(AsUser(name), "x", true)
		wk.Settings().Users[name].Disabled = true
	}
	if _, _, err := wk.RenamePageOp(alice, "x", "spaces/dev/x2", "", yesTo(wk, alice, "x", "spaces/dev/x2")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"carol", "bob", "dana"} {
		wk.Settings().Users[name].Disabled = false
	}
	keys := func(name string) string {
		return strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf(name).Watch)), " ")
	}
	if got := keys("carol"); got != "spaces/dev/x2" {
		t.Errorf("carol's watches: %s", got)
	}
	for _, name := range []string{"bob", "dana"} {
		if got := keys(name); got != "" {
			t.Errorf("%s's watches: %s", name, got)
		}
	}
}

// A watcher whose account waits for approval is asked as one approved:
// carol, pending (as the settings file has it, disabled too) while alice
// moves x into dev, finds her watch under the new name once approved; and
// so does she where a test sets pending alone.
func TestAWatchFollowsAMoveForWhoAwaitsApproval(t *testing.T) {
	t.Parallel()
	for _, disabled := range []bool{true, false} {
		wk := moveWiki(t)
		alice := AsUser("alice")
		wk.SetWatch(AsUser("carol"), "x", true)
		u := wk.Settings().Users["carol"]
		u.Pending, u.Disabled = true, disabled
		if _, _, err := wk.RenamePageOp(alice, "x", "spaces/dev/x2", "", yesTo(wk, alice, "x", "spaces/dev/x2")); err != nil {
			t.Fatal(err)
		}
		u.Pending, u.Disabled = false, false
		if got := strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf("carol").Watch)), " "); got != "spaces/dev/x2" {
			t.Errorf("disabled too %v: carol's watches: %s", disabled, got)
		}
	}
}

// An unread mention follows its page as the watch does: carol, named on x,
// still finds it on Updates after alice moves x into dev, under the new
// name; and a page made at x later doesn't take it up.
func TestAMentionFollowsAMove(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	alice, carol := AsUser("alice"), AsUser("carol")
	wk.changeWatches("carol", func(w *Watched) bool {
		w.Mentions = map[string]PageMention{"x": {At: wk.Now().Unix(), By: "alice"}}
		return true
	})
	if _, _, err := wk.RenamePageOp(alice, "x", "spaces/dev/x2", "", yesTo(wk, alice, "x", "spaces/dev/x2")); err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, wk, "x.md")
	var got []string
	for _, m := range wk.MentionsFor(carol) {
		got = append(got, m.Slug)
	}
	if strings.Join(got, " ") != "spaces/dev/x2" {
		t.Errorf("carol's mentions on Updates: %v", got)
	}
}

// A folder's move asks a disabled watcher as if signed in once, not once
// for each key that moved: the settings are copied once for carol, and her
// watches all follow.
func TestAWatchMoveForADisabledWatcherCopiesTheSettingsOnce(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	moves := map[string]string{}
	watch := map[string]int64{}
	for i := range 200 {
		from := fmt.Sprintf("big/p%03d", i)
		moves[from] = fmt.Sprintf("spaces/dev/big/p%03d", i)
		watch[from] = 1
	}
	wk.changeWatches("carol", func(w *Watched) bool { w.Watch = watch; return true })
	wk.Settings().Users["carol"].Disabled = true
	before := wk.signedInCopies.Load()
	wk.WatchesMoved(AsUser("alice"), moves, "big", "spaces/dev/big", false)
	if n := wk.signedInCopies.Load() - before; n != 1 {
		t.Errorf("the settings copied %d times for one disabled watcher", n)
	}
	w := wk.WatchesOf("carol").Watch
	if _, ok := w["spaces/dev/big/p000"]; !ok || len(w) != 200 {
		t.Errorf("carol's watches didn't follow: %d", len(w))
	}
}

// A folder moved to spaces/ itself carries its watch along to spaces/,
// which is no one's place and tells no one anything (what a watch of it
// lists is what its user sees below it); a watch of a folder inside it
// follows only for who sees where it went: alice's of z/dev/ to
// spaces/dev/; bob's (not in dev) is dropped.
func TestAFolderWatchFollowsAMoveToTheSpacesFolder(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	alice, bob := AsUser("alice"), AsUser("bob")
	for _, u := range []Asker{alice, bob} {
		wk.SetWatch(u, "z/", true)
		wk.SetWatch(u, "z/dev/", true)
	}
	wk.WatchesMoved(alice, map[string]string{"z/dev/roadmap": "spaces/dev/roadmap"}, "z", "spaces", false)
	if got := strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf("alice").Watch)), " "); got != "spaces/ spaces/dev/" {
		t.Errorf("alice's watches: %s", got)
	}
	if got := strings.Join(slices.Sorted(maps.Keys(wk.WatchesOf("bob").Watch)), " "); got != "spaces/" {
		t.Errorf("bob's watches: %s", got)
	}
}

// What a move commits first of others' work lies only where it writes:
// a file left uncommitted in cellar, which the rename doesn't touch, stays
// uncommitted (not committed as Zonewiki's in a space alice isn't in).
func TestAMoveCommitsOthersWorkOnlyWhereItWrites(t *testing.T) {
	t.Parallel()
	wk := gitOpsWiki(t)
	writeSpace(t, wk, "shed", "members = alice:owns, bob\n")
	writeSpace(t, wk, "cellar", "members = bob:owns, frank\n")
	writeTestPage(t, wk, "spaces/cellar/draft.md")
	alice := AsUser("alice")
	if _, _, err := wk.RenamePageOp(alice, "spaces/garden/beds", "spaces/shed/beds", "", yesTo(wk, alice, "spaces/garden/beds", "spaces/shed/beds")); err != nil {
		t.Fatal(err)
	}
	left := map[string]bool{}
	for _, f := range wk.GitUncommittedFiles() {
		left[f.Filepath] = true
	}
	if !left["spaces/cellar/draft.md"] {
		t.Error("cellar's uncommitted file was committed by a move that doesn't write there")
	}
}

// placeLinks: a page linking to target in each of the places (a space's
// name, "~user" for a personal one, "" for the main space); returns their
// files by place.
func placeLinks(t *testing.T, wk *Wiki, target string, places ...string) map[string]string {
	t.Helper()
	files := map[string]string{}
	for _, f := range places {
		rel := "links.md"
		if f != "" {
			rel = AddressedFolder(f) + "/links.md"
		}
		files[f] = filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(files[f]), 0o777)
		if err := os.WriteFile(files[f], []byte("See [["+target+"]].\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	return files
}

// followedTo: the places of files whose page now links to target.
func followedTo(t *testing.T, files map[string]string, target string) []string {
	t.Helper()
	var out []string
	for f, p := range files {
		if strings.Contains(fileText(t, p), "[["+target+"]]") {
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
	wk := moveWiki(t)
	files := placeLinks(t, wk, "x", "~alice", "dev", "")
	task := newTestTask(t, wk, "alice", "See [[x]]", true)
	if _, _, err := wk.RenamePageOp(AsUser("bob"), "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := followedTo(t, files, "x2"); !slices.Equal(got, []string{"", "dev", "~alice"}) {
		t.Errorf("followed in %q: the main space, dev and ~alice", got)
	}
	if got := wk.TaskFiles.Find(task.ID); got == nil || got.Title != "See [[x2]]" {
		t.Errorf("her private task: %+v", got)
	}
}

// A move into dev takes the links along in dev and in the personal space
// of a member of dev (carol), not in that of a user who isn't in dev
// (bob), nor in the main space, where not everyone sees dev.
func TestAMoveIntoASpaceRepointsLinksOfItsMembersAlone(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	files := placeLinks(t, wk, "x", "~carol", "~bob", "dev", "ops", "")
	alice := AsUser("alice")
	if _, _, err := wk.RenamePageOp(alice, "x", "spaces/dev/x2", "", yesTo(wk, alice, "x", "spaces/dev/x2")); err != nil {
		t.Fatal(err)
	}
	if got := followedTo(t, files, "spaces/dev/x2"); !slices.Equal(got, []string{"dev", "~carol"}) {
		t.Errorf("followed in %q: dev and ~carol", got)
	}
}

// A narrowed connection's rename writes nowhere it doesn't reach: alice's,
// given the main space and dev but not her private place, re-points the
// links of the main space and of dev, not of her own personal space, nor
// of carol's, nor of ops, which alice is in but wasn't given.
func TestANarrowedMoveWritesNowhereItDoesntReach(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	files := placeLinks(t, wk, "x", "~alice", "~carol", "dev", "ops", "")
	narrowed := Asker{Name: "alice", NoPrivate: true}.WithSpaces([]string{"main", "dev"})
	if _, _, err := wk.RenamePageOp(narrowed, "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := followedTo(t, files, "x2"); !slices.Equal(got, []string{"", "dev"}) {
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
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := moveWiki(t)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	newTestTask(t, wk, "alice", "See [[x]]", true)
	if r := wk.RunGit("status", "--porcelain"); r.Stdout != "" {
		t.Fatalf("not all committed: %s", r.Stdout)
	}
	files := placeLinks(t, wk, "x", "~alice")
	other := filepath.Join(wk.Cfg.Data, "spaces/~/alice/other.md")
	writeTestPage(t, wk, "spaces/~/alice/other.md")
	writeTestPage(t, wk, "spaces/dev/loose.md")
	for _, p := range []string{files["~alice"], other} {
		wk.NoteDraft(p, "alice")
	}
	t.Cleanup(func() { wk.ForgetDrafts("spaces/~/alice/links.md", "spaces/~/alice/other.md") })
	var taskFile string
	for _, f := range wk.TaskFiles.Files(wk.TaskFiles.EveryOwner()) {
		if strings.Contains(fileText(t, f.Path), "See [[x]]") {
			taskFile = f.Path
		}
	}
	if err := os.WriteFile(taskFile, []byte(strings.Replace(fileText(t, taskFile), "See [[x]]", "See [[x]] soon", 1)), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := wk.RenamePageOp(AsUser("bob"), "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, files["~alice"]); !strings.Contains(got, "[[x2]]") {
		t.Fatalf("her page's link didn't follow: %q", got)
	}
	log := wk.RunGit("log", "--format=%an: %s", "--name-only").Stdout
	if !strings.Contains(log, "alice: Save spaces/~/alice/links\n\nspaces/~/alice/links.md") {
		t.Errorf("her draft of the page whose link follows isn't committed first, as hers:\n%s", log)
	}
	if got := strings.TrimSpace(wk.RunGit("log", "--format=%an", "--", taskFile).Stdout); got != "Zonewiki\nalice\nalice" {
		t.Errorf("her task file: by %q, not Zonewiki's re-pointing after her change, committed first, after her task's creation", got)
	}
	left := map[string]bool{}
	for _, f := range wk.GitUncommittedFiles() {
		left[f.Filepath] = true
	}
	if !left["spaces/~/alice/other.md"] || !left["spaces/dev/loose.md"] || len(left) != 2 {
		t.Errorf("left uncommitted: %v; want her other draft and dev's loose file alone", left)
	}
}

// gitMoveWiki: moveWiki with git, a page y beside x, and a link to x on a
// page of each of places (placeLinks), all committed; returns the pages'
// files by place.
func gitMoveWiki(t *testing.T, places ...string) (*Wiki, map[string]string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := moveWiki(t)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, wk, "y.md")
	files := placeLinks(t, wk, "x", places...)
	if err := wk.GitCommit("alice", "The links", wk.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	return wk, files
}

// Bob's undo of his own rename answers alike whether a page he doesn't see
// (alice's personal one) linked to the renamed page or not: her link is
// re-pointed in Zonewiki's commit, not his, which holds nothing hidden
// from him; Zonewiki's he can't undo, as a commit that isn't there.
func TestUndoOfARenameTellsNothingOfHiddenLinks(t *testing.T) {
	t.Parallel()
	wk, _ := gitMoveWiki(t, "~alice")
	bob := AsUser("bob")
	undo := func(sha string) string {
		_, err := wk.UndoChangesOp(bob, []string{sha[:7]}, "", nil)
		if err == nil {
			t.Fatalf("the undo of %s went through", sha)
		}
		return strings.ReplaceAll(err.Error(), sha[:7], "SHA")
	}
	var said []string
	for _, slug := range []string{"y", "x"} {
		if _, _, err := wk.RenamePageOp(bob, slug, slug+"2", "", ""); err != nil {
			t.Fatal(err)
		}
		said = append(said, undo(strings.TrimSpace(wk.RunGit("log", "-1", "--author=bob", "--format=%H").Stdout)))
	}
	if said[0] != said[1] {
		t.Errorf("undo says %q where nothing hidden links, %q where alice's private page does", said[0], said[1])
	}
	if got := wk.RunGit("log", "-2", "--format=%an|%s", "--name-only").Stdout; !strings.Contains(got, "Zonewiki|Re-point links to x2\n\nspaces/~/alice/links.md\n") || !strings.Contains(got, "bob|Rename x to x2") {
		t.Fatalf("the two commits:\n%s", got)
	}
	theirs := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
	if got, none := undo(theirs), undo("0123456789abcdef"); !strings.HasPrefix(got, "No change") || !strings.HasPrefix(none, "No change") {
		t.Errorf("an undo of Zonewiki's commit says %q, of one that isn't there %q", got, none)
	}
}

// In bob's Changes his rename is listed, in sharing mode too, whether or
// not a page he doesn't see linked to it, and Zonewiki's commit that
// re-points alice's link isn't (he sees none of its files); alice sees it,
// with her page alone.
func TestChangesTellNothingOfHiddenLinks(t *testing.T) {
	t.Parallel()
	wk, _ := gitMoveWiki(t, "~alice")
	for _, s := range []string{"y", "x"} {
		if _, _, err := wk.RenamePageOp(AsUser("bob"), s, s+"2", "", ""); err != nil {
			t.Fatal(err)
		}
	}
	msgs := func(user string, sharing bool) string {
		var out []string
		for _, e := range wk.WikiChanges(AsUser(user), ChangesOf{Sharing: sharing}, 10) {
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
	wk, files := gitMoveWiki(t, "dev")
	if err := os.WriteFile(files["dev"], []byte("Secret plan, see [[x]].\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.NoteDraft(files["dev"], "carol")
	t.Cleanup(func() { wk.ForgetDrafts("spaces/dev/links.md") })
	hook := filepath.Join(wk.Cfg.Data, ".git", "hooks", "pre-commit")
	_ = os.MkdirAll(filepath.Dir(hook), 0o777)
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err := wk.RenamePageOp(AsUser("bob"), "x", "x2", "", "")
	if err == nil || strings.Contains(err.Error(), "dev") || strings.Contains(err.Error(), "carol") || !strings.Contains(err.Error(), "nothing was changed") {
		t.Errorf("bob, not in dev, is told: %v", err)
	}
	if !Exists(filepath.Join(wk.Cfg.Data, "x.md")) {
		t.Error("the rename was made")
	}
}

// A main space narrowed to @dev: alice's rename re-points no link in the
// personal space of erin (outside the main space), nor in a removed
// user's leftover folder, nor in a task of erin's; it does in carol's.
func TestANarrowedMainSpaceKeepsOutsidersLinks(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	writeSpace(t, wk, "main", "members = @dev:writes\n")
	files := placeLinks(t, wk, "x", "~erin", "~carol", "~ghost", "far")
	newTestTask(t, wk, "erin", "See [[x]]", true)
	if _, _, err := wk.RenamePageOp(AsUser("alice"), "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := followedTo(t, files, "x2"); !slices.Equal(got, []string{"~carol"}) {
		t.Errorf("followed in %q: ~carol alone", got)
	}
	for _, f := range wk.TaskFiles.Files(wk.TaskFiles.EveryOwner()) {
		if strings.Contains(fileText(t, f.Path), "[[x2]]") {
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
	wk := moveWiki(t)
	writeSpace(t, wk, "main", "members = alice:writes\n")
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, wk, "spaces/~/carol/p.md")
	files := placeLinks(t, wk, "spaces/~/carol/p", "")
	if err := wk.GitCommit("alice", "The links", wk.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	carol := AsUser("carol")
	if Everyone().Sees(wk, carol) {
		t.Fatal("carol sees the main space")
	}
	if err := os.WriteFile(files[""], []byte("Alice's secret, see [[spaces/~/carol/p]].\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := wk.RenamePageOp(carol, "spaces/~/carol/p", "spaces/dev/p", "", yesTo(wk, carol, "spaces/~/carol/p", "spaces/dev/p")); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, files[""]); got != "Alice's secret, see [[spaces/dev/p]].\n" {
		t.Fatalf("the main space's page: %q", got)
	}
	if got := wk.RunGit("log", "--format=%an|%s", "--", "links.md").Stdout; !strings.HasPrefix(got, "Zonewiki|Re-point links to spaces/dev/p\n") || strings.Contains(got, "carol") {
		t.Errorf("the main space's page's commits:\n%s", got)
	}
}

// bob, no admin, renames a main-space page: the wiki's guide's link to it
// stays as it was (the guide is an admin's to write), and no commit, his
// or Zonewiki's, writes the guide; an admin's rename re-points it.
func TestARenameRepointsAGuideOnlyForWhoWritesIt(t *testing.T) {
	t.Parallel()
	wk := moveWiki(t)
	guide := filepath.Join(wk.Cfg.Data, "wiki-guide.md")
	if err := os.WriteFile(guide, []byte("See [[x]].\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if !wk.guidePage("wiki-guide") {
		t.Fatal("not the guide")
	}
	if _, _, err := wk.RenamePageOp(AsUser("bob"), "x", "x2", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, guide); got != "See [[x]].\n" {
		t.Errorf("bob's rename wrote the wiki's guide: %q", got)
	}
	if err := os.WriteFile(guide, []byte("See [[x2]].\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := wk.RenamePageOp(AsUser("dana"), "x2", "x3", "", ""); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, guide); got != "See [[x3]].\n" {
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
	wk, files := gitMoveWiki(t, "~alice")
	dev := filepath.Join(wk.Cfg.Data, "spaces/dev/links.md")
	ops := filepath.Join(wk.Cfg.Data, "spaces/ops/links.md")
	if err := os.WriteFile(dev, []byte("See [[y]] and [[x]].\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ops, []byte("See [[x]].\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(files["~alice"], []byte("See [[y]] and [[x]].\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wk.GitCommit("alice", "More links", dev, ops, files["~alice"]); err != nil {
		t.Fatal(err)
	}
	alice, carol := AsUser("alice"), AsUser("carol")
	var said []string
	for _, s := range []string{"y", "x"} {
		if _, _, err := wk.RenamePageOp(alice, s, s+"2", "", ""); err != nil {
			t.Fatal(err)
		}
		sha := strings.TrimSpace(wk.RunGit("log", "-1", "--author=alice", "--format=%H").Stdout)
		if got := strings.Fields(wk.RunGit("show", "--no-renames", "--name-only", "--format=", sha).Stdout); !slices.Equal(got, []string{s + ".md", s + "2.md"}) {
			t.Errorf("alice's rename of %s holds %q", s, got)
		}
		said = append(said, strings.ReplaceAll(wk.CheckUndo(carol, []string{sha[:7]}).Error(), sha[:7], "SHA"))
	}
	if said[0] != said[1] {
		t.Errorf("carol's undo of alice's rename says %q (dev's link) and %q (ops's too)", said[0], said[1])
	}
	if got := wk.RunGit("log", "-3", "--format=%an|%s", "--name-only").Stdout; strings.Count(got, "Zonewiki|Re-point links to x2") != 3 {
		t.Errorf("x's links, a commit per place:\n%s", got)
	}
	var got []string
	for _, e := range wk.WikiChanges(carol, ChangesOf{Sharing: true}, 20) {
		got = append(got, e.Msg)
	}
	if j := strings.Join(got, " | "); !strings.Contains(j, "Rename y to y2") || !strings.Contains(j, "Rename x to x2") || strings.Count(j, "Re-point") != 2 {
		t.Errorf("carol's sharing-mode Changes: %q", j)
	}
}

// gitHook: the wiki's git hook name refuses a commit when script says so.
func gitHook(t *testing.T, wk *Wiki, name, script string) {
	t.Helper()
	hook := filepath.Join(wk.Cfg.Data, ".git", "hooks", name)
	_ = os.MkdirAll(filepath.Dir(hook), 0o777)
	if err := os.WriteFile(hook, []byte("#!/bin/sh\n"+script+"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

// bob's own commit of his rename fails: Zonewiki's commits of the links
// aren't made either, and he is told of his commit.
func TestAFailedMoveCommitMakesNoneOfZonewikis(t *testing.T) {
	t.Parallel()
	wk, _ := gitMoveWiki(t, "~alice")
	gitHook(t, wk, "pre-commit", `[ "$GIT_AUTHOR_NAME" = bob ] && exit 1`)
	_, _, err := wk.RenamePageOp(AsUser("bob"), "x", "x2", "", "")
	if err == nil || !strings.Contains(err.Error(), "not committed") {
		t.Errorf("bob is told: %v", err)
	}
	if got := wk.RunGit("log", "-1", "--format=%an|%s").Stdout; !strings.HasPrefix(got, "alice|The links") {
		t.Errorf("committed after bob's failed commit: %s", got)
	}
}

// Zonewiki's commit of the links fails: bob is told nothing of a place he
// doesn't see (alice's), as where no hidden page linked, and of his own
// personal space that the links there are re-pointed but not committed;
// the links are on disk either way.
func TestAFailedRepointCommitIsToldOnlyWhereTheMoverSees(t *testing.T) {
	t.Parallel()
	said := map[string]string{}
	for _, place := range []string{"", "~alice", "~bob"} {
		var places []string
		if place != "" {
			places = []string{place}
		}
		wk, files := gitMoveWiki(t, places...)
		gitHook(t, wk, "commit-msg", `grep -q "^Re-point" "$1" && exit 1`)
		_, _, err := wk.RenamePageOp(AsUser("bob"), "x", "x2", "", "")
		said[place] = fmt.Sprint(err)
		if place != "" && !strings.Contains(fileText(t, files[place]), "[[x2]]") {
			t.Errorf("the link on %s's page wasn't re-pointed", place)
		}
	}
	if said[""] != "<nil>" || said["~alice"] != "<nil>" {
		t.Errorf("bob is told %q where nothing else links, %q where alice's page does", said[""], said["~alice"])
	}
	if got := said["~bob"]; !strings.Contains(got, "re-pointed on pages you see but not committed yet") || strings.Contains(got, "check_links") {
		t.Errorf("bob is told of his own page: %q", got)
	}
}

// What does go into the mover's commit: the links beside the page where
// it went that they write, for a rename, a folder move and an append
// alike (the note taken away too, though it lies in alice's personal
// space); the links in her personal space and in dev are Zonewiki's.
func TestAMoversCommitHoldsTheLinksBesideThePage(t *testing.T) {
	t.Parallel()
	wk, _ := gitMoveWiki(t)
	alice := AsUser("alice")
	note, err := wk.CreateQuicknote(alice, "idea", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	writeTestPage(t, wk, "f/p.md")
	links := "See [[x]], [[f/p]] and [[" + note + "]].\n"
	for _, rel := range []string{"links.md", "spaces/~/alice/links.md", "spaces/dev/links.md"} {
		path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		_ = os.MkdirAll(filepath.Dir(path), 0o777)
		if err := os.WriteFile(path, []byte(links), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := wk.GitCommit("alice", "More links", wk.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	notePath, _ := wk.WikiRel(wk.SafePath(note))
	steps := []struct {
		name string
		do   func() error
		want []string
	}{
		{"rename", func() error { _, _, err := wk.RenamePageOp(alice, "x", "x2", "", ""); return err },
			[]string{"links.md", "x.md", "x2.md"}},
		{"folder move", func() error { _, _, _, err := wk.MoveFolderOp(alice, "f", "g", "", ""); return err },
			[]string{"f/p.md", "g/p.md", "links.md"}},
		{"append", func() error { _, _, _, err := wk.AppendQuicknote(alice, note, "y", "Idea", ""); return err },
			[]string{"links.md", notePath, "y.md"}},
	}
	for _, s := range steps {
		if err := s.do(); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		sha := strings.TrimSpace(wk.RunGit("log", "-1", "--author=alice", "--format=%H").Stdout)
		got := strings.Fields(wk.RunGit("show", "--no-renames", "--name-only", "--format=", sha).Stdout)
		slices.Sort(got)
		want := slices.Sorted(slices.Values(s.want))
		if !slices.Equal(got, want) {
			t.Errorf("alice's %s holds %q, not %q", s.name, got, want)
		}
		if n := strings.Count(wk.RunGit("log", "-3", "--format=%an|%s").Stdout, "Zonewiki|Re-point"); n != 2 {
			t.Errorf("after alice's %s, %d Re-point commits of Zonewiki's, not 2:\n%s", s.name, n, wk.RunGit("log", "-3", "--format=%an|%s", "--name-only").Stdout)
		}
	}
}

// A page or a task file whose links can't be re-pointed (a folder that
// can't be written, a task file that can't be read) is told to bob only in
// a place he sees, his own personal space, never in alice's, where being
// told would say that a page or a task of hers linked: for a rename, a
// folder move and an append alike, as for nothing failing at all.
func TestALinkThatCantBeRepointedIsToldOnlyWhereTheMoverSees(t *testing.T) {
	t.Parallel()
	type door struct {
		name string
		do   func(wk *Wiki, note string) error
	}
	bob := AsUser("bob")
	doors := []door{
		{"rename", func(wk *Wiki, _ string) error { _, _, err := wk.RenamePageOp(bob, "x", "x2", "", ""); return err }},
		{"folder move", func(wk *Wiki, _ string) error { _, _, _, err := wk.MoveFolderOp(bob, "f", "g", "", ""); return err }},
		{"append", func(wk *Wiki, note string) error {
			_, _, _, err := wk.AppendQuicknote(bob, note, "y", "Idea", "")
			return err
		}},
	}
	for _, kind := range []string{"page", "task"} {
		if kind == "page" && os.Geteuid() == 0 {
			continue // root writes into a read-only folder
		}
		for _, d := range doors {
			said := map[string]string{}
			for _, place := range []string{"", "~alice", "~bob"} {
				wk, _ := gitMoveWiki(t)
				note, err := wk.CreateQuicknote(bob, "idea", nil, "")
				if err != nil {
					t.Fatal(err)
				}
				writeTestPage(t, wk, "f/p.md")
				newTestTask(t, wk, "bob", "See [[x]], [[f/p]] and [["+note+"]]", true)
				var locked string
				if place != "" {
					dir := filepath.Join(wk.Cfg.Data, filepath.FromSlash(AddressedFolder(place)))
					switch kind {
					case "page":
						locked = filepath.Join(dir, "sub")
						_ = os.MkdirAll(locked, 0o777)
						if err := os.WriteFile(filepath.Join(locked, "links.md"), []byte("See [[x]], [[f/p]] and [["+note+"]].\n"), 0o666); err != nil {
							t.Fatal(err)
						}
					case "task":
						_ = os.MkdirAll(filepath.Join(dir, "_tasks"), 0o777)
						if err := os.WriteFile(filepath.Join(dir, "_tasks", "tasks.json"), []byte("{not json"), 0o666); err != nil {
							t.Fatal(err)
						}
					}
				}
				if err := wk.GitCommit("alice", "More", wk.Cfg.Data); err != nil {
					t.Fatal(err)
				}
				if locked != "" {
					if err := os.Chmod(locked, 0o555); err != nil {
						t.Fatal(err)
					}
					t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
				}
				said[place] = fmt.Sprint(d.do(wk, note))
				old := map[string]string{"rename": "[[x]]", "folder move": "[[f/p]]", "append": "[[" + note + "]]"}[d.name]
				var tasks string
				_ = filepath.WalkDir(filepath.Join(wk.Cfg.Data, "spaces/~/bob/_tasks"), func(p string, e fs.DirEntry, err error) error {
					if err == nil && e.Name() == "tasks.json" {
						tasks += fileText(t, p)
					}
					return nil
				})
				if place != "~bob" && (!strings.Contains(tasks, "See [[") || strings.Contains(tasks, old)) {
					t.Errorf("%s, a %s failing in %q: bob's own task kept its link", d.name, kind, place)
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

// moveBackWiki: a wiki with git: alice in dev and ops, carol in dev, bob
// in ops, erin a viewer in ops (who only reads there); ops's folder
// recipes (pasta, soup) moved by alice to dev whole. Returns the move's
// commit.
func moveBackWiki(t *testing.T) (*Wiki, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:dev,ops", "carol:dev", "bob:ops", "erin:ops")
	wk.Settings().Users["erin"].Role = RoleViewer
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	commitText(t, wk, "alice", "spaces/ops/recipes/pasta.md", "# Pasta\n\nBoil it.\n", "Create pasta")
	commitText(t, wk, "alice", "spaces/ops/recipes/soup.md", "# Soup\n\nStir it.\n", "Create soup")
	alice := AsUser("alice")
	if _, _, _, err := wk.MoveFolderOp(alice, "spaces/ops/recipes", "spaces/dev/recipes", "", folderYes(wk, alice, "spaces/ops/recipes", "spaces/dev/recipes")); err != nil {
		t.Fatal(err)
	}
	return wk, headOf(t, wk)
}

// pageText: the page rel's text on disk ("" when it isn't there).
func pageText(wk *Wiki, rel string) string {
	b, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
	return string(b)
}

// A folder moved from ops to dev comes back whole for bob, who writes in
// ops alone: both pages at their old names as they were, in one commit
// of ops's files alone, whose words name nothing of dev; the pages that
// moved stay in dev, apart.
func TestAFolderMoveComesBackWhole(t *testing.T) {
	t.Parallel()
	wk, moved := moveBackWiki(t)
	done, err := wk.RestoreMoveOp(AsUser("bob"), moved[:7], "spaces/ops/recipes/", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(done.Restored, []string{"spaces/ops/recipes/pasta", "spaces/ops/recipes/soup"}) || len(done.Back) > 0 {
		t.Errorf("restored %q, back %q", done.Restored, done.Back)
	}
	if pageText(wk, "spaces/ops/recipes/pasta.md") != "# Pasta\n\nBoil it.\n" || pageText(wk, "spaces/ops/recipes/soup.md") != "# Soup\n\nStir it.\n" {
		t.Error("the pages aren't back as they were")
	}
	if pageText(wk, "spaces/dev/recipes/pasta.md") == "" || pageText(wk, "spaces/dev/recipes/soup.md") == "" {
		t.Error("the pages that moved didn't stay where they went")
	}
	if parent := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD^").Stdout); parent != moved {
		t.Errorf("not one commit after the move: HEAD^ is %s", parent)
	}
	files := strings.Fields(wk.RunGit("show", "--name-only", "--format=", "HEAD").Stdout)
	if !slices.Equal(files, []string{"spaces/ops/recipes/pasta.md", "spaces/ops/recipes/soup.md"}) {
		t.Errorf("the commit holds %q", files)
	}
	msg := wk.RunGit("log", "-1", "--format=%an %B").Stdout
	if !strings.HasPrefix(msg, "bob Restore spaces/ops/recipes/ from before "+moved[:7]) || strings.Contains(msg, "dev") {
		t.Errorf("the commit says %q", msg)
	}
}

// The door refuses alike: a commit that isn't there, a move out of a
// space carol isn't in, the same for erin who only reads it, and for a
// connection of bob's given only dev; and from a folder the move didn't
// leave. Who writes there brings it back.
func TestAMoveComesBackOnlyForWhoWritesWhereItLeft(t *testing.T) {
	t.Parallel()
	wk, moved := moveBackWiki(t)
	none := fmt.Sprint(wk.CheckMoveBack(AsUser("bob"), strings.Repeat("0", 7), ""))
	if !strings.Contains(none, "No move 0000000") {
		t.Fatalf("a commit that isn't there: %s", none)
	}
	narrow := AsUser("bob").WithSpaces([]string{"dev"})
	for name, user := range map[string]Asker{"carol": AsUser("carol"), "erin": AsUser("erin"), "a connection given dev": narrow} {
		err := wk.CheckMoveBack(user, "0000000", "")
		_, err2 := wk.RestoreMoveOp(user, moved[:7], "", "", nil)
		rf, _ := RefusalOf(err2)
		if fmt.Sprint(err) != none || strings.Replace(fmt.Sprint(err2), moved[:7], "0000000", 1) != none || rf == nil || rf.Kind != RefusedNotFound {
			t.Errorf("%s is told %q, of a commit that isn't there %q", name, err2, none)
		}
	}
	if _, err := wk.RestoreMoveOp(AsUser("bob"), moved, "spaces/ops/other", "", nil); err == nil || !strings.Contains(err.Error(), "No move") {
		t.Errorf("a folder the move didn't leave: %v", err)
	}
	if pageText(wk, "spaces/ops/recipes/pasta.md") != "" {
		t.Fatal("a refusal wrote a page")
	}
	if _, err := wk.RestoreMoveOp(AsUser("alice"), moved, "", "", nil); err != nil {
		t.Fatal(err)
	}
}

// A page of other text at an old name stops the whole, named; one back as
// it was (restored by itself from Deleted Pages) is passed by and said;
// a second restore of the whole is refused as unchanged.
func TestAMoveComesBackAroundWhatIsBackAlready(t *testing.T) {
	t.Parallel()
	wk, moved := moveBackWiki(t)
	bob := AsUser("bob")
	commitText(t, wk, "bob", "spaces/ops/recipes/soup.md", "# Soup\n\nA new soup.\n", "Create soup")
	_, err := wk.RestoreMoveOp(bob, moved, "", "", nil)
	if rf, ok := RefusalOf(err); !ok || rf.Kind != RefusedExists || !strings.Contains(err.Error(), "spaces/ops/recipes/soup") {
		t.Errorf("a page at an old name: %v", err)
	}
	if pageText(wk, "spaces/ops/recipes/pasta.md") != "" {
		t.Error("restored in part")
	}
	if _, err := wk.DeletePageOp(bob, "spaces/ops/recipes/soup", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := wk.RestoreDeletedOp(bob, "spaces/ops/recipes/pasta", moved, ""); err != nil {
		t.Fatal(err)
	}
	done, err := wk.RestoreMoveOp(bob, moved, "", "", nil)
	if err != nil || !slices.Equal(done.Restored, []string{"spaces/ops/recipes/soup"}) || !slices.Equal(done.Back, []string{"spaces/ops/recipes/pasta"}) {
		t.Errorf("restored %q, back %q: %v", done.Restored, done.Back, err)
	}
	if pageText(wk, "spaces/ops/recipes/soup.md") != "# Soup\n\nStir it.\n" {
		t.Errorf("soup reads %q", pageText(wk, "spaces/ops/recipes/soup.md"))
	}
	_, err = wk.RestoreMoveOp(bob, moved, "", "", nil)
	if rf, ok := RefusalOf(err); !ok || rf.Kind != RefusedUnchanged {
		t.Errorf("restored twice: %v", err)
	}
}

// Moved back by a move (dev to ops again): the pages are at their old
// names as they were, so the restore of the first move is refused as
// unchanged, and writes nothing over them.
func TestAMoveMovedBackComesBackAsNothing(t *testing.T) {
	t.Parallel()
	wk, moved := moveBackWiki(t)
	alice := AsUser("alice")
	if _, _, _, err := wk.MoveFolderOp(alice, "spaces/dev/recipes", "spaces/ops/recipes", "", folderYes(wk, alice, "spaces/dev/recipes", "spaces/ops/recipes")); err != nil {
		t.Fatal(err)
	}
	head := headOf(t, wk)
	_, err := wk.RestoreMoveOp(AsUser("bob"), moved, "", "", nil)
	if rf, ok := RefusalOf(err); !ok || rf.Kind != RefusedUnchanged || headOf(t, wk) != head {
		t.Errorf("a move moved back: %v", err)
	}
}

// A guide among the pages a move took out, which bob may not write (only
// ops's owners write its guides): the whole restore is refused before
// anything is written, as one that stands in the way is, saying which
// page, so Changes can say why again from the move alone (CheckMoveBack),
// not as a page bob can't change (RefusedReadOnly: a bare 403).
func TestAMoveWithAGuideComesBackForNoOneButWhoWritesIt(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testWiki(t, nil)
	withGroups(t, wk, nil, "alice:dev,ops", "bob:ops")
	writeSpace(t, wk, "ops", "members = alice:owns, bob:writes\n")
	writeSpace(t, wk, "dev", "members = alice:owns\n")
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	commitText(t, wk, "alice", "spaces/ops/recipes/pasta.md", "# Pasta\n\nBoil it.\n", "Create pasta")
	commitText(t, wk, "alice", "spaces/ops/recipes/CLAUDE.md", "# Recipes\n\nMetric units.\n", "Create the guide")
	alice := AsUser("alice")
	if _, _, _, err := wk.MoveFolderOp(alice, "spaces/ops/recipes", "spaces/dev/recipes", "", folderYes(wk, alice, "spaces/ops/recipes", "spaces/dev/recipes")); err != nil {
		t.Fatal(err)
	}
	moved, bob := headOf(t, wk), AsUser("bob")
	if !wk.guideRefused(bob, "spaces/ops/recipes/CLAUDE") {
		t.Fatal("bob writes ops's guides: the test needs one he doesn't")
	}
	_, err := wk.RestoreMoveOp(bob, moved, "", "", nil)
	rf, ok := RefusalOf(err)
	if !ok || rf.Kind == RefusedReadOnly || rf.Kind == RefusedNotFound || !strings.Contains(err.Error(), "spaces/ops/recipes/CLAUDE") {
		t.Errorf("bob's restore over a guide: %v", err)
	}
	if fmt.Sprint(wk.CheckMoveBack(bob, moved, "")) != fmt.Sprint(err) {
		t.Errorf("Changes says %v, the restore %v", wk.CheckMoveBack(bob, moved, ""), err)
	}
	if pageText(wk, "spaces/ops/recipes/pasta.md") != "" || headOf(t, wk) != moved {
		t.Error("restored in part")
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
	wk := importOpWiki(t)
	alice := AsUser("alice")
	mustList(t, wk, "alice", "todo", false)
	mustList(t, wk, "alice", "jam", true)
	for _, name := range []string{"todo", "board"} {
		if _, err := wk.CreateListOp(alice, name, false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	}
	plan := "# Plan\n\n[[tasks: list=todo]] [[tasks: list=Board view=open]] [[tasks: list=gone]] [[tasks: list=main/todo]]\n\n" +
		"[go](/tasks?list=todo) `[[tasks: list=todo]]`\n"
	writeWikiFiles(t, wk, "Pages", "spaces/dev/plan.md", plan, "spaces/dev/out.md", plan, "notes/a.md", "# A\n\n[[tasks: list=todo]]\n",
		"spaces/~/alice/mine.md", "# Mine\n\n[[tasks: list=jam]] [[tasks: list=todo]]\n")
	for _, m := range [][2]string{{"spaces/dev/plan", "spaces/~/alice/plan"}, {"spaces/dev/out", "out"}, {"spaces/~/alice/mine", "mine"}} {
		if _, _, err := wk.RenamePageOp(alice, m[0], m[1], "", yesTo(wk, alice, m[0], m[1])); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, _, err := wk.MoveFolderOp(alice, "notes", "spaces/dev/notes", "", folderYes(wk, alice, "notes", "spaces/dev/notes")); err != nil {
		t.Fatal(err)
	}
	for slug, want := range map[string]string{
		"spaces/~/alice/plan.md": "# Plan\n\n[[tasks: list=dev/todo]] [[tasks: list=dev/board view=open]] [[tasks: list=gone]] [[tasks: list=main/todo]]\n\n" +
			"[go](/tasks?list=todo) `[[tasks: list=todo]]`\n",
		"out.md":                plan,
		"mine.md":               "# Mine\n\n[[tasks: list=jam]] [[tasks: list=todo]]\n",
		"spaces/dev/notes/a.md": "# A\n\n[[tasks: list=main/todo]]\n",
	} {
		if got := fileText(t, filepath.Join(wk.Cfg.Data, slug)); got != want {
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
	wk := importOpWiki(t)
	alice := AsUser("alice")
	mustList(t, wk, "alice", "jam", true)
	content := "[[tasks: list=jam]] [[tasks: list=gone]]\n"
	note, err := wk.CreateQuicknote(alice, "Idea", &content, "")
	if err != nil {
		t.Fatal(err)
	}
	writeWikiFiles(t, wk, "Page", "pantry.md", "# Pantry\n")
	if _, _, _, err := wk.AppendQuicknote(alice, note, "pantry", "Jam", ""); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, filepath.Join(wk.Cfg.Data, "pantry.md")); !strings.Contains(got, "[[tasks: list=jam]] [[tasks: list=gone]]") {
		t.Errorf("the page reads:\n%s", got)
	}
}
