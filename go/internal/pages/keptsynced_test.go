package pages

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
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
		"CommitOthersDrafts, a group's the writer isn't in": {layouttest.Space("dev", "g.md"), func(cn *Pages, ph shared.PagesHeld, path string) error {
			_, err := cn.CommitOthersDrafts(ph, access.AsUser("bob"), nil, []string{path})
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
			if group := layouttest.Space("dev", "g.md"); c.rel == group {
				pastContentCommitPage(t, cn, group, "# Ours\n", "Create g")
				accesstest.PutFile(t, cn.Access, group, []byte("# Ours, by hand\n"))
			}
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

// A hand edit committed by Commit is on disk in the history before the first
// write over it, which is refused with the page as it was where that can't
// be; the write after it syncs nothing of git's.
func TestAWriteSyncsWhatCommitCommitted(t *testing.T) {
	storeOnDiskOnly(t, "git's files synced")
	cn := unversionedWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	cn.Cfg.Sync = true
	alice := access.AsUser("alice")
	path := filepath.Join(cn.Cfg.Data, "main", "p.md")
	branch := filepath.Join(cn.Cfg.Data, "main", ".git", strings.TrimSpace(storetest.GitIn(t, cn.Store, "main", "symbolic-ref", "HEAD").Stdout))
	text := func() string {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	was, broken := text(), errors.New("the disk refuses")
	var held []string // what the page held at each sync of the branch
	real := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = real })
	atomicfile.SyncFile = func(f *os.File) error {
		if f.Name() != branch {
			return nil
		}
		held = append(held, text())
		return broken
	}
	write := func(text string) error {
		at, err := cn.PageStamp("main/p")
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = cn.LandFiles(ph, alice, []shared.FileLand{{Path: path, Text: &text, At: at}}, shared.FileWrites{}, store.Landing{User: "alice", Message: "Update p"})
		return err
	}
	if err := cn.CommitFile(ph, alice, "main/p.md"); err != nil || len(held) != 0 {
		t.Fatalf("%v, the branch synced %d times", err, len(held))
	}
	if err := write("# Over it\n"); !errors.Is(err, broken) || text() != was {
		t.Errorf("not synced: %v, the page holds %q", err, text())
	}
	broken = nil
	if err := write("# Over it\n"); err != nil {
		t.Error(err)
	}
	if !slices.Equal(held, []string{was, was}) {
		t.Errorf("the page at each sync of the branch: %q", held)
	}
	if err := write("# Once more\n"); err != nil || len(held) != 2 {
		t.Errorf("the write after it: %v, the branch synced %d times more", err, len(held)-2)
	}
}
