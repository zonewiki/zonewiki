package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/wiki/wikitest"
)

// A page named wiki-guide in another case at the top is given as the
// wiki's guide.
func TestTheWikisGuideInAnotherCaseIsGiven(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/Wiki-Guide": "# G\n\nRule G.\n"})
	var text strings.Builder
	for _, g := range toolsFor(wk).folderGuides("main/zz", asker.Asker{}) {
		text.WriteString(g.slug + ": " + g.text + "\n")
	}
	if !strings.Contains(text.String(), "main/Wiki-Guide: # G\n\nRule G.") {
		t.Errorf("given:\n%s", text.String())
	}
	if folders, _ := toolsFor(wk).guidedFolders(asker.Asker{}); len(folders) != 1 || folders[0][0] != "main" {
		t.Errorf("guided folders: %v", folders)
	}
}

// On git, as on SQLite, the guides are found and read in the store
// (mcpGuidesGiven); a guide the store can't read refuses the write and
// read_guides, never answered as no guide.
func TestTheGuidesAreReadFromTheStoreAndAnUnreadOneRefuses(t *testing.T) {
	wk := wikitest.New(t, mcpGuidesPages)
	wikitest.WithUsers(t, wk, "alice", "bob")
	tl := toolsFor(wk)
	mcpGuidesGiven(t, tl)
	wikitest.OnDiskOnly(t, "a guide's file whose mode refuses its reading")
	p := filepath.Join(wk.Store.Cfg.Data, "main", "garden", "AGENTS.md")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o644) })
	alice := access.AsUser("alice")
	// In either check's words: what the guides pull in, read a second ago
	// or longer (a slow machine), is read again and refuses first.
	if err := tl.checkGuides(storeReadsArgs(), []string{"main/garden/beds"}, alice); err == nil ||
		!strings.Contains(err.Error(), "couldn't all be read") && !strings.Contains(err.Error(), "can't be changed just now") {
		t.Errorf("a write under an unreadable guide: %v, want refused", err)
	}
	if out, err := tl.readGuides(storeReadsArgs("slug", "main/garden"), "", alice); err == nil {
		t.Errorf("read_guides of an unreadable guide: %.200q, want refused", out)
	}
}
