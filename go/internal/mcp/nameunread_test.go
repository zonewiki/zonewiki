package mcp

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki/wikitest"
)

// nameUnreadAsks: the page tools that name a page or a folder of dev, by name.
func nameUnreadAsks(tl *Tools) map[string]func(user asker.Asker) (string, error) {
	reads := func(tool func(*Tools, jsonobj.Obj, string, asker.Asker) (string, error), kv ...string) func(asker.Asker) (string, error) {
		return func(user asker.Asker) (string, error) { return tool(tl, storeReadsArgs(kv...), "", user) }
	}
	return map[string]func(user asker.Asker) (string, error){
		"read_page":           reads((*Tools).readPage, "slug", "dev/b"),
		"read_page, none":     reads((*Tools).readPage, "slug", "dev/nosuch"),
		"history":             reads((*Tools).history, "slug", "dev/b"),
		"read_guides, folder": reads((*Tools).readGuides, "slug", "dev/f/"),
		"read_guides, page":   reads((*Tools).readGuides, "slug", "dev/b"),
		"write_page": func(user asker.Asker) (string, error) {
			return writeHeld(tl, (*Tools).writePage, storeReadsArgs("slug", "dev/new", "content", "# N\n"), "", user)
		},
		"edit_page": func(user asker.Asker) (string, error) {
			return writeHeld(tl, (*Tools).editPageTool, storeReadsArgs("slug", "dev/b", "old_string", "B", "new_string", "C"), "", user)
		},
		"rename_page, a folder into": func(user asker.Asker) (string, error) {
			return writeHeld(tl, (*Tools).renamePageTool, storeReadsArgs("slug", "main/f/", "new_slug", "dev/f"), "", user)
		},
		"guide": func(user asker.Asker) (string, error) {
			text, _, err := tl.guidePage("dev/AGENTS", user)
			return text, err
		},
	}
}

// With dev's folder shut each tool that names a page there tells bob, who
// sees dev, that nothing was done as the pages couldn't be listed, not "No
// page"; who doesn't see dev is answered as with dev whole.
func TestAToolNamingAPageThatCantBeReadSaysSoToWhoSeesIt(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	wk, tl := guidesApartWiki(t)
	text := "# X\n"
	wikitest.LandTexts(t, wk, "bob", "Add main/f/x", map[string]*string{"main/f/x.md": &text})
	asks, before := nameUnreadAsks(tl), map[string]string{}
	said := func(text string, err error) string {
		if err != nil {
			return text + "\nerror: " + err.Error()
		}
		return text
	}
	for name, ask := range asks {
		for who, user := range guidesApartAskers() {
			before[name+who] = said(ask(user))
		}
	}
	if got := before["read_page"+"alice"]; !strings.Contains(got, `No page "dev/b"`) {
		t.Fatalf("alice's read_page: %s", got)
	}
	unlistedShut(t, wk, "dev")
	for name, ask := range asks {
		if got, err := ask(access.AsUser("bob")); err == nil || got != "" || !strings.HasSuffix(err.Error(), pagesUnlisted) {
			t.Errorf("%s, bob: %q, %v; want %q", name, got, err, pagesUnlisted)
		}
		for who, user := range guidesApartAskers() {
			if got := said(ask(user)); got != before[name+who] {
				t.Errorf("%s, %s: %s\nwant as before: %s", name, who, got, before[name+who])
			}
		}
	}
}
