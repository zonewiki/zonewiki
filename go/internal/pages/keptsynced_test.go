package pages

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

const keptSyncedMine = "# Mine\n"

// What a page held uncommitted is on disk in the history before a write
// over it: where the branch can't be synced the write is refused, the page
// as it was; where it can, it was synced at the commit that keeps the text.
func TestAKeptTextIsSyncedBeforeItIsWrittenOver(t *testing.T) {
	storeOnDiskOnly(t, "drafts on disk git hasn't committed, and git's files synced")
	alice := access.AsUser("alice")
	bobs := layouttest.Own("bob", "new.md")
	for name, c := range map[string]struct {
		rel string
		do  func(cn *Pages, ph shared.PagesHeld, path string) error
	}{
		"KeepPending": {"main/p.md", func(cn *Pages, ph shared.PagesHeld, path string) error {
			_, err := cn.KeepPending(ph, path, "main/p")
			return err
		}},
		"KeepPendingPages": {"main/p.md", func(cn *Pages, ph shared.PagesHeld, path string) error {
			_, err := cn.KeepPendingPages(ph, []string{path}, "p")
			return err
		}},
		"CommitOthersDraft": {"main/q.md", func(cn *Pages, ph shared.PagesHeld, path string) error {
			return cn.CommitOthersDraft(ph, alice, "main/q", path)
		}},
		"CommitOthersDrafts": {"main/q.md", func(cn *Pages, ph shared.PagesHeld, path string) error {
			_, err := cn.CommitOthersDrafts(ph, alice, []string{path}, nil)
			return err
		}},
		"CommitOthersDrafts, no known writer": {bobs, func(cn *Pages, ph shared.PagesHeld, path string) error {
			_, err := cn.CommitOthersDrafts(ph, alice, nil, []string{path})
			return err
		}},
		"a deletion": {"main/p.md", func(cn *Pages, ph shared.PagesHeld, _ string) error {
			_, err := cn.DeletePageOp(ph, alice, "main/p", "")
			return err
		}},
		"set aside": {"main/p.md", func(cn *Pages, ph shared.PagesHeld, _ string) error {
			s, err := cn.EditorRead("main/p")
			if err != nil {
				return err
			}
			return cn.SetAsideOp(ph, alice, s, keptSyncedMine, *s.Current)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			cn := unversionedWiki(t)
			ph := sharedtest.HoldPages(t, cn)
			cn.Cfg.Sync = true
			key, _, _ := place.StoreOf(c.rel)
			store := filepath.Join(cn.Cfg.Data, filepath.FromSlash(place.StoreFolder(key)))
			if name == "set aside" { // nothing uncommitted: only its own first commit keeps the text
				if r := storetest.GitIn(t, cn.Store, key, "commit", "-qm", "by hand", "--", "p.md"); r.Code != 0 {
					t.Fatal(r.Stderr)
				}
			}
			branch := filepath.Join(store, ".git", strings.TrimSpace(storetest.GitIn(t, cn.Store, key, "symbolic-ref", "HEAD").Stdout))
			path := filepath.Join(cn.Cfg.Data, filepath.FromSlash(c.rel))
			was, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if name == "set aside" { // the text it sets aside stays in the page
				was = []byte(keptSyncedMine)
			}
			broken, synced := errors.New("the disk refuses"), 0
			real := atomicfile.SyncFile
			t.Cleanup(func() { atomicfile.SyncFile = real })
			atomicfile.SyncFile = func(f *os.File) error {
				if f.Name() != branch {
					return nil
				}
				synced++ // one branch, one file: no two at once
				return broken
			}
			if err := c.do(cn, ph, path); err == nil || synced != 1 {
				t.Errorf("%v, the branch synced %d times; want an error of the one sync", err, synced)
			}
			if now, err := os.ReadFile(path); err != nil || string(now) != string(was) {
				t.Errorf("the page holds %q (%v), want %q", now, err, was)
			}
		})
	}
}
