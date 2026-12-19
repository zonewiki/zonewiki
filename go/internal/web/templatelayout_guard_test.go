package web

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// templateLayoutExceptions: the texts spelling spaces/ in a template's own
// text, keyed by file and the run of characters around it, each with why it
// is no wiki folder shown to the reader.
var templateLayoutExceptions = map[[2]string]string{
	{"groups.html", ".zone/spaces/"}: "the state folder of the space files, told to an admin, no folder of the wiki's pages",
	{"spaces.html", ".zone/spaces/"}: "the state folder of the space files, told to an admin, no folder of the wiki's pages",
}

var (
	templateAction = regexp.MustCompile(`(?s)\{\{.*?\}\}`)
	templateRoute  = regexp.MustCompile(`(?:action|href)="/spaces/[^"]*"`)
	templateSpaces = regexp.MustCompile(`[^\s<>"]*spaces/[^\s<>"]*`)
	// templateQuoted: a string in an action, "…" or `…`, that holds spaces/.
	templateQuoted = regexp.MustCompile("\"[^\"]*spaces/[^\"]*\"|`[^`]*spaces/[^`]*`")
)

// A wiki folder under spaces/ that a template shows to the reader is handed
// in from Go (the template funcs spaceFolder, userFolder,
// privateSpaceFolder, spelled by package place), never written in
// the template's text, so that a change of the layout is made in place
// alone. The test fails for a template text outside action="/spaces/…"
// and href="/spaces/…" (URL routes) that holds spaces/, but for the texts
// templateLayoutExceptions lists: outside the {{ }} actions, any such run
// of characters; inside one (comments too), a quoted string holding it
// ({{print "spaces/" .}}).
func TestNoTemplateTextSpellsAFolderUnderSpaces(t *testing.T) {
	var found []string
	seen := map[[2]string]bool{}
	err := fs.WalkDir(templateFS, "templates", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
			return err
		}
		b, err := fs.ReadFile(templateFS, p)
		if err != nil {
			return err
		}
		var ms []string
		for _, action := range templateAction.FindAllString(string(b), -1) {
			ms = append(ms, templateQuoted.FindAllString(action, -1)...)
		}
		text := templateRoute.ReplaceAllString(templateAction.ReplaceAllString(string(b), ""), "")
		for _, m := range append(ms, templateSpaces.FindAllString(text, -1)...) {
			key := [2]string{filepath.Base(p), m}
			if templateLayoutExceptions[key] != "" {
				seen[key] = true
			} else {
				found = append(found, p+" "+m)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(found)
	if len(found) > 0 {
		t.Errorf("a template's text spells a folder under spaces/:\n%s\nHand it in with the funcs spaceFolder, userFolder, or privateSpaceFolder; "+
			"or, where it is no folder of the wiki's pages, list its file and text in templateLayoutExceptions with why.", strings.Join(found, "\n"))
	}
	for key, why := range templateLayoutExceptions {
		if !seen[key] {
			t.Errorf("templateLayoutExceptions lists %q in %s (%s), which isn't there: remove the entry", key[1], key[0], why)
		}
	}
}
