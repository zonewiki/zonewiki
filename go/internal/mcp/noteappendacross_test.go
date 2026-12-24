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
	// main, dev and alice's own space each their own store, as a start
	// keeps them; history on, as a change reaching two spaces needs it.
	wk := wikitest.New(t, map[string]string{layouttest.Space("dev", "x"): "# X\n", layouttest.Space("dev", "y"): "# X\n"})
	wikitest.OnStores(t, wk, "main", "dev", layouttest.Own("alice"))
	wk.Store.Cfg.Caps.History = true
	storetest.GitOn(t, wk.Store)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	tl, alice := toolsFor(wk), access.AsUser("alice")
	var note string
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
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
// question first, nothing written, its refusal saying who will see the
// text and naming the confirm to send. That confirm sent with another page
// is no yes, nor is an older question's for the same page (the note changed
// since): it is asked anew, the note still there. Sent with its own page it
// appends and the note is gone.
func TestFileNoteAppendIntoAnotherSpaceAsksFirst(t *testing.T) {
	wk, note, call := fileNoteAcrossWiki(t)
	target := layouttest.Space("dev", "x")
	got, err := call(target, "")
	yes := fileNoteAcrossConfirm(err)
	if yes == "" {
		t.Fatalf("an append into dev without confirm: %q, %v; want the question with its confirm", got, err)
	}
	if !strings.Contains(err.Error(), "bob") {
		t.Errorf("the refusal doesn't say bob will see the text: %v", err)
	}
	got, err = call(layouttest.Space("dev", "y"), yes)
	if anew := fileNoteAcrossConfirm(err); anew == "" || anew == yes {
		t.Fatalf("dev/x's confirm sent with dev/y: %q, %v; want a question of its own", got, err)
	}
	got, err = call(target, target+"#000000000000")
	if fileNoteAcrossConfirm(err) != yes {
		t.Fatalf("an older question's confirm for dev/x: %q, %v; want it asked again", got, err)
	}
	if _, serr := wk.Access.PageStore().Stat(context.Background(), note); serr != nil {
		t.Fatalf("an asked append took the note: %v", serr)
	}
	if got, err := call(target, yes); err != nil {
		t.Fatalf("the append with its confirm: %q, %v", got, err)
	}
	if _, serr := wk.Access.PageStore().Stat(context.Background(), note); serr == nil {
		t.Error("the note is still there")
	}
}
