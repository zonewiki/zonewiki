package mcp

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// formerAddressWiki: a wiki Zonewiki 0.9 changed to format 4, its
// .zone/redirects beside it: root an admin, alice in dev, bob in the main
// space alone; with a history.
func formerAddressWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "root", "alice:dev", "bob")
	wk.Store.Settings().Users["root"].Role = people.RoleAdmin
	alice := access.AsUser("alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, slug := range []string{"main/garden/beds", "main/dev/only", "main/dev/sub/x", "dev/plan", "dev/deep/y", "~/alice/home/a"} {
			if err := wk.Pages.CreatePageOp(ph, alice, slug, "# Words of "+slug+"\n", ""); err != nil {
				t.Fatal(slug, err)
			}
		}
	})
	table := "\tmain\nspaces/dev\tdev\nspaces/~/alice\t~/alice/home\nspaces\t\n"
	wikitest.RestartedWith(t, wk, "redirects", func(path string) error { return os.WriteFile(path, []byte(table), 0o600) })
	storetest.GitOn(t, wk.Store)
	return wk
}

type formerAddressCall struct {
	tool string
	args map[string]any
}

func (c formerAddressCall) String() string { b, _ := json.Marshal(c.args); return c.tool + string(b) }

// formerAddressReads: every tool that reads by a slug or a folder, asked for the
// page and the folder.
func formerAddressReads(page, folder string) []formerAddressCall {
	return []formerAddressCall{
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

// formerAddressWrites: every tool that changes something by a slug.
func formerAddressWrites(page, folder string) []formerAddressCall {
	return []formerAddressCall{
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

// formerAddressAliceLess: alice's connection given spaces alone, without her own.
func formerAddressAliceLess(spaces ...string) asker.Asker {
	return access.Less{NoPrivate: true, Spaces: &spaces}.Asker("alice")
}

// A page's or a folder's address from before format 4 is to every tool a
// name that never was: the same words for one whose page now the asker
// sees, one they don't, and none, and nothing says where it went.
func TestMCPAFormerAddressAnswersAsOneThatNeverWas(t *testing.T) {
	wk := formerAddressWiki(t)
	for name, who := range map[string]asker.Asker{"root": access.AsUser("root"), "alice": access.AsUser("alice"), "bob": access.AsUser("bob"),
		"alice given main alone": formerAddressAliceLess("main"), "alice given dev alone": formerAddressAliceLess("dev")} {
		for _, c := range []struct{ page, folder, neverPage, neverFolder string }{
			{"garden/beds", "garden", "garden/bedx", "gardex"},
			{"http://wiki.example/page/Garden/Beds#top", "garden", "http://wiki.example/page/Garden/Bedx#top", "gardex"},
			{"spaces/dev/plan", "spaces/dev", "spaces/dev/plax", "spaces/dex"},
			{"spaces/dev/plan", "spaces/dev/deep", "spaces/dex/plan", "spaces/dev/deex"},
			{"spaces/~/alice/a", "spaces/~/alice", "spaces/~/alice/z", "spaces/~/alicx"},
			{"dev/only", "dev/sub", "dev/onlx", "dev/sux"}, // names in a space of alice's
		} {
			as := strings.NewReplacer(c.page, "PAGE", c.neverPage, "PAGE", "garden/beds", "SLUG", "garden/bedx", "SLUG",
				"Garden/Beds", "SLUG", "Garden/Bedx", "SLUG", c.folder, "FOLDER", c.neverFolder, "FOLDER").Replace
			former, never := formerAddressReads(c.page, c.folder), formerAddressReads(c.neverPage, c.neverFolder)
			if c.page != "dev/only" { // a write there makes a page
				former = append(former, formerAddressWrites(c.page, c.folder)...)
				never = append(never, formerAddressWrites(c.neverPage, c.neverFolder)...)
			}
			for i, call := range former {
				got, failed := spacedToolsCall(t, wk, call.tool, call.args, who)
				want, wantFailed := spacedToolsCall(t, wk, never[i].tool, never[i].args, who)
				if as(got) != as(want) || failed != wantFailed {
					t.Errorf("%s, %s: %v, %q,\n%s: %v, %q", name, call, failed, got, never[i], wantFailed, want)
				}
			}
		}
	}
}

// What an assistant is told on connecting, and by the tools, names the
// folders pages are kept in now, and none of the layout before.
func TestMCPInstructionsNameMainAndHome(t *testing.T) {
	wk := formerAddressWiki(t)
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
