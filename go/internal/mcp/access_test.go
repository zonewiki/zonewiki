package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Where nobody is in the main space and its file says so, the instructions
// say that the wiki has none yet, and how it gets one; a list that names
// somebody else, or a file that is a fault, is told as not reached, and so
// is, whoever is in it, a connection that wasn't given the main space: an
// admin adding it opens nothing to that one.
func TestTheInstructionsSayNobodyIsInTheMainSpace(t *testing.T) {
	const notYet, notReached = "This wiki has no shared main space yet: until an admin adds it on the Spaces page, only the wiki's guide is reached in main/.",
		"The main space (main/) is not: nothing there is read or written."
	wk := wikitest.New(t, nil)
	main := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, place.MainSpaceFile)
	if err := os.MkdirAll(filepath.Dir(main), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, text, says, not, none string }{
		{"nobody", "members =\n", notYet, "The main space", "No space of this wiki is reached here, and it has no shared main space yet: only"},
		{"bob alone", "members = bob:owns\n", notReached, "no shared main space", "No space of this wiki is reached here, the main space neither: only"},
		{"an empty file", "", notReached, "no shared main space", "No space of this wiki is reached here, the main space neither: only"},
	} {
		if err := os.WriteFile(main, []byte(c.text), 0o600); err != nil {
			t.Fatal(err)
		}
		wikitest.WithUsers(t, wk, "alice", "bob") // the file taken up
		tl, alice := toolsFor(wk), access.AsUser("alice")
		note := tl.GroupsNote(alice)
		if !strings.Contains(note, "Only these spaces are reached here: ~/alice/home/. "+c.says+" Where a page is kept") || strings.Contains(note, c.not) {
			t.Errorf("%s: %q", c.name, note)
		}
		if !strings.Contains(tl.instructionsWithGuide(alice), note) {
			t.Errorf("%s: the note isn't in the instructions", c.name)
		}
		if got := tl.GroupsNote(access.Less{NoPrivate: true}.Asker("alice")); !strings.Contains(got, c.none) {
			t.Errorf("%s, no space reached: %q", c.name, got)
		}
		for noPrivate, want := range map[bool]string{false: notReached, true: "No space of this wiki is reached here, the main space neither: only"} {
			given := access.Less{NoPrivate: noPrivate, Spaces: &[]string{}}.Asker("alice")
			if got := tl.GroupsNote(given); !strings.Contains(got, want) || strings.Contains(got, "no shared main space") {
				t.Errorf("%s, not given the main space, without her own: %v: %q", c.name, noPrivate, got)
			}
		}
	}
}

