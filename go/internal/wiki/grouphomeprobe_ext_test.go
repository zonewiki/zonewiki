package wiki_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/probetest"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// alice's first visit of the listed space whose store isn't made yet is told
// that a part couldn't be read, not that no page is there; nothing is made.
func TestAGroupHomeOfAnUnmadeSpaceCantBeAsked(t *testing.T) {
	wk, _ := wikitest.ProbeWiki(t)
	f := probetest.Spaces.Unmade
	var err error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = wk.Spaces.MakeGroupHomeOp(ph, probetest.Alice, f) })
	if err == nil || !strings.Contains(err.Error(), "a part of the wiki couldn't be read") {
		t.Errorf("alice's visit of %s: %v", f, err)
	}
	if _, err := os.Lstat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(f))); err == nil {
		t.Errorf("%s: made by alice's visit", f)
	}
}
