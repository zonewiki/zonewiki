package web

import (
	"html"
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
	"zonewiki/internal/wiki/wikitest"
)

// A version alice saved through Claude onto a draft bob wrote into reads
// "alice through Claude and bob" in a page's history and on Changes, as
// on the last change and in MCP: the author with their assistant, then
// the co-writers; Changes' title says the assistant acted for alice
// alone, and an author named among the co-writers too is named once.
func TestWritersWordingPutsTheAssistantAfterTheAuthor(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	p := "# P\n"
	wikitest.LandTexts(t, wk, "alice", "Update p (MCP)"+history.CommitTrailers("Claude", "")+"\n"+storage.CoWriterTrailer("bob")+"\n"+storage.CoWriterTrailer("alice"), map[string]*string{"p.md": &p})
	hist := html.UnescapeString(team15aGet(t, wk, "alice", "/history/p").Body.String())
	if !strings.Contains(hist, `<span class="hist-by"> · alice through Claude and bob</span>`) {
		t.Errorf("history row: %s", writersWordingAround(hist, "hist-by"))
	}
	changes := html.UnescapeString(team15aGet(t, wk, "alice", "/changes").Body.String())
	row := writersWordingAround(changes, "changes-who")
	for _, want := range []string{`<span class="hist-by">alice</span> <span class="changes-assistant" title="Written by an assistant acting for alice;`, `>through Claude</span><span class="hist-by"> and bob</span>`} {
		if !strings.Contains(row, want) {
			t.Errorf("Changes row lacks %q: %s", want, row)
		}
	}
}

// A commit no user authored (Zonewiki's own) through an assistant with a
// co-writer: the co-writers follow the chip with "and", not glued to it.
func TestChangesRowOfNoAuthorPutsAndBeforeTheCoWriters(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Store.Cfg.Caps.History = true
	if err := wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
	wikitest.WithUsers(t, wk, "alice", "bob")
	p := "# P\n"
	wikitest.LandTexts(t, wk, "", "Update p (MCP)"+history.CommitTrailers("Claude", "")+"\n"+storage.CoWriterTrailer("bob"), map[string]*string{"p.md": &p})
	row := writersWordingAround(html.UnescapeString(team15aGet(t, wk, "alice", "/changes").Body.String()), "changes-who")
	if want := `>through Claude</span><span class="hist-by"> and bob</span>`; !strings.Contains(row, want) {
		t.Errorf("Changes row lacks %q: %s", want, row)
	}
}

// writersWordingAround: the 400 bytes of page from the first mark.
func writersWordingAround(page, mark string) string {
	i := strings.Index(page, mark)
	if i < 0 {
		return "(no " + mark + ")"
	}
	return page[i:min(len(page), i+400)]
}