// An asker that only reads (an assistant's read-only connection) changes
// nothing: the operations refuse, not only the doors, and it is given no
// tool that writes. What the permission model says of it:
// TestWhoWritesAtAPlace (package access).
func TestAReadOnlyAskerChangesNothing(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/plans": "# Plans\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	reading := asker.Asker{Name: "alice", ReadOnly: true}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.Pages.CreatePageOp(ph, reading, "main/new", "# New\n", ""); err == nil {
			t.Error("a page made by an asker that only reads")
		}
	})
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, _, _, err := wk.Pages.ChangePageOp(ph, reading, "main/plans", "Update", "", false, func(string) (string, error) { return "# Changed\n", nil }); err == nil {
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
	for _, rel := range []string{layouttest.Uploads(layouttest.Own("alice"), "a.png"), layouttest.Uploads(layouttest.Space("dev"), "d.png"), "main/private/alice/_assets/a.png", "main/groups/dev/_assets/d.png"} {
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
		{"alice", "/spaces/alice/_assets/a.png", false},
		{"alice", "/spaces/dev/_assets/d.png", true},
		{"bob", "/spaces/dev/_assets/d.png", false},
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
// moves main/x/ to dev, its one page landing in dev's store, as it moved
// one to groups before spaces/. Nothing lands in a folder at the top that
// is no one's (spaces/ too) or not the connection's; and nothing is moved
// then. main/private/, named as 0.7 kept a user's pages, is a main-space
// folder the connection is given.
func TestAFolderMoveIsJudgedByWhereItsPagesGo(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "bob")
	storetest.GitOn(t, wk.Store, "dev", "ops") // a move between spaces needs both histories
	tl := toolsFor(wk)
	onlyDev := asker.Asker{Name: "alice", NoPrivate: true, OnlySpaces: true, Spaces: []string{"dev", "main"}}
	for _, slug := range []string{"main/x/a", "main/y/a", "main/z/a"} {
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
	if got, err := move(onlyDev, "main/x/", "dev"); err != nil || !there(layouttest.Space("dev", "a.md")) {
		t.Fatalf("main/x/ to dev: %q, %v", got, err)
	}
	for _, to := range []string{"spaces", layouttest.Own("ghost"), layouttest.Space("x_y"), layouttest.Space("ops"), layouttest.Own("alice"), layouttest.Own("bob")} {
		if got, err := move(onlyDev, "main/y/", to); err == nil {
			t.Errorf("y/ to %s: %q", to, got)
		}
		if to == layouttest.Space("ops") || to == layouttest.Own("alice") {
			continue // hers, given her whole
		}
		if got, err := move(access.AsUser("alice"), "main/y/", to); err == nil {
			t.Errorf("alice moves y/ to %s: %q", to, got)
		}
		if !there("main/y/a.md") {
			t.Fatalf("y/a moved to %s", to)
		}
	}
	if got, err := move(onlyDev, "main/z/", "main/private/alice"); err != nil || !there("main/private/alice/a.md") {
		t.Errorf("z/ to main/private/alice: %q, %v", got, err)
	}
	// Given her whole, she moves it into her other group, as she would a page.
	if got, err := move(access.AsUser("alice"), "main/y/", layouttest.Space("ops")); err != nil || !there(layouttest.Space("ops", "a.md")) {
		t.Errorf("alice moves y/ to ops: %q, %v", got, err)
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
			if said := wk.Pages.NotYoursFolder(slug).String(); strings.Contains(said, "no space of yours") {
				t.Errorf("%s: %q", slug, said)
			}
		}
		if a, b := tl.NotYours("~/ghost/home/x", who), tl.NotYours("~/bob/home/x", who); strings.ReplaceAll(a, "ghost", "bob") != b {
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
		if err := wk.Pages.CreatePageOp(ph, access.AsUser("alice"), "main/plans", "# Plans\n", ""); err != nil {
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
			[]string{"Where a page is kept is who sees it: ~/alice/home/ only this user, dev/, ops/ the people in that space, main/ everyone"},
			[]string{"isn't reached", "is not:"}},
		{"the main space and dev, not her own", given(false, "main", "dev"),
			[]string{"Where a page is kept is who sees it: dev/ the people in that space, main/ everyone"},
			[]string{layouttest.Own("alice"), layouttest.Space("ops"), "is not:"}},
		{"the main space alone", given(true, "main"), nil, []string{"spaces/"}},
		{"dev alone", given(false, "dev"),
			[]string{"Only these spaces are reached here: dev/. The main space (main/) is not"},
			[]string{layouttest.Own("alice"), layouttest.Space("ops"), "everyone who uses the wiki"}},
		{"her own and ops", given(true, "ops"),
			[]string{"Only these spaces are reached here: ~/alice/home/, ops/.", "~/alice/home/ only this user, ops/ the people in that space."},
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
	for _, slug := range []string{"main/plans", "main/nosuch", "main/notes/x"} {
		got := tl.NotYours(slug, onlyDev)
		if want := `"` + slug + `": main/ is the main space, which isn't among the spaces reached here; those are dev/`; got != want {
			t.Errorf("%s: %q, want %q", slug, got, want)
		}
		if _, err := writeHeld(tl, (*Tools).writePage, jsonobj.Obj{"slug": json.RawMessage(`"` + slug + `"`), "content": json.RawMessage(`"# X\n"`), "overwrite": json.RawMessage(`true`)}, "", onlyDev); err == nil || err.Error() != got {
			t.Errorf("write_page %s: %v, want %q", slug, err, got)
		}
	}
	if got := tl.NotYours("main/plans", given(false)); got != `"main/plans": main/ is the main space, which isn't reached here, nor is any other space: only the wiki's guide is read` {
		t.Errorf("no space: %q", got)
	}
	if got := tl.NotYours(layouttest.Space("ops", "x"), onlyDev); got != `"ops/x": of the wiki's top, only the folders of the spaces you are in are yours to read or write (dev/)` {
		t.Errorf("ops, by one given dev alone: %q", got)
	}
}

// One who writes in every space they reach is told each folder once, as
// before the instructions said what one does where: in 50 spaces too, of
// which the first ten are named (namedAtMost).
func TestAWriterEverywhereIsToldTheirFoldersOnce(t *testing.T) {
	wk := wikitest.New(t, nil)
	var groups []string
	for i := 1; i <= 50; i++ {
		groups = append(groups, fmt.Sprintf("s%02d", i))
	}
	wikitest.WithGroups(t, wk, nil, "alice:"+strings.Join(groups, ","))
	note := toolsFor(wk).GroupsNote(access.AsUser("alice"))
	if want := "\n\nWhere a page is kept is who sees it: ~/alice/home/ only this user, " + strings.Join(groups[:10], "/, ") +
		"/, and 40 more at the wiki's top the people in that space, main/ everyone who uses the wiki. File what is meant for a space in its folder, " +
		"and don't copy from a narrower place into a wider one unless the user says so; " +
		"a page moves to another space only once the user said yes to who will see it and who no longer will. " +
		"Of the folders not named here, list_pages shows those that hold pages."; note != want {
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
		{"an owner who writes everywhere", access.AsUser("alice"), "who will see it and who no longer will. They own book/, the main space."},
		{"a writer", access.AsUser("bob"), " Here the user writes in ~/bob/home/, book/, and only reads the main space" + files},
		{"a reader who writes through a group", access.AsUser("carol"), " Here the user writes in ~/carol/home/, book/, dev/, and only reads the main space" + files},
		{"a reader", access.AsUser("dan"), " Here the user writes in ~/dan/home/, and only reads book/, the main space" + files},
		{"a connection of an owner that only reads", readOnly,
			" Here the user only reads ~/alice/home/, book/, dev/, the main space: nothing can be written, no page filed and no task list made."},
		{"in no made space, the main space read", access.AsUser("erin"), " Here the user writes in ~/erin/home/, and only reads the main space" + files},
	} {
		if note := tl.GroupsNote(c.who); !strings.HasSuffix(note, c.want) {
			t.Errorf("%s: %q, want it to end %q", c.name, note, c.want)
		}
	}
	if note := tl.GroupsNote(access.AsUser("alice")); strings.Count(note, "book/") != 2 || strings.Contains(note, "writes in") {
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
		{access.AsUser("dan"), "(you only read book/)", "the spaces reached are private, and to read only main, book"},
		{access.AsUser("bob"), "(book/)", "the spaces reached are private, book, and to read only main"},
		{readOnly, "(you only read book/, dev/)", "the spaces reached are main, private, book, dev, to read only"},
	} {
		if got := tl.NotYours(layouttest.Space("x", "y"), c.who); !strings.HasSuffix(got, c.refused) {
			t.Errorf("%s, x/y: %q, want it to end %q", c.who.Name, got, c.refused)
		}
		if got := tl.spacesReached(c.who); got != c.listsAimed {
			t.Errorf("%s, spaces reached: %q, want %q", c.who.Name, got, c.listsAimed)
		}
	}
	book := []string{"book"}
	if got, want := tl.NotYours("main/plans", access.Less{Spaces: &book}.Asker("dan")),
		`"main/plans": main/ is the main space, which isn't among the spaces reached here; of those you write in ~/dan/home/, and only read book/`; got != want {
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
			out = append(out, tl.GroupsNote(who), tl.NotYours(layouttest.Space("booked", "x"), who), tl.NotYours("main/plans", who), tl.spacesReached(who))
		}
		return out
	}
	before := told()
	if note := tl.GroupsNote(aliceInBook); !strings.HasSuffix(note, " They own book/.") {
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
// (CheckFolderMove), saying it is one; alice's private space's is to bob no
// page, as one she hasn't; nothing moves.
func TestRenamePageRefusesASpacesOwnFolder(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	tl := toolsFor(wk)
	alice := access.AsUser("alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, alice, "journal", ""); err != nil {
			t.Fatal(err)
		}
	})
	for _, slug := range []string{"dev/a", "~/alice/journal/day"} {
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			if err := wk.Pages.CreatePageOp(ph, alice, slug, "# A\n", ""); err != nil {
				t.Fatal(err)
			}
		})
	}
	bob := access.AsUser("bob")
	for folder, c := range map[string]struct {
		who  access.Asker
		want string
	}{"dev/": {alice, "dev/ is a space's own folder"}, "~/alice/journal/": {bob, `No page "~/alice/journal/"`}, "~/alice/nope/": {bob, `No page "~/alice/nope/"`}} {
		_, err := writeHeld(tl, (*Tools).renamePageTool, jsonobj.Obj{"slug": json.RawMessage(strconv.Quote(folder)),
			"new_slug": json.RawMessage(`"main/moved"`)}, "", c.who)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s by %s: %v", folder, c.who.Name, err)
		}
	}
	for _, slug := range []string{"dev/a", "~/alice/journal/day"} {
		if _, err := wk.Access.PageStore().Stat(context.Background(), slug); err != nil {
			t.Errorf("%s moved", slug)
		}
	}
}

