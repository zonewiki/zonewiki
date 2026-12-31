package mcp

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/taskfiles"

	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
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

// The tools that move a page, a folder or a note between spaces, the new
// copy not committed, answer that it is in both places, naming both, and to
// commit the new one before the old one is deleted: no success.
func TestMoveToolsStoppedSayBothPlaces(t *testing.T) {
	quoted := func(kv ...string) jsonobj.Obj {
		o := jsonobj.Obj{}
		for i := 0; i < len(kv); i += 2 {
			o[kv[i]] = json.RawMessage(strconv.Quote(kv[i+1]))
		}
		return o
	}
	alice := access.AsUser("alice")
	old, folder := layouttest.Space("dev", "x"), layouttest.Space("dev", "f")
	for name, c := range map[string]struct {
		run  func(*Tools, shared.PagesHeld, jsonobj.Obj, string, asker.Asker) (string, error)
		args func(note string) jsonobj.Obj
		at   string // "": the note
		to   string // the space whose commits fail
		new  string
	}{
		"a page":          {(*Tools).renamePageTool, func(string) jsonobj.Obj { return quoted("slug", old, "new_slug", "main/x") }, old, "main", "main/x"},
		"a folder":        {(*Tools).renamePageTool, func(string) jsonobj.Obj { return quoted("slug", folder+"/", "new_slug", "main/f/") }, folder, "main", "main/f"},
		"a note filed":    {(*Tools).fileNote, func(note string) jsonobj.Obj { return quoted("slug", note, "folder", "dev", "name", "idea") }, "", "dev", layouttest.Space("dev", "idea")},
		"a note appended": {(*Tools).fileNote, func(note string) jsonobj.Obj { return quoted("slug", note, "page", old) }, "", "dev", old},
	} {
		t.Run(name, func(t *testing.T) {
			wk, note, _ := fileNoteAcrossWiki(t)
			n := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(folder), "n.md")
			if err := errors.Join(os.MkdirAll(filepath.Dir(n), 0o777), os.WriteFile(n, []byte("# N\n"), 0o666)); err != nil {
				t.Fatal(err)
			}
			tl, args := toolsFor(wk), c.args(note)
			if _, err := writeHeld(tl, c.run, args, "", alice); fileNoteAcrossConfirm(err) != "" {
				args["confirm"] = json.RawMessage(strconv.Quote(fileNoteAcrossConfirm(err)))
			}
			branchlocktest.Lock(t, filepath.Join(wk.Store.Cfg.Data, c.to))
			at := cmp.Or(c.at, note)
			got, err := writeHeld(tl, c.run, args, "", alice)
			if got != "" || !errors.Is(err, taskfiles.ErrInBoth) || !strings.Contains(err.Error(), "“"+at+"”") || !strings.Contains(err.Error(), "“"+c.new+"”") ||
				!strings.Contains(err.Error(), "couldn't be committed. First save it again or commit it; only then delete the old one") {
				t.Errorf("answers %q, %v; want that it is in both places", got, err)
			}
		})
	}
}

// rename_page's move that stopped tells neither the name of the place its mover
// was taken out of meanwhile nor the page's there; the other name it says.
func TestMoveToolStoppedKeepsAHiddenName(t *testing.T) {
	alice := access.AsUser("alice")
	for gone, c := range map[string]struct{ says, page, left string }{
		"dev": {"at both its old place and “ops/open”", "secret", "ops"},
		"ops": {"at both “dev/secret” and its new place", "open", "dev"},
	} {
		wk := wikitest.New(t, map[string]string{"dev/secret": "# S\n", "ops/x": "# X\n"})
		wikitest.OnStores(t, wk, "main", "dev", "ops", layouttest.Own("alice"))
		wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "bob:dev,ops")
		wk.Store.Cfg.Caps.History = true
		storetest.GitOn(t, wk.Store)
		tl, args := toolsFor(wk), storeReadsArgs("slug", "dev/secret", "new_slug", "ops/open")
		_, err := writeHeld(tl, (*Tools).renamePageTool, args, "", alice)
		args["confirm"] = json.RawMessage(strconv.Quote(fileNoteAcrossConfirm(err)))
		wikitest.AfterSequenceGain(wk, func() error {
			wikitest.WithGroups(t, wk, nil, "alice:"+c.left, "bob:dev,ops")
			aside := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), "aside")
			return errors.Join(os.RemoveAll(aside), os.WriteFile(aside, nil, 0o600))
		})
		got, err := writeHeld(tl, (*Tools).renamePageTool, args, "", alice)
		if got != "" || !errors.Is(err, taskfiles.ErrInBoth) || !strings.Contains(err.Error(), c.says) || strings.Contains(err.Error(), gone) || strings.Contains(err.Error(), c.page) {
			t.Errorf("alice out of %s: %q, %v, want %q and nothing of %s or %s", gone, got, err, c.says, gone, c.page)
		}
	}
}

