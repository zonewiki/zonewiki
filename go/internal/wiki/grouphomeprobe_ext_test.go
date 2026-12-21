package wiki_test

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/probetest"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// alice's first visit of the listed space whose store isn't made yet
// makes its home (MakeGroupHomeOp), and so its store (check F7).
func TestAGroupHomeOfAnUnmadeSpaceIsMadeAtItsMembersVisit(t *testing.T) {
	wk, _ := wikitest.ProbeWiki(t)
	f := probetest.Spaces.Unmade
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.Spaces.MakeGroupHomeOp(ph, probetest.Alice, f) })
	if err != nil {
		t.Fatalf("alice's visit of %s: %v", f, err)
	}
	if _, err := os.Lstat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(f), ".git")); err != nil {
		t.Errorf("%s: no repository after alice's visit: %v", f, err)
	}
	home := wk.Spaces.GroupHomeSlug(f)
	if b, err := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(home+".md"))); err != nil || len(b) == 0 {
		t.Errorf("the home %s: %q, %v", home, b, err)
	}
}
