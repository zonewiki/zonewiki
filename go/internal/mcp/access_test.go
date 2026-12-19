package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// An asker that only reads (an assistant's read-only connection) sees what
// its user sees and changes nothing: the permission model says so itself,
// whichever door asks.
func TestAReadOnlyAskerChangesNothing(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"plans": "# Plans\n", layouttest.Own("alice", "diary"): "# Diary\n", layouttest.Own("bob", "own"): "# Own\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	alice, reading := access.AsUser("alice"), asker.Asker{Name: "alice", ReadOnly: true}
	for _, slug := range []string{"plans", layouttest.Own("alice", "diary")} {
		if !wk.Access.CanSee(reading, slug) || !wk.Access.CanWrite(alice, slug) {
			t.Errorf("%s: alice writes it, and reading she sees it", slug)
		}
		if wk.Access.CanWrite(reading, slug) || !wk.Access.ReadOnly(reading, slug) {
			t.Errorf("%s: written by an asker that only reads", slug)
		}
		if why := wk.Access.ReadOnlyWhy(reading, slug).String(); why != wiki.MsgReadOnlyConnection.With().String() {
			t.Errorf("%s: told %q", slug, why)
		}
	}
	if wk.Access.CanSee(reading, layouttest.Own("bob", "own")) {
		t.Error("reading, alice sees bob's page")
	}
	if wk.Access.MayWriteTasks(alice) != nil {
		t.Error("alice may not write tasks")
	}
	if rf, ok := refusal.RefusalOf(wk.Access.MayWriteTasks(reading)); !ok || rf.Kind != refusal.RefusedReadOnly || rf.Text() != wiki.MsgReadOnlyConnection.With().String() {
		t.Errorf("tasks for an asker that only reads: %v", wk.Access.MayWriteTasks(reading))
	}
	if !wk.Access.ChangesNothing(reading) || wk.Access.ChangesNothing(alice) {
		t.Error("ChangesNothing")
	}
	// The operations refuse, not only the doors.
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.Pages.CreatePageOp(ph, reading, "new", "# New\n", ""); err == nil {
			t.Error("a page made by an asker that only reads")
		}
	})
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, _, _, err := wk.Pages.ChangePageOp(ph, reading, "plans", "Update", "", func(string) (string, error) { return "# Changed\n", nil }); err == nil {
			t.Error("a page changed by an asker that only reads")
		}
	})
	if _, err := wk.Tasks.CreateTask(reading, jsonobj.Obj{"title": json.RawMessage(`"x"`)}, "Create task"); err == nil {
		t.Error("a task made by an asker that only reads")
	}
	if _, err := wk.Tasks.ReorderTasks(reading, nil, wiki.OrderPos{At: "top"}, "Reorder tasks"); !wikitest.RefusedWith(err, refusal.RefusedReadOnly) {
		t.Errorf("tasks moved in the manual order by an asker that only reads: %v", err)
	}
	for _, tool := range toolsFor(wk).toolList(reading) {
		if name := tool["name"].(string); writeTool(name) {
			t.Errorf("an asker that only reads is given %s", name)
		}
	}
}

