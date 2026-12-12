package mcp

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// storeReadsArgs: a tool's arguments, each a string.
func storeReadsArgs(kv ...string) jsonobj.Obj {
	o := jsonobj.Obj{}
	for i := 0; i+1 < len(kv); i += 2 {
		o[kv[i]], _ = json.Marshal(kv[i+1])
	}
	return o
}

// A page whose file can't be looked at (a folder in its place) is neither
// there nor missing to the tools: read_page answers an error, not "No
// page", and write_page makes no new page of its name.
func TestAPageThatCantBeLookedAtIsNoMissingPage(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"a": "# A\n"})
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "b.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	tl, user := toolsFor(wk), wiki.AsUser("")
	_, err := tl.readPage(storeReadsArgs("slug", "b"), "", user)
	if te := (*toolError)(nil); err == nil || errors.As(err, &te) {
		t.Errorf("read_page of a page that can't be looked at: %v", err)
	}
	_, err = tl.writePage(storeReadsArgs("slug", "b", "content", "# B\n"), "", user)
	if err == nil || !strings.Contains(err.Error(), "couldn't be told") {
		t.Errorf("write_page over a page that can't be looked at: %v", err)
	}
	if got, err := tl.readPage(storeReadsArgs("slug", "a"), "", user); err != nil || !strings.Contains(got, "# A") {
		t.Errorf("read_page a: %q, %v", got, err)
	}
}

// Where the pages can't be listed as a whole (the wiki's folder gone),
// list_pages answers an error, never a wiki without pages.
func TestListPagesSaysThePagesCouldntBeListed(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"a": "# A\n"})
	tl, user := toolsFor(wk), wiki.AsUser("")
	if got, err := tl.listPages(jsonobj.Obj{}, "", user); err != nil || !strings.Contains(got, "a") {
		t.Fatalf("list_pages before: %q, %v", got, err)
	}
	gone := wk.Cfg.Data + ".gone"
	if err := os.Rename(wk.Cfg.Data, gone); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Rename(gone, wk.Cfg.Data) })
	if got, err := tl.listPages(jsonobj.Obj{}, "", user); err == nil {
		t.Errorf("list_pages: %q", got)
	}
}

// A page the user can't see is "No page" to the tools even where its file
// can't be looked at (a folder in its place): an error there would tell
// that something is.
func TestAPageNotSeenThatCantBeLookedAtIsNoPage(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"spaces/~/alice/a": "# A\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	if err := os.MkdirAll(filepath.Join(wk.Cfg.Data, "spaces", "~", "bob", "x.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	tl, alice := toolsFor(wk), wiki.AsUser("alice")
	for name, call := range map[string]func() (string, error){
		"read_page":  func() (string, error) { return tl.readPage(storeReadsArgs("slug", "spaces/~/bob/x"), "", alice) },
		"watch_page": func() (string, error) { return tl.watchPageTool(storeReadsArgs("slug", "spaces/~/bob/x"), "", alice) },
		"write_page": func() (string, error) {
			return tl.writePage(storeReadsArgs("slug", "spaces/~/bob/x", "content", "# X\n"), "", alice)
		},
	} {
		got, err := call()
		if te := (*toolError)(nil); !errors.As(err, &te) || strings.Contains(err.Error(), "couldn't be told") {
			t.Errorf("%s of bob's page that can't be looked at: %q, %v", name, got, err)
		} else if name != "write_page" && !strings.Contains(err.Error(), "No page") {
			t.Errorf("%s: %v", name, err)
		}
	}
}
