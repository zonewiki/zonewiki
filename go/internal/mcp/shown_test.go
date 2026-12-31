package mcp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

const (
	shownThis    = "\nStrangers with a link read this page."
	shownUnknown = "it can't be told now whether strangers with a link read this page."
)

// shownWiki: a wiki with history and share links on, main/f/ open by a link
// of alice's.
func shownWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/f/a": "# A\n\nold text\n", "main/f/b": "# B\n\nold [[x]] text\n",
		"main/f/hid": "---\ntags: [noshare]\n---\n# Hid\n", "main/x": "# X\n\nold text\n", "main/y": "# Y\n"})
	wk.Store.Cfg.Caps.History, wk.Store.Cfg.ShareLinks = true, true
	storetest.GitOn(t, wk.Store)
	wikitest.WithUsers(t, wk, "alice", "bob")
	wikitest.Share(t, wk, "alice", "main/f/", 7)
	return wk
}

// shownDamage: which share links are open can't be told any more.
func shownDamage(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, ".zone", "share-links"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// shownCall: the tool's answer to alice.
func shownCall(t *testing.T, wk *wiki.Wiki, tool string, args map[string]any) string {
	t.Helper()
	text, failed := spacedToolsCall(t, wk, tool, args, access.AsUser("alice"))
	if failed {
		t.Fatalf("%s %v: %s", tool, args, text)
	}
	return text
}

// Every tool that puts a page where a share link shows it ends its answer
// with that, as the page is after the write; one elsewhere says nothing.
func TestAWriteSaysWhoReadsThePageByLink(t *testing.T) {
	t.Parallel()
	wk := shownWiki(t)
	note := func() string {
		text := shownCall(t, wk, "write_page", map[string]any{"note": true, "content": "# Idea\n\nx\n"})
		if strings.Contains(text, "trangers") {
			t.Errorf("a note: %s", text)
		}
		slug, _, _ := strings.Cut(strings.TrimPrefix(text, "Created note "), " ")
		return slug
	}
	yes := func(tool string, args map[string]any) map[string]any {
		text, failed := spacedToolsCall(t, wk, tool, args, access.AsUser("alice"))
		if args["confirm"] = strings.Trim(fileNoteAcrossConfirm(errors.New(text)), `"`); !failed || args["confirm"] == "" {
			t.Fatalf("%s asks nothing: %s", tool, text)
		}
		return args
	}
	for _, c := range []struct {
		tool string
		args func() map[string]any
		want string // the answer's end; "": no word of strangers
	}{
		{"write_page", func() map[string]any { return map[string]any{"slug": "main/f/new", "content": "# New\n"} }, shownThis},
		{"write_page", func() map[string]any { return map[string]any{"slug": "main/new", "content": "# New\n"} }, ""},
		{"edit_page", func() map[string]any {
			return map[string]any{"slug": "main/f/a", "old_string": "# A", "new_string": "# AA"}
		}, shownThis},
		{"append_to_page", func() map[string]any { return map[string]any{"slug": "main/f/a", "content": "[[tasks: tag=old]]"} }, shownThis},
		{"append_to_page", func() map[string]any { return map[string]any{"slug": "main/f/hid", "content": "more"} }, ""},
		{"edit_page", func() map[string]any {
			return map[string]any{"slug": "main/f/hid", "old_string": "noshare", "new_string": "open"}
		}, shownThis},
		{"edit_page", func() map[string]any {
			return map[string]any{"slug": "main/f/hid", "old_string": "[open]", "new_string": "[noshare]"}
		}, ""},
		{"replace_in_pages", func() map[string]any {
			return map[string]any{"find": "old text", "replace": "new text", "under": "main", "dry_run": false}
		}, "\nStrangers with a link read main/f/a."},
		{"rename_task_tag", func() map[string]any { return map[string]any{"tag": "old", "new_tag": "fresh"} }, shownThis},
		{"rename_page", func() map[string]any {
			return yes("rename_page", map[string]any{"slug": "main/y", "new_slug": "main/f/y"})
		}, shownThis},
		{"rename_page", func() map[string]any { return map[string]any{"slug": "main/x", "new_slug": "main/xx"} }, "\nStrangers with a link read main/f/b."}, // its link follows
		{"file_note", func() map[string]any { return yes("file_note", map[string]any{"slug": note(), "page": "main/f/a"}) }, shownThis},
		{"file_note", func() map[string]any {
			return yes("file_note", map[string]any{"slug": note(), "folder": "main/f", "name": "idea"})
		}, shownThis},
		{"upload_file", func() map[string]any {
			return map[string]any{"filename": "a.txt", "text": "a", "page": "main/f/a"}
		}, shownThis},
		{"upload_file", func() map[string]any { return map[string]any{"filename": "a.txt", "page": "main/f/a"} }, shownThis}, // a ticket
		{"upload_file", func() map[string]any { return map[string]any{"filename": "a.md", "text": "a"} }, ""},
		{"delete_page", func() map[string]any { return map[string]any{"slug": "main/f/idea"} }, ""},
		{"restore_page", func() map[string]any {
			return map[string]any{"slug": "main/f/idea", "version": string(shownVersion(t, wk, "main/f/idea", 1).ID)}
		}, shownThis},
		{"undo_changes", func() map[string]any {
			return map[string]any{"versions": []string{shownVersion(t, wk, "main/f/new", 0).String()}}
		}, ""}, // made: taken away
		{"undo_changes", func() map[string]any {
			return map[string]any{"versions": []string{shownVersion(t, wk, "main/f/new", 0).String()}}
		}, shownThis},
		{"read_page", func() map[string]any { return map[string]any{"slug": "main/f/a"} }, ""},
	} {
		args := c.args()
		text := shownCall(t, wk, c.tool, args)
		if c.want == "" && strings.Contains(text, "trangers") || !strings.HasSuffix(text, c.want) || strings.Count(text, "trangers") > 1 {
			t.Errorf("%s %v ends otherwise than with %q:\n%s", c.tool, args, c.want, text)
		}
	}
}

// shownVersion: the version of slug that is back newer ones ago.
func shownVersion(t *testing.T, wk *wiki.Wiki, slug string, back int) storage.VersionAt {
	t.Helper()
	log, err := wk.Pages.PageLog(access.AsUser("alice"), false, wk.Access.PagePathKey(slug))
	if err != nil || len(log) <= back {
		t.Fatal(log, err)
	}
	return log[back].Sha
}

// Of many pages a bounded number is named.
func TestAWriteOfManyPagesNamesSomeReadByLink(t *testing.T) {
	t.Parallel()
	wk := shownWiki(t)
	for i := range shownNamed + 1 {
		shownCall(t, wk, "write_page", map[string]any{"slug": fmt.Sprintf("main/g/p%02d", i), "content": "# P\n"})
	}
	wikitest.Share(t, wk, "alice", "main/g/", 7)
	text := shownCall(t, wk, "replace_in_pages", map[string]any{"find": "# P", "replace": "# Q", "under": "main/g", "dry_run": false})
	if !strings.HasSuffix(text, ", main/g/p09 and more.") || !strings.Contains(text, "\nStrangers with a link read main/g/p00, ") {
		t.Errorf("answered %s", text)
	}
}

// Where it can't be told, the answer says so and the write stands; who isn't
// told of links hears nothing, nor does anyone with share links off.
func TestAWriteSaysWhereItCantTellWhoReadsByLink(t *testing.T) {
	t.Parallel()
	wk := shownWiki(t)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	shownDamage(t, wk)
	edit := func(n int) map[string]any {
		return map[string]any{"slug": "main/f/a", "content": fmt.Sprint("line ", n)}
	}
	if text := shownCall(t, wk, "append_to_page", edit(1)); !strings.HasSuffix(text, shownUnknown) || !strings.HasPrefix(text, "Appended to page") {
		t.Errorf("damaged: %s", text)
	}
	if text := toolsFor(wk).shownSaid([]string{"main/f/a", "main/x"}, access.AsUser("alice"), true); !strings.HasSuffix(text, "read all of these pages.") {
		t.Errorf("damaged, of two pages: %q", text)
	}
	if text := toolsFor(wk).shownSaid([]string{"main/f/a"}, asker.Asker{}, true); text != "" {
		t.Errorf("who has no account is told %q", text)
	}
	for _, c := range []struct {
		args map[string]any
		want string // the answer's end; "": no word of strangers
	}{
		{map[string]any{"filename": "n.md", "text": "a", "page": "main/f/a"}, "\nWhat was written stands, but " + shownUnknown},
		{map[string]any{"filename": "n.md", "page": "main/f/a"}, "\nIt" + strings.TrimPrefix(shownUnknown, "it")}, // a ticket: nothing is written yet
		{map[string]any{"filename": "n.md", "text": "a"}, ""},
	} {
		if text := shownCall(t, wk, "upload_file", c.args); !strings.HasSuffix(text, c.want) || strings.Count(text, "trangers") != min(len(c.want), 1) {
			t.Errorf("damaged, upload_file %v ends otherwise than with %q:\n%s", c.args, c.want, text)
		}
	}
	wk.Store.Cfg.ShareLinks = false
	for tool, args := range map[string]map[string]any{"append_to_page": edit(2), "upload_file": {"filename": "a.txt", "text": "a", "page": "main/f/a"}} {
		if text := shownCall(t, wk, tool, args); strings.Contains(text, "trangers") {
			t.Errorf("%s with share links off: %s", tool, text)
		}
	}
}

// A page the asker can't see, rewritten with theirs as its link follows, is
// none the answer tells of, by its form neither: not where strangers read
// theirs, nor where that can't be told.
func TestAWriteTellsNothingOfAHiddenPageItReached(t *testing.T) {
	t.Parallel()
	wk := shownWiki(t)
	wikitest.WithGroups(t, wk, nil, "alice:ops", "bob:dev")
	hidden := "# Secret\n\n[[/main/f/a]]\n"
	wikitest.LandTexts(t, wk, "bob", "Create", map[string]*string{"dev/secret.md": &hidden})
	if text := shownCall(t, wk, "rename_page", map[string]any{"slug": "main/f/a", "new_slug": "main/f/aa"}); !strings.HasSuffix(text, shownThis) || strings.Contains(text, "secret") {
		t.Errorf("renamed, ends otherwise than with %q:\n%s", shownThis, text)
	}
	if text, err := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, "dev", "secret.md")); err != nil || !strings.Contains(string(text), "main/f/aa") {
		t.Fatalf("the hidden page's link didn't follow: %q, %v", text, err)
	}
	shownDamage(t, wk) // a rename is refused now, a write that lands isn't
	if text := toolsFor(wk).shownSaid([]string{"dev/secret", "main/f/aa"}, access.AsUser("alice"), true); !strings.HasSuffix(text, shownUnknown) {
		t.Errorf("damaged: %q", text)
	}
}

