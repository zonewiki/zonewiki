package mcp

// What replace_in_pages writes follows from the pages as they are under
// the page lock, not as its search, which holds none, found them
// (docs/spec/mcp.md, replace_in_pages).

import (
	"errors"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/clientregex"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// replacelockArgs: BUG replaced by ISSUE, written at once.
func replacelockArgs() jsonobj.Obj {
	args := storeReadsArgs("find", "BUG", "replace", "ISSUE")
	args["dry_run"] = []byte("false")
	return args
}

// replacelockBetween: user's replace of BUG by ISSUE, between run once its
// search found something and before the lock is taken for its write.
func replacelockBetween(t *testing.T, wk *wiki.Wiki, user asker.Asker, between func()) (text string, err error) {
	t.Helper()
	_, write, err := toolsFor(wk).replaceInPages(replacelockArgs(), "", user)
	if err != nil || write == nil {
		t.Fatalf("the search: %v; want something to write", err)
	}
	between()
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { text, err = write(ph) })
	return text, err
}

// A page changed between the search and the lock keeps the change, matched
// anew; one that no longer matches or is gone is passed over; one that came
// is left, as if made after the replace. The counts are of what was
// written.
func TestReplaceFollowsThePagesAsTheyAreUnderTheLock(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/changed": "BUG-1\n", "main/done": "BUG-2\n", "main/gone": "BUG-3\n", "main/same": "BUG-4\n"})
	changed, done, came := "BUG-1\n\nTyped meanwhile, BUG-5.\n", "Settled.\n", "BUG-6\n"
	got, err := replacelockBetween(t, wk, asker.Asker{}, func() {
		wikitest.ByHand(t, wk, "main/changed.md", &changed)
		wikitest.ByHand(t, wk, "main/done.md", &done)
		wikitest.ByHand(t, wk, "main/gone.md", nil)
		wikitest.ByHand(t, wk, "main/new.md", &came)
	})
	if err != nil || !strings.HasPrefix(got, "Replaced 3 occurrences on 2 pages outside code, in one commit: main/changed, main/same") ||
		strings.Contains(got, "main/done") || strings.Contains(got, "main/gone") {
		t.Errorf("%q, %v", got, err)
	}
	for slug, want := range map[string]string{"main/changed": "ISSUE-1\n\nTyped meanwhile, ISSUE-5.\n", "main/done": done, "main/same": "ISSUE-4\n", "main/new": came} {
		if text := replaceStopsText(t, wk, slug); text != want {
			t.Errorf("%s holds %q, want %q", slug, text, want)
		}
	}
	if _, _, err := wk.Access.PageStore().Read(t.Context(), "main/gone"); err == nil {
		t.Error("the page gone meanwhile is back")
	}
}

// Every page found gone by the time of the write: nothing matches, no error.
func TestReplaceOfPagesAllGoneMeanwhile(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "BUG-1\n"})
	got, err := replacelockBetween(t, wk, asker.Asker{}, func() { wikitest.ByHand(t, wk, "main/a.md", nil) })
	if err != nil || got != `Nothing matches "BUG" outside code.` {
		t.Errorf("%q, %v", got, err)
	}
}

// A page whose space the user is taken out of between the search and the
// lock is neither written nor named nor counted; their own still is.
func TestReplaceAsksTheRightsAgainUnderTheLock(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"~/alice/home/c": "BUG-1\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	text := "BUG-2\n"
	wikitest.LandTexts(t, wk, "bob", "Add dev/a", map[string]*string{"dev/a.md": &text})
	alice := access.AsUser("alice")
	if !wk.Access.CanWrite(alice, "dev/a") {
		t.Fatal("alice doesn't write dev/a to begin with")
	}
	got, err := replacelockBetween(t, wk, alice, func() {
		wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
		if wk.Access.CanWrite(alice, "dev/a") {
			t.Fatal("alice still writes dev/a")
		}
	})
	if err != nil || !strings.HasPrefix(got, "Replaced 1 occurrence on 1 page outside code, in one commit: ~/alice/home/c") || strings.Contains(got, "dev") {
		t.Errorf("%q, %v; want her own page alone", got, err)
	}
	if now := replaceStopsText(t, wk, "dev/a"); now != text {
		t.Errorf("dev/a holds %q", now)
	}
}

// A page that can't be read by the time of the write refuses the whole, as
// one the search can't read does; nothing is written.
func TestReplaceRefusesAPageUnreadUnderTheLock(t *testing.T) {
	wikitest.OnDiskOnly(t, "a file that can't be read")
	wk := wikitest.New(t, map[string]string{"main/a": "BUG-1\n", "main/b": "BUG-2\n"})
	got, err := replacelockBetween(t, wk, asker.Asker{}, func() { unlistedShut(t, wk, "main/b.md") })
	if err == nil || got != "" {
		t.Errorf("%q, %v; want an error", got, err)
	}
	if text := replaceStopsText(t, wk, "main/a"); text != "BUG-1\n" {
		t.Errorf("main/a was written: %q", text)
	}
	if got, err := replaceNow(toolsFor(wk), replacelockArgs(), "", asker.Asker{}); err == nil {
		t.Errorf("the search: %q; want an error", got)
	}
}

// A guide that can't be read by the time of the write keeps alice, no owner
// of main, from its pages: the whole is refused, as when the search finds
// it so, never her own page alone replaced and called done.
func TestReplaceRefusesAGuideUnreadUnderTheLock(t *testing.T) {
	wikitest.OnDiskOnly(t, "a file that can't be read")
	wk := wikitest.New(t, map[string]string{"main/a": "BUG-1\n", "main/notes/AGENTS": "@style.md\n", "main/notes/style": "# Style\n", "~/alice/home/c": "BUG-2\n"})
	wikitest.WithGroups(t, wk, nil, "bob", "alice")
	alice := access.AsUser("alice")
	got, err := replacelockBetween(t, wk, alice, func() {
		unlistedShut(t, wk, "main/notes/style.md")
		time.Sleep(time.Second) // the guides are read anew after a second
		if wk.Access.CanWrite(alice, "main/a") {
			t.Fatal("alice still writes main/a")
		}
	})
	if err == nil || err.Error() != pagesUnlisted {
		t.Errorf("%q, %v; want refused as unlisted", got, err)
	}
	if text := replaceStopsText(t, wk, "~/alice/home/c"); text != "BUG-2\n" {
		t.Errorf("her own page was written: %q", text)
	}
}

// The time limit holds under the lock too. Not parallel: it sets
// clientregex.Timeout.
func TestReplaceStoppedUnderTheLockWritesNothing(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "BUG-1\n"})
	got, err := replacelockBetween(t, wk, asker.Asker{}, func() { wikitest.Set(t, &clientregex.Timeout, time.Nanosecond) })
	if te := (*toolError)(nil); got != "" || !errors.As(err, &te) || !strings.HasPrefix(err.Error(), "Nothing was replaced: ") {
		t.Errorf("%q, %v; want a tool error", got, err)
	}
	if text := replaceStopsText(t, wk, "main/a"); text != "BUG-1\n" {
		t.Errorf("main/a was written: %q", text)
	}
}
