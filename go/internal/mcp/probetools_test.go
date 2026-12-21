package mcp

import (
	"fmt"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/probetest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// probeToolsNote: the note of bob's that file_note's "into" row files.
const probeToolsNote = "~/bob/home/2026-12-01_10-00-00_idea"

// probeToolsFolder: the folder of the main space (ProbeWiki keeps it in
// the store main) whose page rename_page's
// "into" row moves.
const probeToolsFolder = "main/pinfold"

// probeToolsInto: the tools' rows whose place is where something is put
// or named anew (design 6e-probe, Part C): a page or a folder renamed into it, a new
// page written there, a note filed into its folder, its folder watched
// and its folder's guides read. (A version <hash>@<key> of the made
// store, asked at all three, is spacedToolsRows' own.)
var probeToolsInto = []spacedToolsRow{
	{"rename_page", func(a spacedToolsAim) map[string]any {
		return map[string]any{"slug": probeToolsFolder + "/leaf", "new_slug": a.Folder + "/renamed"}
	}},
	{"rename_page", func(a spacedToolsAim) map[string]any {
		return map[string]any{"slug": probeToolsFolder + "/leaf", "new_slug": a.Folder}
	}},
	{"rename_page", func(a spacedToolsAim) map[string]any {
		return map[string]any{"slug": probeToolsFolder + "/", "new_slug": a.Folder + "/moved"}
	}},
	{"write_page", func(a spacedToolsAim) map[string]any {
		return map[string]any{"slug": a.Folder + "/fresh", "content": "# Fresh\n"}
	}},
	{"file_note", func(a spacedToolsAim) map[string]any {
		return map[string]any{"slug": probeToolsNote, "name": "Filed", "folder": a.Folder}
	}},
	{"watch_page", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Folder + "/"} }},
	{"read_guides", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Folder} }},
	{"read_guides", func(a spacedToolsAim) map[string]any { return map[string]any{"slug": a.Folder + "/"} }},
}

// probeToolsWiki: ProbeWiki with a store for bob's home too, holding his
// note probeToolsNote, so that file_note has a note of his to file, and a
// page in probeToolsFolder for rename_page to move (the page and its folder), its
// search index made; and what its store is asked of the probe's places,
// taken by each ask.
func probeToolsWiki(t *testing.T) (*wiki.Wiki, *probeToolsAsked) {
	t.Helper()
	wk, _ := wikitest.ProbeWiki(t)
	wikitest.OnSpaceStores(t, wk, append(probetest.Stores(), "~/bob/home")...)
	storetest.GitOn(t, wk.Store)
	for _, slug := range []string{probeToolsNote, probeToolsFolder + "/leaf"} {
		if said, failed := spacedToolsCall(t, wk, "write_page", map[string]any{"slug": slug, "content": "# Idea\n"}, probetest.Bob); failed {
			t.Fatalf("bob's %s couldn't be written: %s", slug, said)
		}
	}
	spacedToolsCall(t, wk, "search_wiki", map[string]any{"query": probetest.Page}, probetest.Bob) // the index, made at the first search
	asked := &probeToolsAsked{rels: map[string]bool{}}
	wk.Store.Routed = asked.routed
	return wk, asked
}

// probeToolsAsked: the rels in the probe's places its wiki's store was
// asked of (store.Store.Routed). Unlike the probe's Unseen, which fails
// on any, a listing's asks are let be (list_pages, search_wiki under a
// folder and rename_task_tag read every store, whatever is typed): what
// is held is that the asks are the same whichever state was typed, so a
// store asked of the typed name shows as a difference.
type probeToolsAsked struct {
	mu   sync.Mutex
	rels map[string]bool
}

func (p *probeToolsAsked) routed(rel string) {
	for _, f := range probetest.Places() {
		if rel == f || strings.HasPrefix(rel, f+"/") {
			p.mu.Lock()
			p.rels[rel] = true
			p.mu.Unlock()
		}
	}
}

// take: the rels asked since the last take, sorted.
func (p *probeToolsAsked) take() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := slices.Sorted(maps.Keys(p.rels))
	clear(p.rels)
	return out
}

// probeToolsAims: a triple's places as the tools' rows aim at them: each
// state's page and folder, its address, the probe's page word, and the
// made store's head, bare and as <hash>@<the state's store>.
func probeToolsAims(t *testing.T, wk *wiki.Wiki, tr probetest.Triple) []spacedToolsAim {
	t.Helper()
	head, err := exec.Command("git", "-C", filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(tr.Made)), "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatalf("git rev-parse in %q: %v", tr.Made, err)
	}
	h := strings.TrimSpace(string(head))
	var out []spacedToolsAim
	for _, f := range tr.States() {
		addr := f
		if rest, ok := strings.CutPrefix(f, "~/"); ok {
			addr = "~" + strings.TrimSuffix(rest, "/home")
		}
		a := wikitest.DoorsAim{Rel: f + "/" + probetest.Page, Folder: f, Addr: addr, Word: probetest.Page}
		out = append(out, spacedToolsAim{a, h, h + "@" + f})
	}
	return out
}

// probeToolsSaid: text with a's address and the probe's places each put
// as PLACE (their names are of equal length within a triple).
func probeToolsSaid(text string, a spacedToolsAim) string {
	return probetest.Swap(strings.ReplaceAll(text, a.Addr, "PLACE"))
}

// Every tool answers who can't see a place alike whether it is a made
// space, one with a list but no store, or none at all (design 6e-probe):
// bob, in none of the probe's places, and alice's connection given the
// main space alone, at each triple's three states, by every row of
// spacedToolsRows and probeToolsInto, get the same text and error flag
// once the place's name is put as PLACE, and the store is asked of the
// same rels of the probe's places, so never of the name typed.
func TestAToolTellsAnUnseenPlaceNothing(t *testing.T) {
	wk, asked := probeToolsWiki(t)
	rows := append(slices.Clone(spacedToolsRows), probeToolsInto...)
	for _, tr := range probetest.Triples {
		aims := probeToolsAims(t, wk, tr)
		for _, row := range rows {
			for _, who := range []asker.Asker{probetest.Bob, probetest.Narrowed} {
				var said []string
				for _, a := range aims {
					asked.take()
					text, failed := spacedToolsCall(t, wk, row.tool, row.args(a), who)
					said = append(said, fmt.Sprintf("%s (failed %v; the store asked of %q)", probeToolsSaid(text, a), failed, asked.take()))
				}
				if said[0] != said[1] || said[0] != said[2] {
					t.Errorf("%s %v by %s (narrowed %v) at %v:\nmade:   %s\nunmade: %s\nabsent: %s",
						row.tool, row.args(aims[0]), who.Name, who.NoPrivate, tr, said[0], said[1], said[2])
				}
			}
		}
	}
}