// A write that failed with its page in place says it beside the error, which
// stays what it was; one that left nothing says nothing.
func TestAFailedWriteSaysWhoReadsWhatItLeft(t *testing.T) {
	t.Parallel()
	wk := shownWiki(t)
	tl, alice := toolsFor(wk), access.AsUser("alice")
	fails := pagefiles.NotCommitted(storage.ErrNotCommitted)
	for _, writes := range []bool{true, false} {
		row := sayingShown(map[string]mcpTool{"x": {Write: func(tl *Tools, ph shared.PagesHeld, _ jsonobj.Obj, _ string, user asker.Asker) (string, error) {
			if writes {
				if err := tl.wk.Pages.CreatePageOp(ph, user, "main/f/left", "# Left\n", ""); err != nil {
					t.Fatal(err)
				}
			}
			return "", fails
		}}})["x"]
		_, err := writeHeld(tl, row.Write, nil, "", alice)
		without, said := ShownOf(err)
		if without != fails || !errors.Is(err, storage.ErrNotCommitted) || (said == shownThis) != writes || !writes && said != "" {
			t.Errorf("wrote %v: %v says %q", writes, err, said)
		}
	}
	// The door's words of whatever error it was, before what is said.
	odd := errors.New("/srv/wiki: odd")
	if got := WithShownSaid(odd, ""); got != odd {
		t.Errorf("nothing to say: %v", got)
	}
	if got := WithShownSaid(ToolErr("No."), shownThis); got.Error() != "No."+shownThis {
		t.Errorf("a refusal: %v", got)
	}
	var te *toolError
	if got := WithShownSaid(odd, shownThis); !errors.As(got, &te) || !strings.HasSuffix(te.msg, shownThis) || strings.Contains(te.msg, "/srv") {
		t.Errorf("an error without words: %v", got)
	}
}
