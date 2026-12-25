package mcp

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// privateToldMake: a private space of user's of that name, made as the
// Spaces page makes one.
func privateToldMake(t *testing.T, wk *wiki.Wiki, user, name string) {
	t.Helper()
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser(user), name, ""); err != nil {
			t.Fatal(err)
		}
	})
}

// privateToldLog: what f writes on stderr, the log.
func privateToldLog(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = was }()
	f()
	w.Close()
	b, _ := io.ReadAll(r)
	return string(b)
}

// The instructions name the user's other private spaces beside their own
// folder, seen by them alone, with what the connection may do there; no
// one else (another user, an admin, a visitor, a connection not given
// Private) is told of them: what they read is the same as before the
// spaces were made. One removed is named no more.
func TestTheInstructionsNameTheUsersPrivateSpaces(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob", "root:dev", "carol")
	wk.Store.Settings().Users["root"].Role = people.RoleAdmin
	if !wk.Store.Settings().IsAdmin("root") {
		t.Fatal("root is no admin")
	}
	tl := toolsFor(wk)
	dev, main := []string{"dev"}, []string{"main"}
	others := map[string]asker.Asker{
		"another user": access.AsUser("bob"), "an admin": access.AsUser("root"), "a visitor": access.AsUser(store.Visitor), "no user": {},
		"no Private":                 access.Less{NoPrivate: true}.Asker("alice"),
		"narrowed to dev":            access.Less{NoPrivate: true, Spaces: &dev}.Asker("alice"),
		"narrowed to the main space": access.Less{NoPrivate: true, Spaces: &main}.Asker("alice"),
		"given no space":             access.Less{NoPrivate: true, Spaces: &[]string{}}.Asker("alice"),
	}
	told := func(who asker.Asker) string {
		return tl.instructionsWithGuide(who) + tl.NotYours("main/x", who) + tl.NotYours("~/alice/journal/x", who) + tl.NotYours("~/carol/home/x", who)
	}
	before := map[string]string{}
	for name, who := range others {
		before[name] = told(who)
	}
	privateToldMake(t, wk, "alice", "papers")
	privateToldMake(t, wk, "alice", "journal")
	privateToldMake(t, wk, "carol", "diary")
	for name, who := range others {
		if got := told(who); got != before[name] || strings.Contains(tl.GroupsNote(who), "journal") {
			t.Errorf("%s is told of alice's private spaces: %q, before them %q", name, got, before[name])
		}
	}
	const hers = "~/alice/home/, ~/alice/journal/, ~/alice/papers/"
	for _, c := range []struct {
		name string
		who  asker.Asker
		want string
	}{
		{"alice", access.AsUser("alice"), "who sees it: " + hers + " only this user, dev/ the people in that space, main/ everyone"},
		{"alice, only reading", access.Less{ReadOnly: true}.Asker("alice"), " Here the user only reads " + hers + ", dev/, the main space: nothing can be written"},
		{"alice, given her Private and dev", access.Less{Spaces: &dev}.Asker("alice"), "Only these spaces are reached here: " + hers + ", dev/. The main space"},
		{"carol, in no made space", access.AsUser("carol"), "who sees it: ~/carol/home/, ~/carol/diary/ only this user, main/ everyone"},
	} {
		if note := tl.GroupsNote(c.who); !strings.Contains(note, c.want) || !strings.Contains(tl.instructionsWithGuide(c.who), note) {
			t.Errorf("%s: %q, want %q", c.name, note, c.want)
		}
	}
	alice := access.AsUser("alice")
	// A page of another user's is refused with all that is hers, in the
	// same words whether or not there is such a page, space or user.
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.Pages.CreatePageOp(ph, access.AsUser("carol"), "~/carol/diary/there", "# There\n", ""); err != nil {
			t.Fatal(err)
		}
	})
	for _, slug := range []string{"~/carol/diary/there", "~/carol/diary/nosuch", "~/carol/nosuch/x", "~/bob/home/x", "~/ghost/home/x"} {
		want := `"` + slug + `": of ~/, only your own folders ` + hers + " are yours to read or write"
		if got := tl.NotYours(slug, alice); got != want {
			t.Errorf("%s: %q, want %q", slug, got, want)
		}
		if _, err := tl.pageOrSeenSlug(slug, alice); err == nil || err.Error() != want {
			t.Errorf("%s asked for: %v, want %q", slug, err, want)
		}
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		var ask *shared.AskError
		err := wk.Spaces.EndSpaceOp(ph, alice, "~alice/papers", "")
		if errors.As(err, &ask) {
			err = wk.Spaces.EndSpaceOp(ph, alice, "~alice/papers", ask.Digest())
		}
		if err != nil {
			t.Fatal(err)
		}
	})
	if note := tl.GroupsNote(alice) + tl.NotYours("~/bob/home/x", alice); strings.Contains(note, "papers") || strings.Count(note, "~/alice/journal/") != 2 {
		t.Errorf("papers removed: %q", note)
	}
}

