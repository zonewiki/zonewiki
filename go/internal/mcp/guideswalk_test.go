package mcp

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The guides a write asks for a page of any space start with the wiki's
// guide, on either layout: wiki-guide in one repository, main/wiki-guide
// with a repository per space (format 4), where the main space's folder
// is on no other page's way; then the folders from the page's space down,
// a space's guide only to who sees that space.
func TestGuidesWalkAsksTheWikisGuideOfEverySpace(t *testing.T) {
	for _, spaced := range []bool{false, true} {
		guide, main, dev, own, journal := "wiki-guide", "", "spaces/dev", "spaces/~/alice", "spaces/~/alice/journal"
		if spaced {
			guide, main, dev, own, journal = "main/wiki-guide", "main/", "dev", "~/alice/home", "~/alice/journal"
		}
		wk := wikitest.New(t, map[string]string{
			guide: "# Guide\n\nRule W.\n", dev + "/AGENTS": "# Dev\n\nRule D.\n", dev + "/plan": "# Plan\n",
			own + "/pantry": "# Pantry\n", own + "/AGENTS": "# Own\n\nRule A.\n",
			dev + "/sub/AGENTS": "# Sub\n\nRule S.\n", dev + "/sub/x": "# X\n",
			main + "a/AGENTS": "# A\n\nRule M.\n", main + "a/x": "# X\n",
			journal + "/AGENTS": "# Journal\n\nRule J.\n", journal + "/x": "# X\n",
		})
		if spaced {
			wikitest.OnSpaceStores(t, wk, "main", "dev", "~/alice/home", "~/alice/journal", "~/bob/home")
		}
		guidesWalkJournal(t, wk) // before the groups, whose writing takes up the spaces' files
		wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
		// alice's personal folder holds journal's in one repository: its
		// guide is on the way there, never with a repository per space.
		journalWant := []string{guide, own + "/AGENTS", journal + "/AGENTS"}
		if spaced {
			journalWant = []string{guide, journal + "/AGENTS"}
		}
		for _, c := range []struct {
			who, page string
			want      []string
		}{
			{"alice", own + "/pantry", []string{guide, own + "/AGENTS"}},
			{"alice", dev + "/plan", []string{guide, dev + "/AGENTS"}},
			{"bob", dev + "/new", []string{guide}}, // dev's guide not to who isn't in dev
			{"alice", dev + "/sub/x", []string{guide, dev + "/AGENTS", dev + "/sub/AGENTS"}},
			{"alice", main + "a/x", []string{guide, main + "a/AGENTS"}},
			{"alice", journal + "/x", journalWant},
		} {
			found, err := toolsFor(wk).guidesFor(c.page, access.AsUser(c.who))
			var got []string
			for _, g := range found {
				got = append(got, g.slug)
			}
			if err != nil || !slices.Equal(got, c.want) {
				t.Errorf("spaced %v, %s's guides for %s: %v %v, want %v", spaced, c.who, c.page, got, err, c.want)
			}
		}
	}
}

// guidesWalkJournal: alice's private space journal, by its file in the
// wiki's .zone/spaces/ (as MakePrivateSpaceOp writes it), on disk on
// every store, the SQLite store's too.
func guidesWalkJournal(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	p := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, "~alice", "journal")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("title = Journal\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
