package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/semantic"
	"zonewiki/internal/wiki"
)

// What the wiki hands the semantic index (semantic.go), and the index
// through a wiki: the index itself is go/internal/semantic's to test.

// testConcepts: the tests' embedder's words and their concepts (as
// tests/semantic.py's), so texts sharing no words can still be similar.
var testConcepts = map[string]int{
	"backup": 0, "remote": 0, "push": 0, "copy": 0, "git": 0,
	"car": 1, "repair": 1, "werkstatt": 1, "mechaniker": 1, "bremsen": 1, "golf": 1,
	"sleep": 2, "bed": 2, "tired": 2, "evening": 2, "routine": 2,
	"money": 3, "budget": 3, "rent": 3, "savings": 3, "insurance": 3,
}

func cachePath(wk *wiki.Wiki) string {
	return filepath.Join(wk.Cfg.Data, ".zone", "index", "embeddings.json")
}

// testIndex: an index of the tests' embedder (semantic.ForTest) over what
// wk hands it but its tasks, its floors 0.5, not synced yet.
func testIndex(t *testing.T, wk *wiki.Wiki) *semantic.Index {
	t.Helper()
	spec, _ := json.Marshal(map[string]any{"name": "fake:concepts", "model_name": "fake", "concepts": testConcepts, "dim": 4,
		"min_score": 0.5, "related_min_score": 0.5, "task_min_score": 0.5})
	src := wk.SemanticSource()
	src.Tasks = nil
	x, err := semantic.ForTest(string(spec), cachePath(wk), src)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

var semanticPages = map[string]string{
	"git-remote": "# Git remote\n\nSet ZONE_GIT_REMOTE, then push to copy every commit.\n",
	"golf":       "# Golf\n\n## Werkstatt\n\nTermin beim Mechaniker, Bremsen quietschen.\n",
	"evening":    "# Evening routine\n\nNo screens late, bed by eleven.\n",
	"money":      "# Budget\n\nRent and savings.\n",
}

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
