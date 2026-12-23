package mcp

import (
	"encoding/json"
	"maps"
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

const oldSlugTable = "\tmain\nspaces/dev\tdev\nspaces/~/alice\t~/alice/home\nspaces\t\n"

// oldSlugWiki: a wiki the format moved: alice in dev, bob in the main
// space alone; with the redirect table or without, and
// a history.
func oldSlugWiki(t *testing.T, table string) *wiki.Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wikitest.OnDiskOnly(t, "each space's repository")
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	alice := access.AsUser("alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, slug := range []string{"main/garden/beds", "main/dev/only", "main/dev/both", "main/dev/sub/x", "dev/both", "dev/plan", "dev/deep/y", "~/alice/home/a"} {
			if err := wk.Pages.CreatePageOp(ph, alice, slug, "# Words of "+slug+"\n", ""); err != nil {
				t.Fatal(slug, err)
			}
		}
	})
	if table != "" {
		wikitest.WithRedirects(t, wk, table)
	}
	storetest.GitOn(t, wk.Store)
	return wk
}

type oldSlugCall struct {
	tool string
	args map[string]any
}

func (c oldSlugCall) String() string { b, _ := json.Marshal(c.args); return c.tool + string(b) }

// oldSlugReads: every tool that reads by a slug or a folder, asked for the
// page and the folder.
func oldSlugReads(page, folder string) []oldSlugCall {
	return []oldSlugCall{
		{"read_page", map[string]any{"slug": page}},
		{"history", map[string]any{"slug": page}},
		{"read_guides", map[string]any{"slug": page}},
		{"read_guides", map[string]any{"slug": folder + "/"}},
		{"list_pages", map[string]any{"under": folder}},
		{"grep_wiki", map[string]any{"pattern": "Words", "under": folder}},
		{"check_links", map[string]any{"under": folder}},
		{"history", map[string]any{"under": folder}},
		{"search_wiki", map[string]any{"query": "Words", "under": folder}},
	}
}

// oldSlugWrites: every tool that changes something by a slug.
func oldSlugWrites(page, folder string) []oldSlugCall {
	return []oldSlugCall{
		{"write_page", map[string]any{"slug": page, "content": "# New"}},
		{"write_page", map[string]any{"slug": page, "content": "# New", "overwrite": true}},
		{"edit_page", map[string]any{"slug": page, "old_string": "Words", "new_string": "Other"}},
		{"append_to_page", map[string]any{"slug": page, "content": "more"}},
		{"rename_page", map[string]any{"slug": page, "new_slug": "main/elsewhere"}},
		{"delete_page", map[string]any{"slug": page}},
		{"restore_page", map[string]any{"slug": page, "version": "1a2b3c4"}},
		{"upload_file", map[string]any{"filename": "a.txt", "text": "x", "page": page}},
		{"watch_page", map[string]any{"slug": page}},
		{"tell", map[string]any{"slug": page, "to": "bob"}},
		{"rename_page", map[string]any{"slug": folder + "/", "new_slug": "main/elsewhere"}},
		{"replace_in_pages", map[string]any{"find": "Words", "replace": "Other", "under": folder}},
		{"replace_in_pages", map[string]any{"find": "Words", "replace": "Other", "under": folder, "dry_run": false}},
		{"watch_page", map[string]any{"slug": folder + "/"}},
	}
}

// oldSlugAliceLess: alice's connection given spaces alone, without her own.
func oldSlugAliceLess(spaces ...string) asker.Asker {
	return access.Less{NoPrivate: true, Spaces: &spaces}.Asker("alice")
}

