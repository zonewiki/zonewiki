package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// Every user's drafts of the space go, one that doesn't parse and those of
// no name too; a neighbour's stay, and so do the folders they are in.
func TestDropSpaceDraftsTakesEveryUsers(t *testing.T) {
	pg := testPages(t, nil)
	for _, key := range []storage.StoreKey{"dev", "~/alice/dev"} {
		pg.WithPagesLocked(func(ph shared.PagesHeld) {
			files := map[string]string{}
			for _, user := range []string{"alice", "gone", ""} {
				for _, space := range []string{"dev", "dev2", "dev-x", "~/alice/dev", "~/alice/home", "~/alicia/dev"} {
					if err := pg.LeaveDraft(ph, user, space+"/a/plan", "text", ""); err != nil {
						t.Fatal(err)
					}
					p, _ := pg.leftDraftPath(user, space+"/a/plan")
					files[p] = space
				}
			}
			bad, _ := pg.leftDraftPath("alice", string(key)+"/a/plan")
			if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := pg.DropSpaceDrafts(ph, key); err != nil {
					t.Fatal(err)
				}
			}
			for p, space := range files {
				if _, err := os.Stat(p); (err == nil) != (space != string(key)) {
					t.Errorf("%s dropped: %s: %v", key, p, err)
				}
			}
			if _, err := os.Stat(filepath.Join(pg.LeftDraftsDir(), "alice", filepath.FromSlash(string(key)))); err == nil {
				t.Errorf("%s: its folder is still there", key)
			}
		})
	}
	testPages(t, nil).WithPagesLocked(func(ph shared.PagesHeld) {
		if err := pg.DropSpaceDrafts(ph, "dev"); err == nil {
			t.Error("dropped under another wiki's page lock")
		}
	})
}

// A link in the place of the drafts isn't followed: an error, which names no
// page, and the other users' go all the same.
func TestDropSpaceDraftsFollowsNoLink(t *testing.T) {
	pg := testPages(t, nil)
	outside := t.TempDir()
	kept := filepath.Join(outside, "markedpage.json")
	if err := os.WriteFile(kept, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(pg.LeftDraftsDir(), "alice"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(pg.LeftDraftsDir(), "alice", "dev")); err != nil {
		t.Fatal(err)
	}
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := pg.LeaveDraft(ph, "bob", "dev/plan", "text", ""); err != nil {
			t.Fatal(err)
		}
		err := pg.DropSpaceDrafts(ph, "dev")
		if err == nil || !strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "markedpage") {
			t.Errorf("%v", err)
		}
	})
	if _, err := os.Stat(kept); err != nil {
		t.Error("what the link leads to is gone")
	}
	if p, _ := pg.leftDraftPath("bob", "dev/plan"); p != "" {
		if _, err := os.Stat(p); err == nil {
			t.Error("bob's draft stayed")
		}
	}
}

// What the process keeps of the space's pages goes, and the kept histories
// whole; a neighbour's pages stay.
func TestForgetSpaceKeptForgetsPagesAndHistories(t *testing.T) {
	pg := testPages(t, nil)
	pg.deletions.wiki, pg.deletions.stores, pg.deletions.titles = pg.Cfg.Data, map[string]*storeDeletions{"dev": {}}, map[string]string{"dev/plan": "marked"}
	pg.LastCommits.Wiki, pg.LastCommits.done, pg.LastCommits.Pages = pg.Cfg.Data, make(chan struct{}), map[string]history.LastCommit{"dev/plan.md": {}}
	pg.editing.by = map[string]map[string]editingSeen{}
	for _, slug := range []string{"dev/plan", "dev2/plan", "~/alice/dev/plan"} {
		pg.MetaCache[slug], pg.NoshareCache[slug], pg.editing.by[slug] = pagefiles.PageMetaEntry{}, pagefiles.NoshareEntry{}, map[string]editingSeen{}
	}
	pg.ForgetSpaceKept("dev")
	if len(pg.MetaCache) != 2 || len(pg.NoshareCache) != 2 || len(pg.editing.by) != 2 {
		t.Errorf("%d titles, %d tags, %d editors", len(pg.MetaCache), len(pg.NoshareCache), len(pg.editing.by))
	}
	if pg.deletions.stores != nil || pg.deletions.titles != nil || pg.LastCommits.Pages != nil || pg.LastCommits.done != nil {
		t.Error("a history is kept")
	}
	if _, err := pg.ListDeletedPages([]string{"main"}, nil); err != nil {
		t.Errorf("Deleted Pages afterwards: %v", err)
	}
	pg.LastCommitsNow(nil)
}