// An assistant reads an upload by the link a page has to it (UploadFile),
// in any form (/uploads/<space>/<file> too): one in a user's folder by its "~", as written or percent-encoded, with
// or without the wiki's address, only for that user; one in a group's
// folder for its members; what lies in private/ or groups/ for no one.
func TestAnUploadIsReadByItsLinkInItsPlace(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	for _, rel := range []string{layouttest.Uploads(layouttest.Own("alice"), "a.png"), layouttest.Uploads(layouttest.Space("dev"), "d.png"), "private/alice/_assets/a.png", "groups/dev/_assets/d.png"} {
		wikitest.WritePage(t, wk, rel)
	}
	for _, c := range []struct {
		user, link string
		ok         bool
	}{
		{"alice", "/spaces/~alice/_assets/a.png", true},
		{"alice", "/spaces/%7Ealice/_assets/a.png", true},
		{"alice", "https://wiki.example.org/spaces/~alice/_assets/a.png", true},
		{"bob", "/spaces/~alice/_assets/a.png", false},
		{"alice", "/spaces/~Alice/_assets/a.png", false},
		{"alice", "/" + layouttest.Uploads(layouttest.Space("alice"), "a.png"), false},
		{"alice", "/" + layouttest.Uploads(layouttest.Space("dev"), "d.png"), true},
		{"bob", "/" + layouttest.Uploads(layouttest.Space("dev"), "d.png"), false},
		{"alice", "/private/alice/_assets/a.png", false},
		{"alice", "/groups/dev/_assets/d.png", false},
		// The same under /uploads/ (6a2), and what no form names.
		{"alice", "/uploads/~alice/a.png", true},
		{"alice", "/uploads/%7Ealice/a.png", true},
		{"alice", "https://wiki.example.org/uploads/~alice/a.png?x=1#y", true},
		{"bob", "/uploads/~alice/a.png", false},
		{"alice", "/uploads/~Alice/a.png", false},
		{"alice", "/uploads/alice/a.png", false},
		{"alice", "/uploads/dev/d.png", true},
		{"bob", "/uploads/dev/d.png", false},
		{"alice", "/uploads/main/d.png", true}, // a name of the main space's, there or not: StatUpload says
		{"alice", "/uploads/main/../dev/d.png", false},
		{"alice", "/uploads/dev/x/d.png", false},
		{"alice", "/uploads/~bob%2F..%2F~alice/a.png", false},
		{"alice", "/uploads/~alice/.git", false},
		{"alice", "/uploads/main/", false},
	} {
		if _, _, ok := toolsFor(wk).UploadFile(c.link, access.AsUser(c.user)); ok != c.ok {
			t.Errorf("%s reads %s: %v", c.user, c.link, ok)
		}
	}
}

