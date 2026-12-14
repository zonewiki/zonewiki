package web

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// What the wiki hands the semantic index (semantic.go), and the index
// through a wiki: the index itself is go/internal/semantic's to test.

func putPage(t *testing.T, wk *wiki.Wiki, slug, text string) string {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, slug+".md")
	if store.OpenStore != nil {
		wikitest.ByHand(t, wk, slug+".md", &text)
		return p
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	// A later mtime than the last write's, however coarse the clock.
	later := time.Now().Add(time.Duration(len(text)) * time.Second)
	_ = os.Chtimes(p, later, later)
	return p
}
