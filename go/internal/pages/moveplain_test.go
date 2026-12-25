package pages

// A move across stores writes each store's part plainly: Zonewiki's
// words about its own files and the assistant's mark, never the mover's
// summary or source (docs/spec/rendering.md, A change across several
// repositories); a move within one store keeps them.

import (
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// movePlainSuffix: an assistant's summary and source, naming both
// stores' places, as the MCP door ends a move's message.
const movePlainSuffix = ": the plan for main/a and dev/a (MCP)\n\nAssistant: Claude\nSource: https://x.example/dev/notes"

// movePlainParts: the heads of the stores from and to say lost and
// gained and the assistant's mark, paired by one Zone-Move trailer;
// none says the summary or the source, or the other store's folder.
func movePlainParts(t *testing.T, pg *Pages, from, to storage.StoreKey, lost, gained string) {
	t.Helper()
	for key, want := range map[storage.StoreKey]string{from: lost, to: gained} {
		head := movedAcrossHead(t, pg, key)
		if !strings.HasPrefix(head, want+" (MCP)\n\nAssistant: Claude\n") {
			t.Errorf("%s's part says %q, want %q and the assistant's mark", key, head, want)
		}
		other := map[storage.StoreKey]storage.StoreKey{from: to, to: from}[key]
		for _, never := range []string{"the plan", "Source", "x.example", string(other) + "/"} {
			if strings.Contains(head, never) {
				t.Errorf("%s's part says %q: %q", key, never, head)
			}
		}
		if m := history.CommitMarkOfMessage(head); m.Assistant != "Claude" || m.Source != "" || m.Move == "" {
			t.Errorf("%s's part marked %+v, want Claude's, no source, a move", key, m)
		}
	}
	if tr := movedAcrossTrailer(movedAcrossHead(t, pg, from)); tr == "" || tr != movedAcrossTrailer(movedAcrossHead(t, pg, to)) {
		t.Errorf("the parts are not paired by one Zone-Move trailer")
	}
	movedLinksSaidOwnNames(t, pg)
}

// A page an assistant moved from dev to main with a summary and a
// source: each part plain; an undo of either part is still refused as
// a page moved, by its trailer, and renaming it back moves it back.
func TestMoveAcrossStoresPartsSayNoSummary(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"dev/a": "# A\n"})
	alice := access.AsUser("alice")
	if err := movedAcrossWaitsLocked(pg, func(ph shared.PagesHeld) error {
		_, _, err := pg.RenamePageOp(ph, alice, "dev/a", "main/a", movePlainSuffix, yesTo(pg, alice, "dev/a", "main/a"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	movePlainParts(t, pg, "dev", "main", commitwords.PageMovedAway.Words("dev/a"), commitwords.PageMovedHere.Words("main/a"))
	for _, key := range []storage.StoreKey{"dev", "main"} {
		v, err := undoMovedPartAsked(t, pg, "alice", key)
		if want := MsgUndoMovedPage.With(v.Short()).String(); err == nil || err.Error() != want {
			t.Errorf("alice's undo of %s's part: %v; want %q", key, err, want)
		}
	}
	if err := movedAcrossWaitsRename(pg, "main/a", "dev/a"); err != nil {
		t.Fatalf("renaming it back: %v", err)
	}
	if accesstest.Text(pg.Access, "dev/a.md") == "" || accesstest.Text(pg.Access, "main/a.md") != "" {
		t.Errorf("renamed back, dev/a %q, main/a %q", accesstest.Text(pg.Access, "dev/a.md"), accesstest.Text(pg.Access, "main/a.md"))
	}
}

// A folder's move across stores is plain the same.
func TestMoveFolderAcrossStoresPartsSayNoSummary(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/notes/n": "# N\n", "main/c": "# C\n"})
	alice := access.AsUser("alice")
	if _, _, _, err := pg.MoveFolderOp(sharedtest.HoldPages(t, pg), alice, "main/notes", "dev/notes", movePlainSuffix, folderYes(pg, alice, "main/notes", "dev/notes")); err != nil {
		t.Fatal(err)
	}
	movePlainParts(t, pg, "main", "dev", commitwords.FolderMovedAway.Words("main/notes"), commitwords.FolderMovedHere.Words("dev/notes"))
}

// A rename within one store keeps the assistant's summary and source.
func TestMoveInOneStoreKeepsItsSummary(t *testing.T) {
	pg := movedAcrossWiki(t, map[string]string{"main/a": "# A\n"})
	alice := access.AsUser("alice")
	const suffix = ": tidy it (MCP)\n\nAssistant: Claude\nSource: a mail from Bob"
	if _, _, err := pg.RenamePageOp(sharedtest.HoldPages(t, pg), alice, "main/a", "main/b", suffix, yesTo(pg, alice, "main/a", "main/b")); err != nil {
		t.Fatal(err)
	}
	if head, want := movedAcrossHead(t, pg, "main"), commitwords.PageRenamed.Words("main/a", "main/b")+suffix; head != want {
		t.Errorf("main's commit says %q, want %q", head, want)
	}
}