// A folder's move is judged by where its pages go, each by the rules a
// page's move has (docs/spec/mcp.md, A folder), never by the target
// folder's own name as a page's: a connection given only the group dev
// moves x/ to spaces, its one page landing in dev's folder, as it moved
// one to groups before spaces/. Nothing lands in spaces/ itself, or in a
// folder there that is no one's or not the connection's; and nothing is
// moved then. private/ and groups/ at the top, where 0.7 kept a user's and
// a group's pages, are main-space folders the connection is given.
func TestAFolderMoveIsJudgedByWhereItsPagesGo(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "bob")
	tl := toolsFor(wk)
	onlyDev := asker.Asker{Name: "alice", NoPrivate: true, OnlySpaces: true, Spaces: []string{"dev", "main"}}
	for _, slug := range []string{"x/dev/a", "y/a", "z/a"} {
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			if err := wk.Pages.CreatePageOp(ph, access.AsUser("alice"), slug, "# A\n", ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	there := func(rel string) bool {
		_, err := wk.Access.PageStore().Stat(context.Background(), strings.TrimSuffix(rel, ".md"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s: %v", rel, err) // a failed look is no answer
		}
		return err == nil
	}
	// Asked first, then told yes with the value the question gave.
	move := func(who asker.Asker, folder, to string) (string, error) {
		call := func(confirm string) (string, error) {
			return writeHeld(tl, (*Tools).renamePageTool, jsonobj.Obj{"slug": json.RawMessage(`"` + folder + `"`),
				"new_slug": json.RawMessage(`"` + to + `"`), "confirm": json.RawMessage(strconv.Quote(confirm))}, "", who)
		}
		got, err := call("")
		if m := regexp.MustCompile(`confirm=("[^"]*")`).FindStringSubmatch(fmt.Sprint(err)); m != nil {
			yes, _ := strconv.Unquote(m[1])
			return call(yes)
		}
		return got, err
	}
	if got, err := move(onlyDev, "x/", "spaces"); err != nil || !there(layouttest.Space("dev", "a.md")) {
		t.Fatalf("x/ to spaces: %q, %v", got, err)
	}
	for _, to := range []string{"spaces", layouttest.Own("ghost"), layouttest.Space("x_y"), layouttest.Space("ops"), layouttest.Own("alice"), layouttest.Own("bob")} {
		if got, err := move(onlyDev, "y/", to); err == nil {
			t.Errorf("y/ to %s: %q", to, got)
		}
		if to == layouttest.Space("ops") || to == layouttest.Own("alice") {
			continue // hers, given her whole
		}
		if got, err := move(access.AsUser("alice"), "y/", to); err == nil {
			t.Errorf("alice moves y/ to %s: %q", to, got)
		}
		if !there("y/a.md") {
			t.Fatalf("y/a moved to %s", to)
		}
	}
	if got, err := move(onlyDev, "z/", "private/alice"); err != nil || !there("private/alice/a.md") {
		t.Errorf("z/ to private/alice: %q, %v", got, err)
	}
	// Given her whole, she moves it into her other group, as she would a page.
	if got, err := move(access.AsUser("alice"), "y/", layouttest.Space("ops")); err != nil || !there(layouttest.Space("ops", "a.md")) {
		t.Errorf("alice moves y/ to spaces/ops: %q, %v", got, err)
	}
}

// What can't be written where with users nothing is kept (spaces itself,
// a name it holds directly or not) is refused as what it is, not as another user's
// folder or one this connection wasn't given; what may be a user's or a
// group's is refused alike whether or not there is one.
func TestNoOnesFolderIsSaidAsNoOnes(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	tl := toolsFor(wk)
	onlyDev := asker.Asker{Name: "alice", NoPrivate: true, OnlySpaces: true, Spaces: []string{"dev", "main"}}
	for _, who := range []asker.Asker{onlyDev, access.AsUser("alice"), access.AsUser("bob")} {
		for _, slug := range []string{"spaces", "Spaces"} {
			got := tl.NotYours(slug, who)
			if strings.Contains(got, "private folder") || strings.Contains(got, "another user") || strings.Contains(got, "spaces you are in") || strings.Contains(got, "wasn't given") {
				t.Errorf("%s, %s: %q", who.Name, slug, got)
			}
			if said := wk.Pages.NotYoursFolder(slug).String(); strings.Contains(said, "another user") || strings.Contains(said, "a space's you aren't in") {
				t.Errorf("%s: %q", slug, said)
			}
		}
		if a, b := tl.NotYours("spaces/~/ghost/x", who), tl.NotYours("spaces/~/bob/x", who); strings.ReplaceAll(a, "ghost", "bob") != b {
			t.Errorf("%s told whether bob is a user: %q, %q", who.Name, a, b)
		}
	}
	if got, err := writeHeld(tl, (*Tools).writePage, jsonobj.Obj{"slug": json.RawMessage(`"spaces"`), "content": json.RawMessage(`"# S\n"`)}, "", onlyDev); err == nil || strings.Contains(err.Error(), "wasn't given") {
		t.Errorf("write_page spaces: %q, %v", got, err)
	}
}

// The instructions name the spaces the asker reaches, and no other, and
// say so where the main space isn't among them; a write aimed at a space it
// doesn't reach is refused with the spaces that are its own, the same
// whether or not there is such a page.
func TestTheInstructionsNameTheSpacesReached(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "bob")
	tl := toolsFor(wk)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.Pages.CreatePageOp(ph, access.AsUser("alice"), "plans", "# Plans\n", ""); err != nil {
			t.Fatal(err)
		}
	})
	given := func(private bool, spaces ...string) asker.Asker {
		if spaces == nil {
			spaces = []string{}
		}
		return access.Less{NoPrivate: !private, Spaces: &spaces}.Asker("alice")
	}
	everything := access.Less{}.Asker("alice")
	for _, c := range []struct {
		name      string
		who       asker.Asker
		has, lack []string
	}{
		{"everything", everything,
			[]string{"Where a page is kept is who sees it: spaces/~/alice/ only this user, spaces/dev/, spaces/ops/ the people in that space, anywhere else everyone"},
			[]string{"isn't reached", "is not:"}},
		{"the main space and dev, not her own", given(false, "main", "dev"),
			[]string{"Where a page is kept is who sees it: spaces/dev/ the people in that space, anywhere else everyone"},
			[]string{layouttest.Own("alice"), layouttest.Space("ops"), "is not:"}},
		{"the main space alone", given(true, "main"), nil, []string{"spaces/"}},
		{"dev alone", given(false, "dev"),
			[]string{"Only these spaces are reached here: spaces/dev/. The main space, every page outside the spaces' folders, is not"},
			[]string{layouttest.Own("alice"), layouttest.Space("ops"), "everyone who uses the wiki"}},
		{"her own and ops", given(true, "ops"),
			[]string{"Only these spaces are reached here: spaces/~/alice/, spaces/ops/.", "spaces/~/alice/ only this user, spaces/ops/ the people in that space."},
			[]string{layouttest.Space("dev"), "everyone who uses the wiki"}},
		{"no space", given(false),
			[]string{"No space of this wiki is reached here, the main space neither: only the wiki's guide is read"},
			[]string{"spaces/"}},
	} {
		note := tl.GroupsNote(c.who)
		for _, want := range c.has {
			if !strings.Contains(note, want) {
				t.Errorf("%s: %q lacks %q", c.name, note, want)
			}
		}
		for _, not := range c.lack {
			if strings.Contains(note, not) {
				t.Errorf("%s: %q has %q", c.name, note, not)
			}
		}
		if !strings.Contains(tl.instructionsWithGuide(c.who), note) {
			t.Errorf("%s: the note isn't in the instructions", c.name)
		}
	}
	// A write aimed at the main space, by one without it: refused with the
	// spaces that are its own, for a page that is there and one that isn't.
	onlyDev := given(false, "dev")
	for _, slug := range []string{"plans", "nosuch", "notes/x"} {
		got := tl.NotYours(slug, onlyDev)
		if want := `"` + slug + `": outside spaces/ is the main space, which isn't among the spaces reached here; those are spaces/dev/`; got != want {
			t.Errorf("%s: %q, want %q", slug, got, want)
		}
		if _, err := writeHeld(tl, (*Tools).writePage, jsonobj.Obj{"slug": json.RawMessage(`"` + slug + `"`), "content": json.RawMessage(`"# X\n"`), "overwrite": json.RawMessage(`true`)}, "", onlyDev); err == nil || err.Error() != got {
			t.Errorf("write_page %s: %v, want %q", slug, err, got)
		}
	}
	if got := tl.NotYours("plans", given(false)); got != `"plans": outside spaces/ is the main space, which isn't reached here, nor is any other space: only the wiki's guide is read` {
		t.Errorf("no space: %q", got)
	}
	if got := tl.NotYours(layouttest.Space("ops", "x"), onlyDev); got != `"spaces/ops/x": of spaces/, only the folders of the spaces you are in are yours to read or write (spaces/dev/)` {
		t.Errorf("ops, by one given dev alone: %q", got)
	}
}

