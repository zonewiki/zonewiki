package wiki_test

import (
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// ZONE_SEMANTIC_SEARCH turns the index on, its model's: off, or a value
// that is neither on nor off, is none.
func TestSemanticFromEnv(t *testing.T) {
	wk := wikitest.New(t, nil)
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if wk.SemanticFromEnv(env(nil)) != nil || wk.SemanticFromEnv(env(map[string]string{"ZONE_SEMANTIC_SEARCH": "bogus"})) != nil {
		t.Error("on without being asked")
	}
	t.Setenv("HOME", t.TempDir())
	x := wk.SemanticFromEnv(env(map[string]string{"ZONE_SEMANTIC_SEARCH": "on"}))
	if x == nil || x.LookupFloor() != 0.4 {
		t.Errorf("index %+v", x)
	}
}

// semantic-min-score in the settings file overrides the model's floor, as
// it reloads.
func TestSearchFloor(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	x := wikitest.SemanticIndex(t, wk)
	if x.LookupFloor() != 0.5 {
		t.Errorf("default %v", x.LookupFloor())
	}
	score := 0.7
	wk.Settings().SemanticMinScore = &score
	if x.LookupFloor() != 0.7 {
		t.Errorf("set %v", x.LookupFloor())
	}
}

func TestSemanticText(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	// Tasks embeds are markup: pages of only an embed were each other's closest match.
	_, body := wk.SemanticText("# Zonewiki\n\nNotes [[Tasks: tag=leaf view=open]] here.\n\n[[tasks:]]\n", "leaf")
	if strings.Contains(strings.ToLower(body), "tasks") || !strings.Contains(body, "Notes  here.") {
		t.Errorf("task list embeds: %q", body)
	}
	if _, body := wk.SemanticText("# Zonewiki\n\n[[Tasks: tag=leaf]]\n", "leaf"); strings.TrimSpace(body) != "" {
		t.Errorf("only an embed: %q", body)
	}
	title, body := wk.SemanticText("---\ntags: [cars, repair]\ntldr: Notes on the car\n---\n# Golf\n\nBody.\n", "golf")
	if title != "Golf" || !strings.HasPrefix(body, "Notes on the car\ncars repair") || strings.Contains(body, "# Golf") || strings.Contains(body, "---") {
		t.Errorf("frontmatter: %q %q", title, body)
	}
}
