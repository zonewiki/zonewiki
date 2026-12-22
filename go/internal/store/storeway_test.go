package store

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/storage"
)

// storeWayLinked: the folder at rel in st's wiki moved out of it and a
// link put at its place to where it went; the folder it links to.
func storeWayLinked(t *testing.T, st *Store, rel string) string {
	t.Helper()
	at := filepath.Join(st.Cfg.Data, filepath.FromSlash(rel))
	to := filepath.Join(t.TempDir(), "moved")
	if err := os.Rename(at, to); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, at); err != nil {
		t.Fatal(err)
	}
	return to
}

// storeWayRefused: err is a refusal of the way, never "not there".
func storeWayRefused(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil || errors.Is(err, storage.ErrNotExist) || errors.Is(err, os.ErrNotExist) {
		t.Errorf("%s: %v; want refused, not not there", what, err)
	}
}

// A store opened earlier whose folder, or a folder on its way (~/alice,
// ~), is now a link is never reached through it: its read, its listing
// and a landing that deletes in it are refused, never "not there", and
// the file linked to is still there; storeWay names the link and
// follows nothing.
func TestStoreWayRefusesALinkedStore(t *testing.T) {
	for _, c := range []struct{ name, key, link string }{
		{"at the store's folder", "dev", "dev"},
		{"at the user's folder", "~/alice/journal", "~/alice"},
		{"at the users' folder", "~/alice/journal", "~"},
	} {
		t.Run(c.name, func(t *testing.T) {
			st := firstWriteStore(t, true)
			rel := c.key + "/p.md"
			if _, err := firstWriteLand(t, st, rel, "# kept\n"); err != nil {
				t.Fatal(err)
			}
			pages := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
			if text, _, err := pages.Read(t.Context(), c.key+"/p"); err != nil || text != "# kept\n" {
				t.Fatalf("read before the link: %q, %v", text, err)
			}
			to := storeWayLinked(t, st, c.link)
			err := st.storeWay(storage.StoreKey(c.key))
			storeWayRefused(t, "storeWay", err)
			if err != nil && !strings.Contains(err.Error(), "is a link") {
				t.Errorf("storeWay: %v; want the link named", err)
			}
			_, _, err = pages.Read(t.Context(), c.key+"/p")
			storeWayRefused(t, "read", err)
			err = pages.Names(context.Background(), storage.Whole(), func(string) bool { return true })
			storeWayRefused(t, "listing", err)
			_, err = st.LandWrites(t.Context(), Landing{User: "alice", Message: "Delete", AsksNoRoom: true,
				Writes: []storage.Write{{Rel: rel}}})
			storeWayRefused(t, "landing a delete", err)
			linked := filepath.Join(to, filepath.FromSlash(strings.TrimPrefix(rel, c.link+"/")))
			if b, err := os.ReadFile(linked); err != nil || string(b) != "# kept\n" {
				t.Errorf("the file linked to: %q, %v", b, err)
			}
		})
	}
}

