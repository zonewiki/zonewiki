package pages

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// One page that isn't as it was said to be, or not the asker's to write,
// refuses the whole write: no page written, no commit, not even of the
// text kept first; so does a wiki without room for the new pages, which a
// replacement alone never asks.
func TestWritePagesOpIsRefusedWhole(t *testing.T) {
	t.Parallel()
	writePagesOpIsRefusedWhole(t)
}

// TestWritePagesOpIsRefusedWhole on SQLite.
func TestOnSQLiteWritePagesOpIsRefusedWhole(t *testing.T) {
	storetest.OnSQLite(t, writersSQLiteOpen, "TestWritePagesOpIsRefusedWhole")
	writePagesOpIsRefusedWhole(t)
}

// writePagesOpIsRefusedWhole: TestWritePagesOpIsRefusedWhole, on the store in use.
func writePagesOpIsRefusedWhole(t *testing.T) {
	cn := lastCommitsWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.CommitPage(t, cn.Access, "main/a.md", "bob", "Update a")
	storetest.GitOn(t, cn.Store, "~/bob/home") // bob's store made, as his first page there makes it
	accesstest.CommitPage(t, cn.Access, layouttest.Own("bob", "b.md"), "bob", "Update b")
	accesstest.ByHand(t, cn.Access, "main/a.md", storeText("# P\n\ntyped, not saved\n"))
	heads := func() [2]string { // every store's, as a write may land in any
		if storetest.KeptWhole() {
			return [2]string{accesstest.Head(t, cn.Access)}
		}
		return [2]string{movedLinksSaidLog(t, cn, "main"), movedLinksSaidLog(t, cn, "~/bob/home")}
	}
	before := heads()
	ok := []PageWrite{{Slug: "main/a", Text: "# A\n\nnew\n"}, {Slug: "main/fresh", Text: "# Fresh\n", IsNew: true}}
	for _, c := range []struct {
		name string
		bad  PageWrite
		kind refusal.Refusal
	}{
		{"a new page that is there", PageWrite{Slug: "main/a", Text: "x", IsNew: true}, refusal.RefusedExists},
		{"a page that isn't there", PageWrite{Slug: "main/missing", Text: "x"}, refusal.RefusedNotFound},
		{"another user's private page", PageWrite{Slug: layouttest.Own("bob", "b"), Text: "x"}, refusal.RefusedNotFound},
		{"a new page in another user's folder", PageWrite{Slug: layouttest.Own("bob", "c"), Text: "x", IsNew: true}, refusal.RefusedNotFound},
		{"a new page in a hidden folder", PageWrite{Slug: layouttest.Uploads(layouttest.Main, "c"), Text: "x", IsNew: true}, refusal.RefusedInvalid},
		{"a page named twice", PageWrite{Slug: "main/fresh", Text: "again", IsNew: true}, refusal.RefusedInvalid},
	} {
		pages := append(slices.Clone(ok), c.bad)
		_, err := cn.WritePagesOp(ph, access.AsUser("alice"), PagesWrite{Pages: pages, Message: "Write", What: "pages"})
		if pe, isRefusal := refusal.RefusalOf(err); !isRefusal || pe.Kind != c.kind {
			t.Errorf("%s: %v, want a refusal of kind %v", c.name, err, c.kind)
		}
		if accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "fresh.md")) != "" || !strings.Contains(accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "a.md")), "typed, not saved") {
			t.Errorf("%s: written", c.name)
		}
		if now := heads(); now != before {
			t.Errorf("%s: committed: %q", c.name, now)
		}
	}

	accesstest.ForgetUsage(t, cn.Access)
	s := *cn.Settings()
	s.StorageMax = accesstest.UsedBytes(t, cn.Access, true) + 5
	cn.Current.Store(&s)
	_, err := cn.WritePagesOp(ph, access.AsUser("alice"), PagesWrite{Pages: ok, Message: "Write", What: "pages"})
	if pe, isRefusal := refusal.RefusalOf(err); !isRefusal || pe.Kind != refusal.RefusedFull {
		t.Errorf("no room: %v", err)
	}
	if accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "fresh.md")) != "" || !strings.Contains(accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, "main", "a.md")), "typed, not saved") {
		t.Error("no room: written")
	}
	// Replacing a page's text adds nothing new: it is never refused for room.
	// The hand's text is kept first on git; on SQLite it is a version of
	// its own already (by hand through the store), none left to keep.
	wantKept := 1
	if storetest.KeptWhole() {
		wantKept = 0
	}
	if kept, err := cn.WritePagesOp(ph, access.AsUser("alice"), PagesWrite{Pages: ok[:1], Message: "Write", What: "pages"}); err != nil || kept != wantKept {
		t.Errorf("a replacement in a full wiki: kept %d, %v", kept, err)
	}
}

// A move of a page that holds another user's draft commits the draft
// first, in its writer's name, and says so (kept), as for a text not in
// git yet: a rename, a folder's move and a note appended to the page.
func TestAMoveSaysAnotherUsersDraftWasKeptFirst(t *testing.T) {
	t.Parallel()
	for name, move := range map[string]func(ph shared.PagesHeld, cn *Pages) (bool, error){
		"a rename": func(ph shared.PagesHeld, cn *Pages) (bool, error) {
			_, kept, err := cn.RenamePageOp(ph, access.AsUser("owner"), "main/notes/a", "main/notes/b", "", "")
			return kept, err
		},
		"a folder's move": func(ph shared.PagesHeld, cn *Pages) (bool, error) {
			_, _, kept, err := cn.MoveFolderOp(ph, access.AsUser("owner"), "main/notes", "main/kept", "", "")
			return kept == 1, err
		},
		"a note appended": func(ph shared.PagesHeld, cn *Pages) (bool, error) {
			text := "An idea.\n"
			note, err := cn.CreateQuicknote(ph, access.AsUser("owner"), "idea", &text, "")
			if err != nil {
				return false, err
			}
			_, _, keptPage, err := cn.AppendQuicknote(ph, access.AsUser("owner"), note, "main/notes/a", "Idea", "", noteAcrossAppendYes(cn, access.AsUser("owner"), note, "main/notes/a", "Idea"))
			return keptPage, err
		},
	} {
		t.Run(name, func(t *testing.T) {
			cn := pullsWiki(t, true, map[string]string{"main/notes/a.md": "# A\n"})
			ph := sharedtest.HoldPages(t, cn)
			x2OffDisk(t, cn, "main/notes/a.md", "main/diary.md")
			accesstest.WriteSpace(t, cn.Access, place.MainSpaceFile, "members = owner:owns, dana:writes\n")
			if err := cn.WriteDraft(ph, access.AsUser("dana"), draftSaveRead(cn, "main/notes/a"), "# A\n\nDana's draft.\n", false); err != nil {
				t.Fatal(err)
			}
			kept, err := move(ph, cn)
			if err != nil {
				t.Fatal(err)
			}
			log := x2Log(t, cn)
			if !kept || !strings.Contains(log, "dana Save main/notes/") {
				t.Errorf("kept %v; log:\n%s", kept, log)
			}
		})
	}
}
