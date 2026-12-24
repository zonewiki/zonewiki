package render

import (
	"testing"

	"zonewiki/internal/mdtext"
)

// A heading named as one of Zonewiki's ids gets "user-content-" in front,
// in the page, its side column and a [[Page#Section]] link to it alike; a
// second of that name, one named as a list embedded twice has its ids
// ("Tasks app 2"), and one named as the first already is stay apart.
func TestHeadingsTakeNoneOfZonewikisIDs(t *testing.T) {
	var toc []TOCEntry
	src := "# Modal\n## Search modal\n## Modal\n## Tasks app 2\n## User content modal\n### Mermaid\n## Modal window\n"
	html := Markdown(src, &Env{HeadingIDs: HeadingAsID, TOC: &toc}, false)
	expectIn(t, html, `<h1 id="user-content-modal">`, `<h2 id="user-content-search-modal">`,
		`<h2 id="user-content-modal-1">`, `<h2 id="user-content-tasks-app-2">`,
		`<h2 id="user-content-modal-2">`, `<h3 id="user-content-mermaid">`, `<h2 id="modal-window">`)
	if len(toc) != 6 || toc[0].ID != "user-content-search-modal" || toc[4].ID != "user-content-mermaid" {
		t.Errorf("toc: %+v", toc)
	}
	for section, want := range map[string]string{"Modal": "user-content-modal", "Mermaid": "user-content-mermaid",
		"Tasks app 2": "user-content-tasks-app-2", "Modal window": "modal-window", "Über *alles*": "über-alles"} {
		if got := SectionAnchor(section); got != want {
			t.Errorf("SectionAnchor(%q) = %q, want %q", section, got, want)
		}
	}
	// A search preview's data-pid is the page's id.
	expectIn(t, Markdown("## Modal\n", &Env{HeadingIDs: HeadingPID}, false), `data-pid="user-content-modal"`)
	for id := range zonewikiIDSet {
		if mdtext.HeadingID(id) != id {
			t.Errorf("zonewikiIDs has %q, an id no heading could take", id)
		}
	}
}
