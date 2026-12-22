package mcp

import (
	"reflect"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// The links a tool reports as broken (missingLinks) leave every kind of
// embed alone (the registry's Strip): a [[tasks: …]] in any case and a
// [[task:…]] are no page's name; a wikilink to no page is reported (→ the
// rel it resolves to), one in code is not.
func TestMissingLinksLeaveTheEmbedsAlone(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n"})
	text := "[[tasks: list=todo]] [[Tasks:view=open]] [[task:abcd1234]] [[index]] [[Nowhere]] `[[Code]]`\n"
	got := toolsFor(wk).missingLinks(text, toolsFor(wk).linkPages(access.AsUser("alice")), "main/notes/x", access.AsUser("alice"))
	if want := map[string]string{"[[Nowhere]]": "main/nowhere"}; !reflect.DeepEqual(got, want) {
		t.Errorf("missing: %v, want %v", got, want)
	}
}
