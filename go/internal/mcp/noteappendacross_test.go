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
	"zonewiki/internal/wiki/wikitest"
)

// file_note appending alice's note to a page of dev asks the move's
// question first, nothing written, its hint naming the confirm to send;
// sent with that confirm it appends and the note is gone.
func TestFileNoteAppendIntoAnotherSpaceAsksFirst(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	tl, alice, target := toolsFor(wk), access.AsUser("alice"), layouttest.Space("dev", "x")
	var note string
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := wk.Pages.CreatePageOp(ph, alice, target, "# X\n", ""); err != nil {
			t.Fatal(err)
		}
		var err error
		if note, err = wk.Pages.CreateQuicknote(ph, alice, "idea", nil, ""); err != nil {
			t.Fatal(err)
		}
	})
	call := func(confirm string) (string, error) {
		return writeHeld(tl, (*Tools).fileNote, jsonobj.Obj{"slug": json.RawMessage(strconv.Quote(note)),
			"page": json.RawMessage(strconv.Quote(target)), "confirm": json.RawMessage(strconv.Quote(confirm))}, "", alice)
	}
	got, err := call("")
	m := regexp.MustCompile(`confirm=("[^"]*")`).FindStringSubmatch(fmt.Sprint(err))
	if m == nil {
		t.Fatalf("an append into dev without confirm: %q, %v; want the question with its confirm", got, err)
	}
	if _, serr := wk.Access.PageStore().Stat(context.Background(), note); serr != nil {
		t.Fatalf("the asked append took the note: %v", serr)
	}
	yes, _ := strconv.Unquote(m[1])
	if got, err := call(yes); err != nil {
		t.Fatalf("the append with its confirm: %q, %v", got, err)
	}
	if _, serr := wk.Access.PageStore().Stat(context.Background(), note); serr == nil {
		t.Error("the note is still there")
	}
}