// One who writes in every space they reach is told each folder once, as
// before the instructions said what one does where: in 50 spaces too.
func TestAWriterEverywhereIsToldTheirFoldersOnce(t *testing.T) {
	wk := wikitest.New(t, nil)
	var groups []string
	for i := 1; i <= 50; i++ {
		groups = append(groups, fmt.Sprintf("s%02d", i))
	}
	wikitest.WithGroups(t, wk, nil, "alice:"+strings.Join(groups, ","))
	note := toolsFor(wk).GroupsNote(access.AsUser("alice"))
	if want := "\n\nWhere a page is kept is who sees it: spaces/~/alice/ only this user, spaces/" + strings.Join(groups, "/, spaces/") +
		"/ the people in that space, anywhere else everyone who uses the wiki. File what is meant for a space in its folder, " +
		"and don't copy from a narrower place into a wider one unless the user says so; " +
		"a page moves to another space only once the user said yes to who will see it and who no longer will."; note != want {
		t.Errorf("%d characters: %q\nwant %d: %q", len(note), note, len(want), want)
	}
}

// The instructions say what the user may do in each space reached, as
// this connection may: write (owns too), or read alone; pages are filed
// and lists made only where they write. A refusal that names the spaces
// says so too. One who is in no space named isn't told of it, whether or
// not it is there.
func TestTheInstructionsSayWhatTheUserDoesInEachSpace(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob", "carol:dev", "dan", "erin")
	tl := toolsFor(wk)
	members := func(name, text string) {
		t.Helper()
		entries, err := spaces.ParseSpaceEntries(wk.Store.Settings(), text)
		if err == nil {
			err = wk.Access.SetSpaceMembers("", name, entries)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	members(place.MainSpaceName, "everyone:reads, alice:owns")
	outsider := tl.GroupsNote(access.AsUser("erin"))
	members("book", "alice:owns, bob:writes, carol:reads, dan:reads, @dev:writes")
	readOnly := access.Less{ReadOnly: true}.Asker("alice")
	files := ": file pages and make task lists only where they write."
	for _, c := range []struct {
		name string
		who  asker.Asker
		want string
	}{
		{"an owner who writes everywhere", access.AsUser("alice"), "who will see it and who no longer will. They own spaces/book/, the main space."},
		{"a writer", access.AsUser("bob"), " Here the user writes in spaces/~/bob/, spaces/book/, and only reads the main space" + files},
		{"a reader who writes through a group", access.AsUser("carol"), " Here the user writes in spaces/~/carol/, spaces/book/, spaces/dev/, and only reads the main space" + files},
		{"a reader", access.AsUser("dan"), " Here the user writes in spaces/~/dan/, and only reads spaces/book/, the main space" + files},
		{"a connection of an owner that only reads", readOnly,
			" Here the user only reads spaces/~/alice/, spaces/book/, spaces/dev/, the main space: nothing can be written, no page filed and no task list made."},
		{"in no made space, the main space read", access.AsUser("erin"), " Here the user writes in spaces/~/erin/, and only reads the main space" + files},
	} {
		if note := tl.GroupsNote(c.who); !strings.HasSuffix(note, c.want) {
			t.Errorf("%s: %q, want it to end %q", c.name, note, c.want)
		}
	}
	if note := tl.GroupsNote(access.AsUser("alice")); strings.Count(note, "spaces/book/") != 2 || strings.Contains(note, "writes in") {
		t.Errorf("alice, who writes everywhere, is told her folders twice: %q", note)
	}
	if got := tl.GroupsNote(access.AsUser("erin")); got != outsider || strings.Contains(got, "book") {
		t.Errorf("erin is told of a space she isn't in: %q, before it %q", got, outsider)
	}
	for _, c := range []struct {
		who        asker.Asker
		refused    string
		listsAimed string
	}{
		{access.AsUser("dan"), "(you only read spaces/book/)", "the spaces reached are private, and to read only main, book"},
		{access.AsUser("bob"), "(spaces/book/)", "the spaces reached are private, book, and to read only main"},
		{readOnly, "(you only read spaces/book/, spaces/dev/)", "the spaces reached are main, private, book, dev, to read only"},
	} {
		if got := tl.NotYours(layouttest.Space("x", "y"), c.who); !strings.HasSuffix(got, c.refused) {
			t.Errorf("%s, spaces/x/y: %q, want it to end %q", c.who.Name, got, c.refused)
		}
		if got := tl.spacesReached(c.who); got != c.listsAimed {
			t.Errorf("%s, spaces reached: %q, want %q", c.who.Name, got, c.listsAimed)
		}
	}
	book := []string{"book"}
	if got, want := tl.NotYours("plans", access.Less{Spaces: &book}.Asker("dan")),
		`"plans": outside spaces/ is the main space, which isn't among the spaces reached here; of those you write in spaces/~/dan/, and only read spaces/book/`; got != want {
		t.Errorf("dan given book alone: %q, want %q", got, want)
	}
	if got, want := tl.GroupsNote(access.Less{NoPrivate: true}.Asker("erin")),
		"\n\nHere the user only reads the main space: nothing can be written, no page filed and no task list made."; got != want {
		t.Errorf("erin without her own folder: %q, want %q", got, want)
	}
	// Spaces dan and erin aren't in, one named like dan's, one of a group
	// they aren't in, one they would own through it, change nothing of what
	// they are told; nor, to a connection of alice given book alone, told
	// what she owns there, does one she owns outside it.
	aliceInBook := access.Less{Spaces: &book}.Asker("alice")
	told := func() []string {
		var out []string
		for _, who := range []asker.Asker{access.AsUser("dan"), access.Less{ReadOnly: true}.Asker("dan"), access.AsUser("erin"), access.Less{Spaces: &book}.Asker("dan"), aliceInBook} {
			out = append(out, tl.GroupsNote(who), tl.NotYours(layouttest.Space("booked", "x"), who), tl.NotYours("plans", who), tl.spacesReached(who))
		}
		return out
	}
	before := told()
	if note := tl.GroupsNote(aliceInBook); !strings.HasSuffix(note, " They own spaces/book/.") {
		t.Errorf("alice given book alone: %q, want it to end with what she owns", note)
	}
	members("booked", "alice:owns, bob:reads")
	members("bo", "@dev:writes, bob:owns")
	members("boo", "@dev:owns")
	if after := told(); !slices.Equal(before, after) {
		t.Errorf("told of spaces they aren't in:\n%q\nbefore them\n%q", after, before)
	}
}

// rename_page refuses a space's own folder as Move folder… does
// (CheckFolderMove): a made space's, saying it is one, and the asker's
// private space's, saying what moves it; nothing moves.
func TestRenamePageRefusesASpacesOwnFolder(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	tl := toolsFor(wk)
	alice := access.AsUser("alice")
	for _, slug := range []string{"spaces/dev/a", "spaces/~/alice/journal/day"} {
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			if err := wk.Pages.CreatePageOp(ph, alice, slug, "# A\n", ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
			t.Fatal(err)
		}
	})
	for folder, want := range map[string]string{
		"spaces/dev/":             "is a space's own folder",
		"spaces/~/alice/journal/": "Share… or Remove on Spaces moves a private space",
	} {
		_, err := writeHeld(tl, (*Tools).renamePageTool, jsonobj.Obj{"slug": json.RawMessage(strconv.Quote(folder)),
			"new_slug": json.RawMessage(`"spaces/~/alice/moved"`)}, "", alice)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", folder, err)
		}
	}
	for _, slug := range []string{"spaces/dev/a", "spaces/~/alice/journal/day"} {
		if _, err := wk.Access.PageStore().Stat(context.Background(), slug); err != nil {
			t.Errorf("%s moved", slug)
		}
	}
}