// A file at a store's folder, or on the way to it, is told as a file on a
// page's way below the root is (syscall.ENOTDIR: no page can be there),
// still never "not there"; a link isn't (its folder may hold the pages).
// Of a store not made yet the same (unmadeWay), which names no folder.
func TestStoreWayTellsAFileFromALink(t *testing.T) {
	st := firstWriteStore(t, true)
	data := st.dataDir()
	if err := os.WriteFile(filepath.Join(data, "plans"), []byte("raw"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(data, "linked")); err != nil {
		t.Fatal(err)
	}
	for key, file := range map[storage.StoreKey]bool{"plans": true, "linked": false} {
		root, unmade := st.unmadeWay(key)
		if root != "" {
			t.Errorf("unmadeWay(%s): the folder %q, want none", key, root)
		}
		for what, err := range map[string]error{"storeWay": st.storeWay(key), "unmadeWay": unmade} {
			storeWayRefused(t, what+" "+string(key), err)
			if errors.Is(err, syscall.ENOTDIR) != file {
				t.Errorf("%s(%s): %v; ENOTDIR wanted: %v", what, key, err, file)
			}
		}
	}
}

// A part of the way not there is nil (not made is the first write's
// question), as is the store "", a wiki kept whole.
func TestStoreWayMissingPartIsNil(t *testing.T) {
	st := firstWriteStore(t, true)
	for _, key := range []storage.StoreKey{"", "plans", "~/alice/journal", "~/bob/home"} {
		if err := st.storeWay(key); err != nil {
			t.Errorf("%q: %v; want nil", key, err)
		}
	}
}

// A start over a listed store whose folder is a link: a scan again
// refuses it, the store kept in the table and refused at its way; a
// fresh start's first scan refuses, its pages refusing with why (never
// "not there"); nothing in the folder linked to is read or changed.
func TestStoreWayAStartOverALinkedStore(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "dev/p.md", "# kept\n"); err != nil {
		t.Fatal(err)
	}
	to := storeWayLinked(t, st, "dev")
	if _, err := st.scanStores(); err == nil || !strings.Contains(err.Error(), "is no folder") {
		t.Errorf("a scan again: %v; want dev no folder", err)
	}
	rules := storage.NameRules{Page: func(string) bool { return true }}
	_, _, err := st.OpenPages(rules).Read(t.Context(), "dev/p")
	storeWayRefused(t, "read after a scan again", err)

	fresh, err := NewIn(st.Cfg.Data, nil, "", func(Commit) {}, func() {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(fresh) })
	fresh.Cfg.Caps.History = true
	if err := takeFolderScan(t, fresh); err == nil || !strings.Contains(err.Error(), "is no folder") {
		t.Errorf("a fresh start's scan: %v; want dev no folder", err)
	}
	_, _, err = fresh.OpenPages(rules).Read(t.Context(), "dev/p")
	storeWayRefused(t, "read after a fresh start", err)
	if b, err := os.ReadFile(filepath.Join(to, "p.md")); err != nil || string(b) != "# kept\n" {
		t.Errorf("the file linked to: %q, %v", b, err)
	}
}

// A file of the wiki's on disk landed by its path (GitCommit, landPaths)
// in a store whose folder is now a link is refused, and nothing is
// committed in the repository linked to.
func TestStoreWayRefusesALandingOfPathsThroughALink(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "dev/p.md", "# kept\n"); err != nil {
		t.Fatal(err)
	}
	to := storeWayLinked(t, st, "dev")
	if err := os.WriteFile(filepath.Join(to, "q.md"), []byte("# q\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := st.GitCommit("alice", "Add q", filepath.Join(st.Cfg.Data, "dev", "q.md"))
	storeWayRefused(t, "GitCommit", err)
	if log := makeRepoGit(t, to, "log", "--format=%s"); strings.Contains(log, "Add q") {
		t.Errorf("committed through the link: %q", log)
	}
}

// The wiki's size asked before its pages are opened (contentSize's own
// router) is refused where a store's folder is a link, never a size
// read through it.
func TestStoreWayRefusesASizeThroughALink(t *testing.T) {
	st := firstWriteStore(t, true)
	if _, err := firstWriteLand(t, st, "dev/p.md", "# kept\n"); err != nil {
		t.Fatal(err)
	}
	fresh, err := NewIn(st.Cfg.Data, nil, "", func(Commit) {}, func() {}, func(old, s *Settings) {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(fresh) })
	fresh.Cfg.Caps.History = true
	if err := takeFolderScan(t, fresh); err != nil {
		t.Fatal(err)
	}
	if _, err := fresh.contentSize(t.Context()); err != nil {
		t.Fatalf("size before the link: %v", err)
	}
	storeWayLinked(t, fresh, "dev")
	n, err := fresh.contentSize(t.Context())
	storeWayRefused(t, fmt.Sprintf("size (%d)", n), err)
}

// A part of the way that can't be looked at (an lstat failing other than
// "not there": here the wiki's folder lies below a file) is an error,
// never nil and never "not there".
func TestStoreWayAWayThatCantBeLookedAtIsAnError(t *testing.T) {
	st := firstWriteStore(t, true)
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	st.repos.Lock()
	st.Cfg.Data = filepath.Join(file, "data")
	st.repos.Unlock()
	for _, key := range []storage.StoreKey{"dev", "~/alice/journal"} {
		err := st.storeWay(key)
		storeWayRefused(t, string(key), err)
		if err != nil && !strings.Contains(err.Error(), "can't be looked at") {
			t.Errorf("%s: %v; want can't be looked at", key, err)
		}
	}
}
