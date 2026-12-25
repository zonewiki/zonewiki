package content

// A tag's rename and an undo over several stores write each store's
// part plainly: Zonewiki's words about its own files and the
// assistant's mark, never the summary or source (docs/spec/rendering.md,
// A change across several repositories); in one store they keep them.

import (
	"context"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// sequencePlainSuffix: an assistant's summary and source naming both
// spaces, as the MCP door ends a message.
const sequencePlainSuffix = ": tidy main/a and dev/b (MCP)\n\nAssistant: Claude\nSource: https://x.example/dev/notes"

// sequencePlainPart: msg, the part of key's store, starts with want and
// the assistant's mark, and says no summary, no source, no other
// store's folder.
func sequencePlainPart(t *testing.T, key storage.StoreKey, msg, want string) {
	t.Helper()
	if !strings.HasPrefix(msg, want+" (MCP)\n\nAssistant: Claude\n") {
		t.Errorf("%s's part says %q, want %q and the assistant's mark", key, msg, want)
	}
	other := map[storage.StoreKey]string{"main": "dev/", "dev": "main/"}[key]
	for _, never := range []string{"tidy", "Source", "x.example", other} {
		if strings.Contains(msg, never) {
			t.Errorf("%s's part says %q: %q", key, never, msg)
		}
	}
	if m := history.CommitMarkOfMessage(msg); m.Assistant != "Claude" || m.Source != "" || m.Step == "" {
		t.Errorf("%s's part marked %+v, want Claude's, no source, a step", key, m)
	}
}

// An assistant's rename of a tag over main and dev, with a summary and
// a source: each store's part in the rename's words alone.
func TestTagRenameAcrossStoresPartsSayNoSummary(t *testing.T) {
	cn := tagRenameStoresWiki(t)
	if _, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "old", "new", false, sequencePlainSuffix); err != nil {
		t.Fatal(err)
	}
	for _, key := range []storage.StoreKey{"main", "dev"} {
		_, msg, _ := strings.Cut(tagRenameStoresHead(t, cn, key), "|")
		sequencePlainPart(t, key, msg, commitwords.TagRenamed.Words("old", "new"))
	}
}

// A tag's rename in one store keeps the summary and source, which name
// that store's pages (another store's name is hidden in a commit:
// TestOtherStoresNamed… in go/internal/store).
func TestTagRenameInOneStoreKeepsItsSummary(t *testing.T) {
	t.Parallel()
	const suffix = ": tidy main/a and main/b (MCP)\n\nAssistant: Claude\nSource: https://x.example/notes"
	cn, _, _ := tagUndoLandingWiki(t)
	if _, err := cn.RenameTagOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "old", "new", false, suffix); err != nil {
		t.Fatal(err)
	}
	c, err := cn.r5History().Change(context.Background(), storage.Version(accesstest.Head(t, cn.Access)))
	if err != nil {
		t.Fatal(err)
	}
	if want := commitwords.TagRenamed.Say("old", "new") + suffix; !strings.HasPrefix(c.Message, string(want)) {
		t.Errorf("the rename's message %q, want it to start %q", c.Message, want)
	}
}

// An assistant's undo of a change in dev and one in main, with a
// summary and a source: each store's part says the change undone there
// alone.
func TestUndoAcrossStoresPartsSayNoSummary(t *testing.T) {
	cn, devHead := versionsPrintedSplit(t)
	accesstest.Groups(t, cn.Access, nil, "alice:dev,main")
	devEdit := storage.VersionAt{Store: "dev", ID: devHead}
	mainEdit := undoAcrossLand(t, cn, "main/a.md", "# A\n\nmore\n", "Edit a")
	if _, err := cn.UndoChangesOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), []storage.VersionAt{mainEdit, devEdit}, sequencePlainSuffix, nil); err != nil {
		t.Fatal(err)
	}
	for key, c := range map[storage.StoreKey]storage.VersionAt{"dev": devEdit, "main": mainEdit} {
		subject := map[storage.StoreKey]string{"dev": "Edit b", "main": "Edit a"}[key]
		sequencePlainPart(t, key, undoAcrossLog(t, cn, key), commitwords.ChangeUndone.Words(c.ID.Short(), subject))
	}
}