// A page named to rename_page through ".." or "./" is the page of its
// clean name: it moves and the links to it follow it, none left
// pointing where it was.
func TestRenamePageOfADirtyNameMovesItsLinks(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "bob")
	tl := toolsFor(wk)
	alice := access.AsUser("alice")
	for slug, text := range map[string]string{layouttest.Space("dev", "a"): "# A\n", layouttest.Space("dev", "l"): "# L\n\nsee [[spaces/dev/a]]\n"} {
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			if err := wk.Pages.CreatePageOp(ph, alice, slug, text, ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	if _, err := writeHeld(tl, (*Tools).renamePageTool, jsonobj.Obj{"slug": json.RawMessage(`"spaces/ops/../dev/./a"`),
		"new_slug": json.RawMessage(`"spaces/dev/b"`)}, "", alice); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := wk.Access.PageStore().Read(context.Background(), layouttest.Space("dev", "l")); got != "# L\n\nsee [[spaces/dev/b]]\n" {
		t.Errorf("the link: %q", got)
	}
}

// Before naming spaces/ is spaces/ to an assistant's refusals too: a page
// in a space's folder is refused as one, never as an ordinary folder's
// (the words of a wiki without users that NotYours and GroupsNote used to
// skip to).
func TestNotYoursBeforeNamingSaysTheSpaces(t *testing.T) {
	wk := wikitest.New(t, nil)
	tl := toolsFor(wk)
	if got := tl.NotYours(layouttest.Space("dev", "x"), access.AsUser("alice")); !strings.Contains(got, "spaces' folders") {
		t.Errorf("not named yet: %q", got)
	}
}
