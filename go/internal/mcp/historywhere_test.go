package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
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
}