// A private space's file that can't be read, and then the folder of them
// all, is said in the log, and what it would name is left out, never
// guessed: the rest is told as it is.
func TestTheInstructionsLeaveOutAPrivateSpaceThatCantBeRead(t *testing.T) {
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\ngroups = dev\n")
	for _, name := range []string{"journal", "papers"} {
		privateToldMake(t, wk, "alice", name)
	}
	tl, alice := toolsFor(wk), access.AsUser("alice")
	if note := tl.GroupsNote(alice); !strings.Contains(note, "~/alice/papers/") {
		t.Fatalf("papers isn't named while it is read: %q", note)
	}
	dir := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir)
	if err := os.WriteFile(filepath.Join(dir, "~alice", "papers"), []byte("[broken\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	log := privateToldLog(t, wk.Spaces.ReloadSettings)
	if note := tl.GroupsNote(alice); !strings.Contains(log, "papers") || strings.Contains(note, "papers") || !strings.Contains(note, "~/alice/home/, ~/alice/journal/ only this user") {
		t.Errorf("papers' file broken: %q, the log %q", note, log)
	}
	if got, want := tl.NotYours("~/bob/home/x", alice), `"~/bob/home/x": of ~/, only your own folders ~/alice/home/, ~/alice/journal/ are yours to read or write`; got != want {
		t.Errorf("papers' file broken: %q, want %q", got, want)
	}
	if err := os.Rename(dir, dir+"-aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("x"), 0o600); err != nil { // no folder: it can't be listed
		t.Fatal(err)
	}
	log = privateToldLog(t, wk.Spaces.ReloadSettings)
	if got := tl.yourSpaces(alice, true); !strings.Contains(log, "can't be read") || len(got) != 1 || got[0].name != "~/alice/home/" {
		t.Errorf("the listing failed: %+v, the log %q; want her own folder alone", got, log)
	}
	if got, want := tl.NotYours("~/bob/home/x", alice), `"~/bob/home/x": of ~/, only your own folder ~/alice/home/ is yours to read or write`; got != want {
		t.Errorf("the listing failed: %q, want %q", got, want)
	}
}

// The folders a list names are the first ten of a kind, then how many more
// the asker reaches and where they lie, in the instructions and in a
// refusal, for private spaces and made ones alike, and the instructions
// say how the rest are found; the main space, last, is never cut. The
// number is of the asker's own alone: who is in ten is told the ten, in
// the words from before the cap, however many others there are.
func TestTheFoldersNamedAreCapped(t *testing.T) {
	wk := wikitest.New(t, nil)
	var made []string
	for i := range 12 {
		made = append(made, fmt.Sprintf("g%02d", i))
	}
	wikitest.WithGroups(t, wk, nil, "alice:"+strings.Join(made, ","), "bob:"+strings.Join(made[:10], ","), "root:g00", "carol")
	wk.Store.Settings().Users["root"].Role = people.RoleAdmin
	tl := toolsFor(wk)
	alice, bob, carol := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("carol")
	private := "~/alice/home/"
	for i := range 12 {
		name := fmt.Sprintf("p%02d", i)
		privateToldMake(t, wk, "alice", name)
		if i < 9 {
			private += ", ~/alice/" + name + "/"
		}
		mine := private
		if i >= 9 { // home/ and nine are ten
			mine += fmt.Sprintf(", and %d more under ~/alice/", i-8)
		}
		want := `"~/bob/home/x": of ~/, only your own folders ` + mine + " are yours to read or write"
		if got := tl.NotYours("~/bob/home/x", alice); got != want {
			t.Errorf("%d private spaces: %q, want %q", i+1, got, want)
		}
	}
	const rest = " Of the folders not named here, list_pages shows those that hold pages."
	ten := "g00/, g01/, g02/, g03/, g04/, g05/, g06/, g07/, g08/, g09/"
	hers, spaces := private+", and 3 more under ~/alice/", ten+", and 2 more at the wiki's top"
	where := "Where a page is kept is who sees it: " + hers + " only this user, " + spaces + " the people in that space"
	for _, c := range []struct {
		name, got, want string
	}{
		{"alice", tl.GroupsNote(alice), where + ", main/ everyone who uses the wiki."},
		{"alice, the rest", tl.GroupsNote(alice), "who no longer will." + rest},
		{"alice, only reading", tl.GroupsNote(access.Less{ReadOnly: true}.Asker("alice")), " Here the user only reads " + hers + ", " + spaces + ", the main space: nothing can be written"},
		{"alice, without the main space", tl.GroupsNote(access.Less{Spaces: &made}.Asker("alice")), "Only these spaces are reached here: " + hers + ", " + spaces + ". The main space"},
		{"alice, a space that isn't hers", tl.NotYours("x/y", alice), "yours to read or write (" + spaces + ")"},
		{"alice, the main space not given", tl.NotYours("main/x", access.Less{Spaces: &made}.Asker("alice")), "those are " + hers + ", " + spaces},
	} {
		if !strings.Contains(c.got, c.want) {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
	const rule = "File what is meant for a space in its folder, and don't copy from a narrower place into a wider one unless the user says so; " +
		"a page moves to another space only once the user said yes to who will see it and who no longer will."
	for _, c := range []struct {
		name, got, want string
	}{
		{"bob, in ten", tl.GroupsNote(bob), "\n\nWhere a page is kept is who sees it: ~/bob/home/ only this user, " + ten + " the people in that space, main/ everyone who uses the wiki. " + rule},
		{"bob, refused", tl.NotYours("~/alice/p11/x", bob), `"~/alice/p11/x": of ~/, only your own folder ~/bob/home/ is yours to read or write`},
		{"bob, refused a space", tl.NotYours("g11/x", bob), `"g11/x": of the wiki's top, only the folders of the spaces you are in are yours to read or write (` + ten + ")"},
		{"an admin", tl.GroupsNote(access.AsUser("root")), "\n\nWhere a page is kept is who sees it: ~/root/home/ only this user, g00/ the people in that space, main/ everyone who uses the wiki. " + rule + " They own the main space."},
		{"an admin, refused", tl.NotYours("~/alice/p11/x", access.AsUser("root")), `"~/alice/p11/x": of ~/, only your own folder ~/root/home/ is yours to read or write`},
		{"carol, in none", tl.GroupsNote(carol), "\n\nWhere a page is kept is who sees it: ~/carol/home/ only this user, main/ everyone who uses the wiki."},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", c.name, c.got, c.want)
		}
	}
}

// The spaces a user owns are named within the cap too, and what the
// instructions say finds the rest does: list_pages under the folder said
// names a page in a private space that isn't named.
func TestTheFoldersNotNamedAreFound(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wikitest.FileSettings(t, wk)
	tl, alice := toolsFor(wk), access.AsUser("alice")
	for i := range 11 {
		if _, err := wk.Spaces.MakeSpaceOnHost(fmt.Sprintf("g%02d", i), []wiki.SpaceEntry{{Who: "alice", Role: people.SpaceOwns}}, false); err != nil {
			t.Fatal(err)
		}
		privateToldMake(t, wk, "alice", fmt.Sprintf("p%02d", i))
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.Pages.CreatePageOp(ph, alice, "~/alice/p10/deep", "# Deep\n", ""); err != nil {
			t.Fatal(err)
		}
	})
	note := tl.GroupsNote(alice)
	if !strings.HasSuffix(note, " They own g00/, g01/, g02/, g03/, g04/, g05/, g06/, g07/, g08/, g09/, and 1 more at the wiki's top.") || strings.Contains(note, "p10") {
		t.Errorf("the note: %q", note)
	}
	got, err := tl.listPages(jsonobj.Obj{"under": json.RawMessage(`"~/alice/"`)}, "", alice)
	if err != nil || !strings.Contains(got, "~/alice/p10/deep") {
		t.Errorf("list_pages under ~/alice/: %q %v", got, err)
	}
}

// A connection that only reads is told its own folders under ~/ are its
// user's to read, not to write; whoever writes there is told both, as
// before, and the words of the made spaces' folders, which say what the
// asker does in each, are the same as before.
func TestARefusalUnderTheUsersSaysToWriteOnlyToWhoWrites(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	entries, err := spaces.ParseSpaceEntries(wk.Store.Settings(), "alice:writes, bob:reads")
	if err == nil {
		err = wk.Access.SetSpaceMembers("", "dev", entries)
	}
	if err != nil {
		t.Fatal(err)
	}
	tl := toolsFor(wk)
	reading := access.Less{ReadOnly: true}
	check := func(slug string, who asker.Asker, want string) {
		t.Helper()
		if got := tl.NotYours(slug, who); got != strconv.Quote(slug)+want {
			t.Errorf("%s, %+v: %q, want %q", slug, who, got, want)
		}
	}
	check("~/bob/home/x", reading.Asker("alice"), ": of ~/, only your own folder ~/alice/home/ is yours to read")
	privateToldMake(t, wk, "alice", "journal")
	check("~/bob/home/x", reading.Asker("alice"), ": of ~/, only your own folders ~/alice/home/, ~/alice/journal/ are yours to read")
	check("~/bob/home/x", access.AsUser("alice"), ": of ~/, only your own folders ~/alice/home/, ~/alice/journal/ are yours to read or write")
	check("~/alice/journal/x", access.AsUser("bob"), ": of ~/, only your own folder ~/bob/home/ is yours to read or write")
	check("x/y", access.AsUser("bob"), ": of the wiki's top, only the folders of the spaces you are in are yours to read or write (you only read dev/)")
	check("x/y", access.AsUser("alice"), ": of the wiki's top, only the folders of the spaces you are in are yours to read or write (dev/)")
}