// A read of an old address is answered with the page, or the folder, and a
// line that says its address now; who may not see it gets the answer of a
// wiki without the table, byte for byte.
func TestMCPOldSlugReadSeenUnseen(t *testing.T) {
	with, without := oldSlugWiki(t, oldSlugTable), oldSlugWiki(t, "")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	moved := []struct{ page, folder, nowPage, nowFolder string }{
		{"garden/beds", "garden", "main/garden/beds", "main/garden"},
		{"http://wiki.example/page/Garden/Beds#top", "garden", "main/garden/beds", "main/garden"},
		{"spaces/dev/plan", "spaces/dev/deep", "dev/plan", "dev/deep"},
		{"spaces/~/alice/a.md", "spaces/~/alice", "~/alice/home/a", "~/alice/home"},
	}
	for _, m := range moved {
		for _, c := range oldSlugReads(m.page, m.folder) {
			text, failed := spacedToolsCall(t, with, c.tool, c.args, alice)
			line, rest, _ := strings.Cut(text, "\n")
			page, folder := "the page is "+m.nowPage+" now.", "the folder is "+m.nowFolder+"/ now."
			if failed || !strings.Contains(line, "is an old address: ") || !strings.Contains(line, page) && !strings.Contains(line, folder) || rest == "" {
				t.Errorf("%s: %v, %q", c, failed, text)
			}
		}
	}
	unseen := []struct {
		name         string
		who          asker.Asker
		page, folder string
	}{
		{"bob, not in dev", bob, "spaces/dev/plan", "spaces/dev"},
		{"bob, alice's own", bob, "spaces/~/alice/a", "spaces/~/alice"},
		{"alice given main alone, dev", oldSlugAliceLess("main"), "spaces/dev/plan", "spaces/dev"},
		{"alice given main alone, her own", oldSlugAliceLess("main"), "spaces/~/alice/a", "spaces/~/alice"},
		{"alice given dev alone", oldSlugAliceLess("dev"), "garden/beds", "garden"},
		{"no such page", alice, "garden/nosuch", "nosuch"},
	}
	for _, u := range unseen {
		calls := append(oldSlugReads(u.page, u.folder), oldSlugWrites(u.page, u.folder)...)
		for _, c := range append(calls, oldSlugCall{"read_file", map[string]any{"url": "_assets/a.txt", "page": u.page}}) {
			got, failed := spacedToolsCall(t, with, c.tool, c.args, u.who)
			want, wantFailed := spacedToolsCall(t, without, c.tool, c.args, u.who)
			if got != want || failed != wantFailed {
				t.Errorf("%s, %s: %q, without the table %q", u.name, c, got, want)
			}
		}
	}
}

// A file linked relative to a page is read by the page's old address too.
func TestMCPOldSlugReadsThePagesFile(t *testing.T) {
	wk, alice := oldSlugWiki(t, oldSlugTable), access.AsUser("alice")
	if text, failed := spacedToolsCall(t, wk, "upload_file", map[string]any{"filename": "a.txt", "text": "the file", "page": "dev/plan"}, alice); failed {
		t.Fatal(text)
	}
	text, failed := spacedToolsCall(t, wk, "read_file", map[string]any{"url": "_assets/a.txt", "page": "spaces/dev/plan"}, alice)
	if failed || !strings.Contains(text, "the page is dev/plan now.") || !strings.Contains(text, "the file") {
		t.Errorf("%v, %q", failed, text)
	}
	// dev/both is there now: a file it lacks isn't looked for on main/dev/both.
	if text, failed := spacedToolsCall(t, wk, "upload_file", map[string]any{"filename": "m.txt", "text": "main's", "page": "main/dev/both"}, alice); failed {
		t.Fatal(text)
	}
	for page, want := range map[string]string{"dev/both": "No such file", "dev/only": "main's"} {
		if text, _ := spacedToolsCall(t, wk, "read_file", map[string]any{"url": "../_assets/m.txt", "page": page}, alice); !strings.Contains(text, want) {
			t.Errorf("read_file on %s: %q, want %q", page, text, want)
		}
	}
}

// No tool writes through an old address: the refusal names the one now, and
// nothing is changed.
func TestMCPOldSlugWriteRefusedNamesNew(t *testing.T) {
	wk, alice := oldSlugWiki(t, oldSlugTable), access.AsUser("alice")
	before := wikitest.DoorsFiles(t, wk)
	for _, m := range []struct{ page, folder, nowPage, nowFolder string }{
		{"garden/beds", "garden", "main/garden/beds", "main/garden/"},
		{"spaces/dev/plan", "spaces/dev/deep", "dev/plan", "dev/deep/"},
		{"spaces/~/alice/a", "spaces/~/alice", "~/alice/home/a", "~/alice/home/"},
	} {
		for _, c := range oldSlugWrites(m.page, m.folder) {
			text, failed := spacedToolsCall(t, wk, c.tool, c.args, alice)
			if !failed || !strings.HasPrefix(text, "Nothing was done: ") || !strings.Contains(text, " is "+m.nowPage+" now.") && !strings.Contains(text, " is "+m.nowFolder+" now.") {
				t.Errorf("%s: %v, %q", c, failed, text)
			}
		}
	}
	// A restore where alice may write, but no page ever was.
	if text, failed := spacedToolsCall(t, wk, "restore_page", map[string]any{"slug": "dev/only", "version": "1a2b3c4"}, alice); !failed || !strings.Contains(text, "the page is main/dev/only now.") {
		t.Errorf("restore_page: %v, %q", failed, text)
	}
	if now := wikitest.DoorsFiles(t, wk); !maps.Equal(now, before) {
		t.Error("a refused write changed a file")
	}
}

