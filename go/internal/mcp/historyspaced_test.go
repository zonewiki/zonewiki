package mcp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// historySpacedWiki: a wiki on two roots, main/a and dev/b kept in the
// stores main and dev (each its own repository), alice in the group dev,
// bob in none; dev/b then edited by alice. Its tools, and dev's newest
// version, that edit. Skipped without git, or on another store.
func historySpacedWiki(t *testing.T) (*wiki.Wiki, *Tools, string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wikitest.OnDiskOnly(t, "dev's repository, its page edited on disk")
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	storetest.GitOn(t, wk.Store)
	p := filepath.Join(wk.Store.Cfg.Data, "dev", "b.md")
	if err := os.WriteFile(p, []byte("# B\n\nalice in dev\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	storetest.Commit(t, wk.Store, "alice", "Edit b", p)
	return wk, toolsFor(wk), storetest.HeadSHA(t, wk.Store, "dev")
}

// On two roots MCP's history shows alice dev's change, in the whole
// wiki's rows by its hash and store (<hash>@dev) and in dev/b's by its
// hash; undo_changes of <hash>@dev undoes it for her. Bob, who doesn't
// see dev, is shown no row of it, dev/b's history is a page he hasn't,
// and his undo_changes of it, alone or with one in main he sees, is
// answered word for word as of a change dev never had, and as of one in a
// store that isn't the wiki's. Alice's of both is refused: one space at a
// time.
func TestHistorySpacedToolsNameDevsChangeForItsReadersOnly(t *testing.T) {
	wk, tl, head := historySpacedWiki(t)
	alice, bob := access.AsUser("alice"), access.AsUser("bob")
	short := head[:7]
	wide, err := tl.history(storeReadsArgs(), "", alice)
	if err != nil || !strings.Contains(wide, " | "+short+"@dev | ") {
		t.Errorf("alice's history: no row of dev's %s@dev: %v\n%s", short, err, wide)
	}
	page, err := tl.history(storeReadsArgs("slug", "dev/b"), "", alice)
	if err != nil || !strings.Contains(page, "\n"+short+" | ") {
		t.Errorf("alice's history of dev/b: no row of %s: %v\n%s", short, err, page)
	}
	wide, err = tl.history(storeReadsArgs(), "", bob)
	if err != nil || strings.Contains(wide, "@dev") || strings.Contains(wide, short) || strings.Contains(wide, "dev/b") {
		t.Errorf("bob's history shows dev's change: %v\n%s", err, wide)
	}
	_, none := tl.history(storeReadsArgs("slug", "dev/nothere"), "", bob)
	if page, err := tl.history(storeReadsArgs("slug", "dev/b"), "", bob); err == nil || none == nil ||
		err.Error() != strings.ReplaceAll(none.Error(), "dev/nothere", "dev/b") {
		t.Errorf("bob's history of dev/b: %q, %v; for a page dev hasn't: %v", page, err, none)
	}
	asked, madeUp := head+"@dev", strings.Repeat("e", len(head))+"@dev"
	_, none = writeHeld(tl, (*Tools).undoChangesTool, storeReadsArgs("versions", madeUp), "", bob)
	if out, err := writeHeld(tl, (*Tools).undoChangesTool, storeReadsArgs("versions", asked), "", bob); err == nil || none == nil ||
		err.Error() != strings.ReplaceAll(none.Error(), madeUp, asked) {
		t.Errorf("bob's undo_changes of %s: %q, %v; of no change: %v", asked, out, err, none)
	}
	text := "# A\n\nmore\n"
	wikitest.LandTexts(t, wk, "alice", "Edit a", map[string]*string{"main/a.md": &text})
	inMain := storetest.HeadSHA(t, wk.Store, "main") + "@main "
	if _, err := writeHeld(tl, (*Tools).undoChangesTool, storeReadsArgs("versions", inMain+asked), "", bob); err == nil || none == nil ||
		err.Error() != strings.ReplaceAll(none.Error(), madeUp, asked) {
		t.Errorf("bob's undo_changes of main's change and %s: %v; of no change: %v", asked, err, none)
	}
	if _, err := writeHeld(tl, (*Tools).undoChangesTool, storeReadsArgs("versions", inMain+asked), "", alice); err == nil ||
		err.Error() != "These changes are in more than one space: undo the changes of each space by themselves." {
		t.Errorf("alice's undo_changes of main's change and %s: %v; want refused, one space at a time", asked, err)
	}
	nowhere := strings.Repeat("e", len(head)) + "@nosuch"
	if _, err := writeHeld(tl, (*Tools).undoChangesTool, storeReadsArgs("versions", nowhere), "", bob); err == nil || none == nil ||
		err.Error() != strings.ReplaceAll(none.Error(), madeUp, nowhere) {
		t.Errorf("bob's undo_changes of %s, a store none of the wiki's: %v; of none in dev: %v", nowhere, err, none)
	}
	if out, err := writeHeld(tl, (*Tools).undoChangesTool, storeReadsArgs("versions", asked), "", alice); err != nil {
		t.Errorf("alice's undo_changes of %s: %v", asked, err)
	} else if text, _ := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, "dev", "b.md")); string(text) != "# B\n" {
		t.Errorf("alice's undo_changes of %s: %q, dev/b holds %q", asked, out, text)
	}
}
