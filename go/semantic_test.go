package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/wiki"
)

// What the wiki hands the semantic index (semantic.go), and the index
// through a wiki: the index itself is go/internal/semantic's to test.

func putPage(t *testing.T, wk *wiki.Wiki, slug, text string) string {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, slug+".md")
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	// A later mtime than the last write's, however coarse the clock.
	later := time.Now().Add(time.Duration(len(text)) * time.Second)
	_ = os.Chtimes(p, later, later)
	return p
}

func readFile(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
