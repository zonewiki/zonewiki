package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The wiki's history says what it was narrowed to, all of it in one order,
// and a page that mentions the user before it, but not where it was asked
// of one folder.
func TestTheWikisHistorySaysWhatItWasNarrowedTo(t *testing.T) {
	wk := wikitest.ImportOpWiki(t)
	unversionedCall(t, wk, "write_page", map[string]any{"slug": "main/standup", "content": "# Standup\n\n@bob takes it.\n"})
	bob := access.AsUser("bob")
	if err := wk.News.SetWatch(bob, "main/standup", true); err != nil {
		t.Fatal(err)
	}
	const never = "2200-01-01"
	for _, c := range []struct {
		of   wiki.ChangesOf
		want string
	}{
		{wiki.ChangesOf{}, ""},
		{wiki.ChangesOf{Assistant: true}, " by an assistant"},
		{wiki.ChangesOf{Outside: true}, " with text from outside"},
		{wiki.ChangesOf{Under: "main/notes"}, " under main/notes/"},
		{wiki.ChangesOf{Watched: true, Outside: true, Assistant: true}, " to what the user watches with text from outside by an assistant"},
		{wiki.ChangesOf{Watched: true, Outside: true, Via: "Claude", Under: "main/notes"},
			" to what the user watches with text from outside through Claude under main/notes/"},
	} {
		c.of.Since = never
		got, err := toolsFor(wk).recentChanges(c.of, 20, bob)
		mentions, changes, told := strings.Cut(got, "\n\n")
		if !told {
			mentions, changes = "", got
		}
		if want := "No changes" + c.want + " since " + never + "."; err != nil || changes != want {
			t.Errorf("%+v: %q, %v; want %q", c.of, got, err, want)
		}
		if strings.HasPrefix(mentions, "Pages that mention the user (@bob), not opened by them since: main/standup (by alice, ") != (c.of.Under == "") {
			t.Errorf("%+v: the mention: %q", c.of, mentions)
		}
	}
	// On the wiki's guide, to a connection without the main space, which
	// doesn't read its past: not by whom.
	guide := "# Guide\n\n@bob keeps it.\n"
	wikitest.LandTexts(t, wk, "alice", "Update main/wiki-guide", map[string]*string{"main/wiki-guide.md": &guide})
	bob.OnlySpaces, bob.Spaces = true, []string{"zeta"}
	if said := toolsFor(wk).mentionsSaid(bob, ""); len(said) != 1 || !strings.Contains(said[0], ": main/wiki-guide (2") || strings.Contains(said[0], "alice") {
		t.Errorf("the mention on the guide: %q", said)
	}
}

// A page that can't be looked at once its versions were read is refused, not
// said to be deleted.
func TestHistoryOfAPageUnreadAfterItsVersions(t *testing.T) {
	fail, wrap := storetest.Failing(t)
	fault := new(storetest.Fault)
	storetest.WrapStores(t, sqliteInUse(), "a stat that fails is a double's", func(s storage.Store) storage.Store {
		return storetest.FaultStore{Store: wrap(s), Fault: fault}
	})
	wk := wikitest.New(t, nil)
	text := "# P\n"
	wikitest.LandTexts(t, wk, "", "Add p", map[string]*string{"main/p.md": &text})
	*fault = func(op, _ string) error {
		if op == "Log" {
			*fail = "Stat main/p"
		}
		return nil
	}
	if got, err := toolsFor(wk).history(storeReadsArgs("slug", "main/p"), "", access.AsUser("")); err == nil || *fail == "" {
		t.Errorf("history: %q, %v, its versions read: %v", got, err, *fail != "")
	}
}

// A change's row names a page as it is, a task by its name, the tasks of a
// list in small letters.
func TestAChangesRowNamesWhatItChanged(t *testing.T) {
	items := []history.ChangeItem{{Label: "Stand Up", Href: "/page/main/standup"}, {Label: "Call", Task: "01234567@main"}, {Label: "Tasks", Href: "/tasks"}}
	if got, want := changeLabels(items), `Stand Up, "Call" (task 01234567@main), tasks`; got != want {
		t.Errorf("%q, want %q", got, want)
	}
}
