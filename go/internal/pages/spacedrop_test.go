package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/modetest"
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
	pg.LastCommits.Wiki, pg.LastCommits.done, pg.LastCommits.Pages = pg.Cfg.Data, make(chan struct{}), map[string]history.LastCommit{"dev/AGENTS.md": {}}
	pg.LastCommits.guides = map[string]bool{"dev/AGENTS.md": true}
	pg.editing.by = map[string]map[string]editingSeen{}
	for _, slug := range []string{"dev/plan", "dev2/plan", "~/alice/dev/plan"} {
		pg.MetaCache[slug], pg.NoshareCache[slug], pg.editing.by[slug] = pagefiles.PageMetaEntry{}, pagefiles.NoshareEntry{}, map[string]editingSeen{}
	}
	pg.ForgetSpaceKept("dev")
	if len(pg.MetaCache) != 2 || len(pg.NoshareCache) != 2 || len(pg.editing.by) != 2 {
		t.Errorf("%d titles, %d tags, %d editors", len(pg.MetaCache), len(pg.NoshareCache), len(pg.editing.by))
	}
	if pg.deletions.stores != nil || pg.deletions.titles != nil || pg.LastCommits.Pages != nil || pg.LastCommits.guides != nil || pg.LastCommits.done != nil {
		t.Error("a history is kept")
	}
	if _, err := pg.ListDeletedPages([]string{"main"}, nil); err != nil {
		t.Errorf("Deleted Pages afterwards: %v", err)
	}
	pg.LastCommitsNow(nil)
}

// All of one user's drafts go, of every space's pages, one that doesn't
// parse too; a link goes and not what it leads to, none there is fine, and
// no name reaches another folder.
func TestDropUserDraftsTakesOneUsersAlone(t *testing.T) {
	pg := testPages(t, nil)
	outside := filepath.Join(t.TempDir(), "kept.json")
	if err := os.WriteFile(outside, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		leave := func(user, slug string) string {
			if err := pg.LeaveDraft(ph, user, slug, "text", ""); err != nil {
				t.Fatal(err)
			}
			p, _ := pg.leftDraftPath(user, slug)
			return p
		}
		kept := []string{leave("alicia", "main/links"), leave("", "main/links"), outside}
		leave("alice", "main/links")
		if err := os.WriteFile(leave("alice", "~/alice/journal/day"), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
		folder := filepath.Join(pg.LeftDraftsDir(), "alice")
		if err := os.Symlink(filepath.Dir(outside), filepath.Join(folder, "dev")); err != nil {
			t.Fatal(err)
		}
		for i := range 3 {
			if err := pg.DropUserDrafts(ph, "alice"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(folder); !os.IsNotExist(err) {
				t.Errorf("run %d: her folder: %v", i, err)
			}
			if i == 1 { // the folder itself a link
				if err := os.Symlink(filepath.Dir(outside), folder); err != nil {
					t.Fatal(err)
				}
			}
		}
		for _, user := range []string{"", ".", "..", "../drafts", "alicia/main"} {
			if err := pg.DropUserDrafts(ph, user); err == nil {
				t.Errorf("%q: no error", user)
			}
		}
		for _, p := range kept {
			if _, err := os.Stat(p); err != nil {
				t.Errorf("gone too: %v", err)
			}
		}
	})
	testPages(t, nil).WithPagesLocked(func(ph shared.PagesHeld) {
		if err := pg.DropUserDrafts(ph, "alicia"); err == nil {
			t.Error("dropped under another wiki's page lock")
		}
	})
}

// Drafts that can't be reached or deleted are an error, never read as none,
// which names the user and no page.
func TestDropUserDraftsSaysWhatStays(t *testing.T) {
	pg := testPages(t, nil)
	if err := os.WriteFile(pg.LeftDraftsDir(), []byte("no folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := pg.DropUserDrafts(ph, "alice"); err == nil || !strings.Contains(err.Error(), "alice") {
			t.Errorf("a file in the place of the drafts: %v", err)
		}
	})
	if err := os.Remove(pg.LeftDraftsDir()); err != nil {
		t.Fatal(err)
	}
	if os.Geteuid() == 0 {
		return // root deletes in a folder that isn't writable
	}
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		if err := pg.LeaveDraft(ph, "alice", "main/markedpage", "text", ""); err != nil {
			t.Fatal(err)
		}
		p, _ := pg.leftDraftPath("alice", "main/markedpage")
		if err := os.Chmod(filepath.Dir(p), 0o500); err != nil {
			t.Fatal(err)
		}
		err := pg.DropUserDrafts(ph, "alice")
		if err == nil || !strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "markedpage") {
			t.Errorf("%v", err)
		}
		if err := os.Chmod(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := pg.DropUserDrafts(ph, "alice"); err != nil {
			t.Errorf("mended: %v", err)
		}
	})
}

// A draft's folder that can't be deleted is an error that names the user,
// never the page nor the server's path, for a space's and a user's drafts.
func TestDroppedDraftsErrorsNameNoPath(t *testing.T) {
	pg := testPages(t, nil)
	folder := filepath.Join(pg.LeftDraftsDir(), "alice", "dev", "markedpage")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "x.json"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	modetest.Unreadable(t, folder)
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		for what, err := range map[string]error{"the space's": pg.DropSpaceDrafts(ph, "dev"), "the user's": pg.DropUserDrafts(ph, "alice")} {
			if err == nil || !strings.Contains(err.Error(), "alice") || strings.Contains(err.Error(), "markedpage") || strings.Contains(err.Error(), pg.Cfg.Data) {
				t.Errorf("%s: %v", what, err)
			}
		}
	})
}