// rename_task_tag, its first part not committed, stops there and says
// what isn't made and why, with what its user can't change beside it; no
// commit is said to be made.
func TestRenameTaskTagStoppedSaysWhy(t *testing.T) {
	const why = " everywhere. It is renamed in some spaces only, as what was written in one couldn't be committed: the others keep the old tag. " +
		"Commit it there first (Commit All in Uncommitted Changes), then rename the tag again, and merge the two if asked. "
	for name, c := range map[string]struct{ tag, merge, want string }{
		"renamed": {"old", "false", "Tag #old isn't renamed to #new" + why + "Commits made: 0."},
		"merged, some kept": {"both", "true", "Tag #both isn't merged into #new" + why + "Tasks or pages you can read but not change keep the old tag. " +
			"2 filter tabs or settings for new tasks keep the old tag: you can't change them, or the new name doesn't fit there. Commits made: 0."},
	} {
		t.Run(name, func(t *testing.T) {
			wk := wikitest.New(t, map[string]string{"dev/x": "# X\n", "ops/x": "# X\n"})
			wikitest.OnStores(t, wk, "main", "dev", "ops", layouttest.Own("alice"))
			wk.Store.Cfg.Caps.History = true
			storetest.GitOn(t, wk.Store)
			wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
			entries, err := spaces.ParseSpaceEntries(wk.Store.Settings(), "bob:owns, alice:reads")
			if err == nil {
				err = wk.Access.SetSpaceMembers("", "ops", entries)
			}
			if err != nil {
				t.Fatal(err)
			}
			for rel, text := range map[string]string{
				"main/e.md": "# E\n\n[[tasks: tag=old]]\n\n[[tasks: tag=both]]\n", "dev/e.md": "# E\n\n[[tasks: tag=old]]\n\n[[tasks: tag=both]]\n",
				"ops/e.md":              "# E\n\n[[tasks: tag=both]]\n",
				"ops/_tasks/lists.json": `{"lists": [{"name": "l", "owners": ["bob"], "new": "both", "tabs": [{"name": "T", "filter": "#both"}]}]}`,
			} {
				wikitest.LandTexts(t, wk, "bob", "Add a tag", map[string]*string{rel: &text})
			}
			if c.merge == "true" {
				text := `[{"id":"0a1b2c3d-0000-4000-8000-0000000000d1","title":"Water","tags":["new"],"created_at":"2026-01-01T00:00:00Z"}]`
				wikitest.LandTexts(t, wk, "bob", "Use new", map[string]*string{"main/_tasks/tasks.json": &text})
			}
			for _, key := range []string{"main", "dev"} {
				branchlocktest.Lock(t, filepath.Join(wk.Store.Cfg.Data, key))
			}
			args := storeReadsArgs("tag", c.tag, "new_tag", "new")
			args["merge"] = json.RawMessage(c.merge)
			got, err := writeHeld(toolsFor(wk), (*Tools).renameTaskTag, args, "", access.AsUser("alice"))
			if err != nil {
				t.Error(err)
			}
			if got != c.want {
				t.Errorf("says %q, want %q: first what isn't renamed, no count of what was to be, and no commit", got, c.want)
			}
		})
	}
}

// rename_page into a shared folder of the page's own space asks first, with
// the confirm to send; sent, the page moves.
func TestRenamePageIntoASharedFolderAsksFirst(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/f/x": "# X\n", "main/p": "# P\n"})
	storetest.GitOn(t, wk.Store)
	wikitest.WithGroups(t, wk, nil, "alice")
	wk.Store.Cfg.ShareLinks = true
	alice := access.AsUser("alice")
	wikitest.Share(t, wk, "alice", "main/f/", 7)
	rename := func(confirm string) (string, error) {
		return writeHeld(toolsFor(wk), (*Tools).renamePageTool, jsonobj.Obj{"slug": json.RawMessage(`"main/p"`),
			"new_slug": json.RawMessage(`"main/f/p"`), "confirm": json.RawMessage(strconv.Quote(confirm))}, "", alice)
	}
	_, err := rename("")
	yes := fileNoteAcrossConfirm(err)
	if yes == "" || !strings.Contains(err.Error(), "Whoever has the share link to main/f/") {
		t.Fatalf("without confirm: %v, want the question of the link", err)
	}
	if got, err := rename(yes); err != nil || !strings.Contains(got, "to main/f/p") {
		t.Errorf("with its confirm: %q, %v", got, err)
	}
}
