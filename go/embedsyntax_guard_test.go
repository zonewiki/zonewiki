package main

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// embedSyntaxNamed: the places above content that still name the task
// embeds' patterns (tasksyntax.TasksRE, TaskRefRE) or write one of their
// own, file → how many, each with why. Everything else of the web, search
// and the tools reaches the embeds through the registry (embeds.Kinds:
// Words, Strip, a view per kind), so that a kind added later is read,
// rendered and dropped there too (boundary step 1, E3). A list that only
// gets shorter: these go to the registry when a second kind needs them
// (the design's section 3, E2 and L3).
var embedSyntaxNamed = map[string]struct {
	n   int
	why string
}{
	"internal/search/searchdocs.go": {3, "a doc's TaskRefs flag, which index it goes into, when it is made again and whether its text may be read: tasks' alone until a second kind's words depend on the reader"},
	"internal/search/semantic.go":   {1, "the semantic index's own TaskRefs flag, as the docs'"},
	"internal/mcp/mcptasks.go":      {1, "read_page's own list of the tasks a page refers to"},
	"internal/web/routes.go":        {1, "the page preview's *(tasks)* placeholder, a line of the web's"},
}

// embedSyntaxRE: a use of the task embeds' patterns, or a pattern of one
// written out.
var embedSyntaxRE = regexp.MustCompile(`tasksyntax\.(TasksRE|TaskRefRE)\b|\\\[\\\[tasks?:`)

// TestTheTaskEmbedsPatternsAreNamedOnlyWhereListed: the web, search and the
// tools name the task embeds' patterns only where embedSyntaxNamed says,
// as often as it says.
func TestTheTaskEmbedsPatternsAreNamedOnlyWhereListed(t *testing.T) {
	found := map[string]int{}
	for _, dir := range []string{"internal/web", "internal/search", "internal/mcp"} {
		files, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil || len(files) == 0 {
			t.Fatalf("%s: no Go files read (%v): the guard would pass whatever it says", dir, err)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			if n := len(embedSyntaxRE.FindAll(b, -1)); n > 0 {
				found[filepath.ToSlash(f)] = n
			}
		}
	}
	for _, f := range slices.Sorted(maps.Keys(found)) {
		if want, ok := embedSyntaxNamed[f]; !ok || found[f] > want.n {
			t.Errorf("%s names the task embeds' patterns %d times (embedSyntaxNamed: %d): reach the embeds through the registry (embeds.Kinds: Words, Strip, the web's views) instead", f, found[f], want.n)
		}
	}
	for _, f := range slices.Sorted(maps.Keys(embedSyntaxNamed)) {
		if found[f] < embedSyntaxNamed[f].n {
			t.Errorf("%s names the task embeds' patterns %d times, embedSyntaxNamed says %d: lower the entry (or take it out)", f, found[f], embedSyntaxNamed[f].n)
		}
	}
}