// A page now at the old address wins, for a read and a write; so does a new
// one, where the user writes at that name; and a folder with pages.
func TestMCPOldSlugAPageThereWins(t *testing.T) {
	wk, alice := oldSlugWiki(t, oldSlugTable), access.AsUser("alice")
	call := func(tool string, args map[string]any) string {
		t.Helper()
		text, failed := spacedToolsCall(t, wk, tool, args, alice)
		if failed || strings.Contains(text, "old address") {
			t.Errorf("%s: %v, %q", oldSlugCall{tool, args}, failed, text)
		}
		return text
	}
	for _, c := range oldSlugReads("dev/both", "dev") {
		call(c.tool, c.args)
	}
	if text := call("read_page", map[string]any{"slug": "dev/both"}); !strings.Contains(text, "# Words of dev/both") {
		t.Errorf("read_page: %q", text)
	}
	call("append_to_page", map[string]any{"slug": "dev/both", "content": "more"})
	if text, _ := spacedToolsCall(t, wk, "read_page", map[string]any{"slug": "dev/only"}, alice); !strings.Contains(text, "the page is main/dev/only now.") {
		t.Errorf("read_page of a name in dev without a page: %q", text)
	}
	call("read_guides", map[string]any{"slug": "dev/only"}) // the guides of a page she may write there
	call("read_guides", map[string]any{"slug": "dev/sub/"})
	for _, slug := range []string{"spaces/~/dev/plan", "spaces/~/dev/Plan"} { // the user dev's, not the space's
		if text, failed := spacedToolsCall(t, wk, "read_page", map[string]any{"slug": slug}, alice); !failed || !strings.HasPrefix(text, "No page ") {
			t.Errorf("read_page %s: %q", slug, text)
		}
	}
	call("write_page", map[string]any{"slug": "dev/only", "content": "# Mine"})
	if text := call("read_page", map[string]any{"slug": "dev/only"}); !strings.Contains(text, "# Mine") {
		t.Errorf("the new page: %q", text)
	}
	for _, slug := range []string{"main/dev/only", "main/dev/both"} {
		if text := call("read_page", map[string]any{"slug": slug}); !strings.Contains(text, "# Words of "+slug+"\n") {
			t.Errorf("%s was changed: %q", slug, text)
		}
	}
	// A deleted page's own history wins, and its folder's.
	call("write_page", map[string]any{"slug": "dev/sub/x", "content": "# Gone"})
	call("delete_page", map[string]any{"slug": "dev/sub/x"})
	call("history", map[string]any{"slug": "dev/sub/x"})
	call("history", map[string]any{"under": "dev/sub"})
}

// What an assistant is told on connecting, and by the tools, names the
// folders pages are kept in now, and none of the layout before.
func TestMCPInstructionsNameMainAndHome(t *testing.T) {
	wk := oldSlugWiki(t, "")
	for user, want := range map[string]string{
		"bob":   "who sees it: ~/bob/home/ only this user, main/ everyone who uses the wiki.",
		"alice": "who sees it: ~/alice/home/ only this user, dev/ the people in that space, main/ everyone who uses the wiki.",
	} {
		if text := toolsFor(wk).instructionsWithGuide(access.AsUser(user)); !strings.Contains(text, want) || strings.Contains(text, "spaces/") {
			t.Errorf("%s: %q lacks %q, or names spaces/", user, text, want)
		}
	}
	if tools := string(mcpToolsJSON); strings.Contains(tools, "spaces/") || !strings.Contains(tools, "(main/, dev/, ~/<user>/home/)") {
		t.Error("the tools' descriptions don't name the spaces' folders")
	}
}