// rename_page of alice's own private space's folder asks first, naming
// its confirm, then moves its pages and says that the space is still
// there and that its untouched home stayed.
func TestRenamePageMovesAPrivateSpaceWhole(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	tl, alice := toolsFor(wk), access.AsUser("alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err := wk.Spaces.MakePrivateSpaceOp(ph, alice, "journal", "Journal")
		if err == nil {
			_, err = wk.Pages.EnsurePrivateHome(ph, alice, "journal")
		}
		if err == nil {
			err = wk.Pages.CreatePageOp(ph, alice, "~/alice/journal/day", "# Day\n", "")
		}
		if err != nil {
			t.Fatal(err)
		}
	})
	storetest.GitOn(t, wk.Store)
	move := func(more jsonobj.Obj) (string, error) {
		args := jsonobj.Obj{"slug": json.RawMessage(`"~/alice/journal/"`), "new_slug": json.RawMessage(`"dev"`)}
		maps.Copy(args, more)
		return writeHeld(tl, (*Tools).renamePageTool, args, "", alice)
	}
	_, err := move(nil)
	if err == nil {
		t.Fatal("the move asks nothing")
	}
	confirm := regexp.MustCompile(`confirm="([^"]+)"`).FindStringSubmatch(err.Error())
	if confirm == nil || !strings.HasPrefix(confirm[1], "dev#") {
		t.Fatalf("the question gives no confirm of dev: %v", err)
	}
	out, err := move(jsonobj.Obj{"confirm": json.RawMessage(strconv.Quote(confirm[1]))})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Moved folder ~/alice/journal/ to dev/: 1 page.", "is still there", "with its home page as Zonewiki wrote it, its task lists"} {
		if !strings.Contains(out, want) {
			t.Errorf("the answer lacks %q:\n%s", want, out)
		}
	}
	for slug, there := range map[string]bool{"dev/day": true, "~/alice/journal/day": false, "~/alice/journal/index": true} {
		if _, err := wk.Access.PageStore().Stat(context.Background(), slug); (err == nil) != there {
			t.Errorf("%s there: %v, want %v", slug, err == nil, there)
		}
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
