package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// fileNoteAcrossWiki: a wiki with dev's pages x and y and a note of
// alice's in her personal space; the note's slug, and file_note's call by
// alice appending it to the page given, with the confirm given ("" for
// none).
func fileNoteAcrossWiki(t *testing.T) (*wiki.Wiki, string, func(page, confirm string) (string, error)) {
	t.Helper()
	return fileNoteAcrossWikiWith(t, nil)
}

// fileNoteAcrossWikiWith: fileNoteAcrossWiki, the note's text content
// (nil: its title alone).
func fileNoteAcrossWikiWith(t *testing.T, content *string) (*wiki.Wiki, string, func(page, confirm string) (string, error)) {
	t.Helper()
	// main, dev and alice's own space each their own store, as a start
	// keeps them; history on, as a change reaching two spaces needs it.
	wk := wikitest.New(t, map[string]string{layouttest.Space("dev", "x"): "# X\n", layouttest.Space("dev", "y"): "# X\n"})
	wikitest.OnSpaceStores(t, wk, "main", "dev", layouttest.Own("alice"))
	wk.Store.Cfg.Caps.History = true
	storetest.GitOn(t, wk.Store)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	tl, alice := toolsFor(wk), access.AsUser("alice")
	var note string
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		var err error
		if note, err = wk.Pages.CreateQuicknote(ph, alice, "idea", content, ""); err != nil {
			t.Fatal(err)
		}
	})
	return wk, note, func(page, confirm string) (string, error) {
		return writeHeld(tl, (*Tools).fileNote, jsonobj.Obj{"slug": json.RawMessage(strconv.Quote(note)),
			"page": json.RawMessage(strconv.Quote(page)), "confirm": json.RawMessage(strconv.Quote(confirm))}, "", alice)
	}
}

// fileNoteAcrossConfirm: the confirm a refusal of file_note's names (its
// hint), "" where it names none.
func fileNoteAcrossConfirm(err error) string {
	m := regexp.MustCompile(`confirm=("[^"]*")`).FindStringSubmatch(fmt.Sprint(err))
	if m == nil {
		return ""
	}
	yes, _ := strconv.Unquote(m[1])
	return yes
}

// file_note appending alice's note to a page of dev asks the move's
// question first, nothing written, its hint naming the confirm to send;
// sent with that confirm it appends and the note is gone.
func TestFileNoteAppendIntoAnotherSpaceAsksFirst(t *testing.T) {
	wk, note, call := fileNoteAcrossWiki(t)
	target := layouttest.Space("dev", "x")
	got, err := call(target, "")
	yes := fileNoteAcrossConfirm(err)
	if yes == "" {
		t.Fatalf("an append into dev without confirm: %q, %v; want the question with its confirm", got, err)
	}
	if _, serr := wk.Access.PageStore().Stat(context.Background(), note); serr != nil {
		t.Fatalf("the asked append took the note: %v", serr)
	}
	if got, err := call(target, yes); err != nil {
		t.Fatalf("the append with its confirm: %q, %v", got, err)
	}
	if _, serr := wk.Access.PageStore().Stat(context.Background(), note); serr == nil {
		t.Error("the note is still there")
	}
}

// The confirm of an append to dev/x, sent with dev/y, is no yes to that
// append: it is asked again, nothing written.
func TestFileNoteAppendConfirmForAnotherPageAsksAgain(t *testing.T) {
	wk, note, call := fileNoteAcrossWiki(t)
	_, err := call(layouttest.Space("dev", "x"), "")
	yes := fileNoteAcrossConfirm(err)
	if yes == "" {
		t.Fatalf("an append into dev/x without confirm: %v; want the question", err)
	}
	if got, err := call(layouttest.Space("dev", "y"), yes); fileNoteAcrossConfirm(err) == "" {
		t.Fatalf("dev/x's confirm sent with dev/y: %q, %v; want asked again", got, err)
	}
	if _, serr := wk.Access.PageStore().Stat(context.Background(), note); serr != nil {
		t.Errorf("the append asked again took the note: %v", serr)
	}
}

// file_note appending a note whose link points into alice's own space,
// which bob in dev doesn't see, names the link in its question; sent with
// the confirm its hint names it appends at once, the link written as its
// words.
func TestFileNoteAppendNamesTheLinksWrittenPlain(t *testing.T) {
	text := "# Idea\n\nSee [[plan|the plan]].\n"
	wk, _, call := fileNoteAcrossWikiWith(t, &text)
	target := layouttest.Space("dev", "x")
	got, err := call(target, "")
	yes := fileNoteAcrossConfirm(err)
	if yes == "" || !strings.Contains(fmt.Sprint(err), "plain text or lead to no page: [[plan|the plan]].") {
		t.Fatalf("an append into dev without confirm: %q, %v; want the question naming the link", got, err)
	}
	if got, err := call(target, yes); err != nil {
		t.Fatalf("the append with its confirm: %q, %v", got, err)
	}
	page, _, err := wk.Access.PageStore().Read(context.Background(), target)
	if err != nil || !strings.Contains(page, "See the plan.") || strings.Contains(page, "[[") {
		t.Errorf("dev/x reads %q, %v", page, err)
	}
}

// A link put into the note after the question was asked is no yes to the
// append: the confirm of the earlier question asks again, with a fresh
// confirm, and dev/x doesn't change.
func TestFileNoteAppendConfirmBeforeALinkAsksAgain(t *testing.T) {
	text := "# Idea\n\nSee [[plan|the plan]].\n"
	wk, note, call := fileNoteAcrossWikiWith(t, &text)
	target := layouttest.Space("dev", "x")
	_, err := call(target, "")
	yes := fileNoteAcrossConfirm(err)
	if yes == "" {
		t.Fatalf("an append into dev without confirm: %v; want the question", err)
	}
	wikitest.WritePageNow(t, wk, note, "# Idea\n\nSee [[plan|the plan]] [[late]].\n")
	got, err := call(target, yes)
	again := fileNoteAcrossConfirm(err)
	if again == "" || again == yes {
		t.Fatalf("the old confirm after a link was put in: %q, %v; want asked again with a fresh confirm", got, err)
	}
	if page, _, rerr := wk.Access.PageStore().Read(context.Background(), target); rerr != nil || page != "# X\n" {
		t.Errorf("dev/x reads %q, %v; want it unchanged", page, rerr)
	}
}
