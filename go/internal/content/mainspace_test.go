package content

// A main space narrowed to a group: what reads its files asks its list.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
)

// narrowedMain: spacesWiki with the main space narrowed to the group dev
// (alice) and its owners the admins (dana): bob, frank and vera are
// outside it, and every page outside spaces/ is no page to them.
func narrowedMain(t *testing.T) *Content {
	t.Helper()
	cn := spacesWiki(t)
	writeSpace(t, cn, place.MainSpaceFile, "members = @dev, admins:owns\n")
	return cn
}

// A search by who sees no folder (frank, outside a narrowed main space)
// reads no page, with git or without: a pattern too hard to match on
// alice's private line failed his search, one bit a query of what her
// page holds; not even the pattern is looked at (one no regex reads).
func TestGrepOfWhoSeesNoFolderReadsNoPage(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	p := filepath.Join(cn.Cfg.Data, "spaces", "~", "alice", "diary.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("zzsecret"+strings.Repeat("a", 40)+"b\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, git := range []bool{true, false} {
		cn.Cfg.Caps.History = git
		for _, pattern := range []string{"zzsecret(a|aa)*c", "(", "a(?=b)"} {
			if hits, err := cn.GrepPages(access.AsUser("frank"), pattern, false); err != nil || len(hits) != 0 {
				t.Errorf("git %v, %q: %v %v", git, pattern, hits, err)
			}
		}
	}
}
