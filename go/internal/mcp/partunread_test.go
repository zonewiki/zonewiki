package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki/wikitest"
)

// partUnreadAsks: the reading tools that answer from every page the asker
// sees, by name, with their arguments.
var partUnreadAsks = map[string]struct {
	call func(tl *Tools, args jsonobj.Obj, base string, user asker.Asker) (string, error)
	args jsonobj.Obj
}{
	"grep_wiki":         {(*Tools).grepWiki, storeReadsArgs("pattern", "BUG")},
	"grep_wiki, none":   {(*Tools).grepWiki, storeReadsArgs("pattern", "nowhere")},
	"list_pages":        {(*Tools).listPages, storeReadsArgs()},
	"list_tags":         {(*Tools).listTags, storeReadsArgs()},
	"check_links":       {(*Tools).checkLinks, storeReadsArgs()},
	"check_links under": {(*Tools).checkLinks, storeReadsArgs("under", "main")},
}

// A store alice doesn't see that can't be listed, dev, before main in a
// listing of the whole wiki, changes no answer of hers by a word.
func TestReadingToolsPastAnUnlistedStoreNotSeen(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	wk := wikitest.New(t, map[string]string{"main/a": "---\ntags: garden\n---\n# A\n\nBUG-1 [[gone]]\n", "~/alice/home/a": "# A\n\nBUG-2\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
	text := "# A\n"
	wikitest.LandTexts(t, wk, "bob", "Add dev/a", map[string]*string{"dev/a": &text}) // which makes dev's store
	tl, alice, before := toolsFor(wk), access.AsUser("alice"), map[string]string{}
	for name, ask := range partUnreadAsks {
		got, err := ask.call(tl, ask.args, "", alice)
		if err != nil || strings.Contains(got, "couldn't be read") {
			t.Fatalf("%s, all readable: %q, %v", name, got, err)
		}
		before[name] = got
	}
	unlistedShut(t, wk, "dev")
	for name, ask := range partUnreadAsks {
		if got, err := ask.call(tl, ask.args, "", alice); err != nil || got != before[name] {
			t.Errorf("%s, dev shut: %q, %v; want as before: %q", name, got, err, before[name])
		}
	}
}

// A page of hers that can't be read is said by each tool that reads the
// texts, no place named, beside what the others gave.
func TestReadingToolsSayAPageTheyCouldntRead(t *testing.T) {
	wikitest.OnDiskOnly(t, "a file with a mode")
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nBUG-1 [[gone]]\n", "main/shut": "# S\n\nBUG-2\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	if err := os.Chmod(filepath.Join(wk.Store.Cfg.Data, "main", "shut.md"), 0); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"grep_wiki": "BUG-1", "grep_wiki, none": "No line matches", "list_tags": "No tags in what could be read", "check_links": "[[gone]]"} {
		ask := partUnreadAsks[name]
		got, err := ask.call(toolsFor(wk), ask.args, "", access.AsUser("alice"))
		if err != nil || !strings.Contains(got, want) || !strings.HasSuffix(got, partUnread) || strings.Contains(got, "shut") {
			t.Errorf("%s: %q, %v; want %q and that a part couldn't be read", name, got, err, want)
		}
	}
}

// A folder of hers that can't be listed: list_pages, list_tags and
// check_links give the rest and say so; grep_wiki, whose "no line" it would
// make wrong, refuses.
func TestReadingToolsPastAnUnlistedFolderSeen(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder that can't be read")
	wk := wikitest.New(t, map[string]string{"main/a": "---\ntags: garden\n---\n# A\n\n[[shut/b]]\n", "main/shut/b": "# B\n"})
	wikitest.WithUsers(t, wk, "alice", "bob")
	unlistedShut(t, wk, "main/shut")
	for name, refuses := range map[string]bool{"list_pages": false, "list_tags": false, "check_links": false, "grep_wiki": true} {
		ask := partUnreadAsks[name]
		got, err := ask.call(toolsFor(wk), ask.args, "", access.AsUser("alice"))
		if refuses != (err != nil) || strings.Contains(got, "[[shut/b]]") || !refuses && !strings.HasSuffix(got, partUnread) {
			t.Errorf("%s: %q, %v; want refused %v, else that a part couldn't be read", name, got, err, refuses)
		}
	}
}
