package mcp

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki/wikitest"
)

// On the one store "" the tools print versions as today: a page's
// history and the wiki-wide rows by the first 7 of the hash, restore_page
// likewise; no version with a store ("@").
func TestVersionsPrintedByTheToolsOnOneStoreAreTodays(t *testing.T) {
	wikitest.OnDiskOnly(t, "git commit ids")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(wk.Store.Cfg.Data, "p.md")
	wikitest.WritePage(t, wk, "p.md")
	if err := wikitest.LandFiles(wk, "", "Add p", p); err != nil {
		t.Fatal(err)
	}
	first := wikitest.HeadSHA(t, wk, "main")
	if err := os.WriteFile(p, []byte("# P\n\nmore\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := wikitest.LandFiles(wk, "", "Edit p", p); err != nil {
		t.Fatal(err)
	}
	head := wikitest.HeadSHA(t, wk, "main")
	tl, anyone := toolsFor(wk), access.AsUser("")
	page, err := tl.history(storeReadsArgs("slug", "p"), "", anyone)
	if err != nil {
		t.Fatal(err)
	}
	wide, err := tl.history(storeReadsArgs(), "", anyone)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := writeHeld(tl, (*Tools).restorePage, storeReadsArgs("slug", "p", "version", first), "", anyone)
	if err != nil {
		t.Fatal(err)
	}
	for _, sha := range []string{first, head} {
		if !strings.Contains(page, "\n"+sha[:7]+" | ") || !strings.Contains(wide, " | "+sha[:7]+" | ") || strings.Contains(page+wide, sha[:8]) {
			t.Errorf("the history rows don't name %s by its first 7: %s\n%s", sha, page, wide)
		}
	}
	if !strings.Contains(restored, "as of version "+first[:7]+" (") || strings.Contains(restored, first[:8]) {
		t.Errorf("restore_page doesn't name %s by its first 7: %s", first, restored)
	}
	for name, out := range map[string]string{"history of p": page, "history": wide, "restore_page": restored} {
		if strings.Contains(out, "@") {
			t.Errorf("%s prints a version with a store: %s", name, out)
		}
	}
}
