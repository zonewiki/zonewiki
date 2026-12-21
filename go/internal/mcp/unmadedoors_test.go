package mcp

// write_page into a listed place whose store isn't made yet (design
// 6e-unmade, part 2, §6), on the probe's wiki (wikitest.ProbeWiki).

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/probetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// unmadeDoorsMadeMCP: the store key's repository is made on disk.
func unmadeDoorsMadeMCP(wk *wiki.Wiki, key string) bool {
	_, err := os.Lstat(filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(key), ".git"))
	return err == nil
}

// An assistant narrowed to the main space is refused write_page in a
// listed space not made yet with the same words as in a made one, and
// nothing is made; alice's assistant then writes the first page of that
// space and of her listed private space, each makes its store, and the
// answer's file: is the page's file on disk.
func TestUnmadeDoorsWritePage(t *testing.T) {
	wk, _ := wikitest.ProbeWiki(t)
	var said []string
	for _, f := range []string{probetest.Spaces.Made, probetest.Spaces.Unmade} {
		text, failed := spacedToolsCall(t, wk, "write_page", map[string]any{"slug": f + "/first", "content": "# First\n"}, probetest.Narrowed)
		if !failed {
			t.Errorf("narrowed write_page in %s: %q; want refused", f, text)
		}
		said = append(said, probetest.Swap(text))
	}
	if said[0] != said[1] {
		t.Errorf("narrowed write_page: made %q, unmade %q; want alike", said[0], said[1])
	}
	if unmadeDoorsMadeMCP(wk, probetest.Spaces.Unmade) {
		t.Errorf("%s: a repository made by a refused write", probetest.Spaces.Unmade)
	}
	for _, f := range []string{probetest.Spaces.Unmade, probetest.Private.Unmade} {
		slug := f + "/first"
		text, failed := spacedToolsCall(t, wk, "write_page", map[string]any{"slug": slug, "content": "# First\n"}, probetest.Alice)
		if failed {
			t.Errorf("alice's write_page of %s: %s", slug, text)
			continue
		}
		if !unmadeDoorsMadeMCP(wk, f) {
			t.Errorf("%s: no repository after its first page", f)
		}
		file := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(slug+".md"))
		if !strings.Contains(text, "\nfile: "+file+"\n") && !strings.HasSuffix(text, "\nfile: "+file) {
			t.Errorf("write_page of %s: %q; want file: %s", slug, text, file)
		}
		if b, err := os.ReadFile(file); err != nil || string(b) != "# First\n" {
			t.Errorf("%s: %q, %v", file, b, err)
		}
	}
}
