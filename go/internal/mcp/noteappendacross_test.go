package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// fileNoteAcrossWiki: a wiki with dev's pages x and y and a note of
// alice's in her personal space; the note's slug, and file_note's call by
// alice appending it to the page given, with the confirm given ("" for
// none).
func fileNoteAcrossWiki(t *testing.T) (*wiki.Wiki, string, func(page, confirm string) (string, error)) {
	t.Helper()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	tl, alice := toolsFor(wk), access.AsUser("alice")
	var note string
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, name := range []string{"x", "y"} {
			if err := wk.Pages.CreatePageOp(ph, alice, layouttest.Space("dev", name), "# X\n", ""); err != nil {
				t.Fatal(err)
			}
		}
		var err error
		if note, err = wk.Pages.CreateQuicknote(ph, alice, "idea", nil, ""); err != nil {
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
