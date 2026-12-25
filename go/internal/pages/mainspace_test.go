package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store/storetest"
)

// A search by who sees no folder (frank, outside a narrowed main space)
// reads no page, with git or without: a pattern too hard to match on
// alice's private line failed his search, one bit a query of what her
// page holds; not even the pattern is looked at (one no regex reads).
func TestGrepOfWhoSeesNoFolderReadsNoPage(t *testing.T) {
	t.Parallel()
	cn := narrowedMain(t)
	storetest.GitOn(t, cn.Store)
	storetest.Unmade(t, cn.Store, "~/frank/home") // else he sees that folder
	p := filepath.Join(cn.Cfg.Data, "~", "alice", "home", "diary.md")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("zzsecret"+strings.Repeat("a", 40)+"b\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	for _, git := range []bool{true, false} {
		cn.Cfg.Caps.History = git
		for _, pattern := range []string{"zzsecret(a|aa)*c", "(", "a(?=b)"} {
			if hits, err := cn.GrepPages(t.Context(), access.AsUser("frank"), pattern, false); err != nil || len(hits) != 0 {
				t.Errorf("git %v, %q: %v %v", git, pattern, hits, err)
			}
		}
	}
}
