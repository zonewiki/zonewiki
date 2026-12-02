package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/semantic"
	"zonewiki/internal/textsearch"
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

func cachePath(wk *Wiki) string {
	return filepath.Join(wk.cfg.Data, ".zone", "index", "embeddings.json")
}

// testIndex: an index of the tests' embedder (semantic.ForTest) over what
// wk hands it but its tasks, its floors 0.5, not synced yet.
func testIndex(t *testing.T, wk *Wiki) *semantic.Index {
	t.Helper()
	spec, _ := json.Marshal(map[string]any{"name": "fake:concepts", "model_name": "fake", "concepts": testConcepts, "dim": 4,
		"min_score": 0.5, "related_min_score": 0.5, "task_min_score": 0.5})
	src := wk.semanticSource()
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

func putPage(t *testing.T, wk *Wiki, slug, text string) string {
	t.Helper()
	p := filepath.Join(wk.cfg.Data, slug+".md")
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

// ZONE_SEMANTIC_SEARCH turns the index on, its model's: off, or a value
// that is neither on nor off, is none.
func TestSemanticFromEnv(t *testing.T) {
	wk := testWiki(t, nil)
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if wk.semanticFromEnv(env(nil)) != nil || wk.semanticFromEnv(env(map[string]string{"ZONE_SEMANTIC_SEARCH": "bogus"})) != nil {
		t.Error("on without being asked")
	}
	t.Setenv("HOME", t.TempDir())
	x := wk.semanticFromEnv(env(map[string]string{"ZONE_SEMANTIC_SEARCH": "on"}))
	if x == nil || x.LookupFloor() != 0.4 {
		t.Errorf("index %+v", x)
	}
}

// semantic-min-score in the settings file overrides the model's floor, as
// it reloads.
func TestSearchFloor(t *testing.T) {
	wk := testWiki(t, nil)
	x := testIndex(t, wk)
	if x.LookupFloor() != 0.5 {
		t.Errorf("default %v", x.LookupFloor())
	}
	score := 0.7
	wk.settings().SemanticMinScore = &score
	if x.LookupFloor() != 0.7 {
		t.Errorf("set %v", x.LookupFloor())
	}
}

func TestSemanticText(t *testing.T) {
	wk := testWiki(t, nil)
	// Tasks embeds are markup: pages of only an embed were each other's closest match.
	_, body := wk.semanticText("# Zonewiki\n\nNotes [[Tasks: tag=leaf view=open]] here.\n\n[[tasks:]]\n", "leaf")
	if strings.Contains(strings.ToLower(body), "tasks") || !strings.Contains(body, "Notes  here.") {
		t.Errorf("task list embeds: %q", body)
	}
	if _, body := wk.semanticText("# Zonewiki\n\n[[Tasks: tag=leaf]]\n", "leaf"); strings.TrimSpace(body) != "" {
		t.Errorf("only an embed: %q", body)
	}
	title, body := wk.semanticText("---\ntags: [cars, repair]\ntldr: Notes on the car\n---\n# Golf\n\nBody.\n", "golf")
	if title != "Golf" || !strings.HasPrefix(body, "Notes on the car\ncars repair") || strings.Contains(body, "# Golf") || strings.Contains(body, "---") {
		t.Errorf("frontmatter: %q %q", title, body)
	}
}

func TestFuse(t *testing.T) {
	if got := textsearch.Fuse([][]string{{"a", "b"}, {"c", "b"}}); got[0] != "b" {
		t.Errorf("in both lists wins: %q", got)
	}
	if got := textsearch.Fuse([][]string{{"a"}, {"b"}}); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("ties keep the first list's order: %q", got)
	}
	if got := textsearch.Fuse([][]string{{"a"}, {"a"}}); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("no duplicates: %q", got)
	}
}

// A question's docs that the fusion scores the same go by meaning: ranks
// swapped between the two rankings, and the best by words alone against the
// best by meaning alone. A doc high in both still comes first.
func TestAQuestionsTiesGoByMeaning(t *testing.T) {
	wk := newWiki()
	a, b, c, d := &SearchDoc{Slug: "a"}, &SearchDoc{Slug: "b"}, &SearchDoc{Slug: "c"}, &SearchDoc{Slug: "d"}
	slugs := func(docs []*SearchDoc) string {
		var out []string
		for _, d := range docs {
			out = append(out, d.Slug)
		}
		return strings.Join(out, " ")
	}
	q := textsearch.ParseQuery("what stays out of the compost heap")
	for _, c := range []struct {
		name            string
		ranked, meaning []*SearchDoc
		want            string
	}{
		{"swapped ranks", []*SearchDoc{a, b, c, d}, []*SearchDoc{d, c, b, a}, "d a c b"},
		{"each ranking's own best", []*SearchDoc{a}, []*SearchDoc{b}, "b a"},
		{"in both beats one's best", []*SearchDoc{a, b}, []*SearchDoc{c, a}, "a c b"},
	} {
		var hits []docScore
		for i, d := range c.meaning {
			hits = append(hits, docScore{d, 0.9 - float64(i)/10})
		}
		if got := slugs(wk.hybrid(c.ranked, hits, q, nil)); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
}

// .zone/ (the cache, the session key, the settings file) is in
// .git/info/exclude, once.
func TestExcludeFromGit(t *testing.T) {
	dir := t.TempDir()
	excludeState(dir)
	if exists(filepath.Join(dir, ".git")) {
		t.Fatal("made a .git")
	}
	info := filepath.Join(dir, ".git", "info")
	_ = os.MkdirAll(info, 0o777)
	_ = os.WriteFile(filepath.Join(info, "exclude"), []byte("# *~"), 0o666)
	excludeState(dir)
	excludeState(dir)
	if b, _ := os.ReadFile(filepath.Join(info, "exclude")); string(b) != "# *~\n/.zone/*\n" {
		t.Errorf("exclude %q", b)
	}
}
