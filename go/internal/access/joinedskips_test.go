//go:build unix

// What a listing joined of several stores' skips didn't see (the
// router's fan-out joins each store's Skipped): every store's part; and a
// skip the router wrapped, read through Access: a real store's skip on
// disk (a page's file that is no file, a folder that can't be listed) in
// one store of the wiki's, the others read.

package access

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// placeUnseen names the folders of every Skipped of a join, not only the
// first's: an uploads folder skipped in the second store is kept too.
func TestPlaceUnseenNamesEveryJoinedSkip(t *testing.T) {
	t.Parallel()
	err := errors.Join(fmt.Errorf("main: %w", &storage.Skipped{Entries: []string{"main/a: why"}, Folders: []string{"main/a"}}),
		fmt.Errorf("dev: %w", &storage.Skipped{Entries: []string{"dev/b: why"}, Folders: []string{"dev/b"}}))
	if got := placeUnseen("x", err); !slices.Equal(got, []string{"main/a", "dev/b"}) {
		t.Errorf("placeUnseen: %q; want both stores' folders", got)
	}
}

// joinedSkipsIn: the store key's folder (a user's or a space's, with the
// pages given by their paths inside it) made on disk and the stores read
// again, so the router opens it beside main's; then what is: a FIFO at
// the page fifo (a page's file that is no file: skipped alone), a folder
// denied that can't be listed (skipped whole), where not "".
func joinedSkipsIn(t *testing.T, ac *Access, key string, pages []string, fifo, denied string) {
	t.Helper()
	dir := filepath.Join(ac.Cfg.Data, filepath.FromSlash(key))
	for _, p := range pages {
		file := filepath.Join(dir, filepath.FromSlash(p)+".md")
		mustDo(t, os.MkdirAll(filepath.Dir(file), 0o755))
		mustDo(t, os.WriteFile(file, []byte("# Page\n"), 0o644))
	}
	if _, err := ac.StartStores(ac.Settings()); err != nil {
		t.Fatal(err)
	}
	if fifo != "" {
		mustDo(t, syscall.Mkfifo(filepath.Join(dir, filepath.FromSlash(fifo)+".md"), 0o644))
	}
	if denied != "" {
		folder := filepath.Join(dir, filepath.FromSlash(denied))
		mustDo(t, os.Chmod(folder, 0))
		t.Cleanup(func() { _ = os.Chmod(folder, 0o755) })
	}
}

// IterPagesStrict reads a Skipped the router wrapped: a page skipped
// alone is left out, the rest handed out (another store's too); a folder
// skipped is the error.
func TestIterPagesStrictReadsAWrappedSkip(t *testing.T) {
	accessOnDiskOnly(t, "a FIFO and a folder that can't be listed only a disk has")
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	for _, c := range []struct {
		name, fifo, denied string
		fails              bool
	}{
		{"a page that is no file", "s", "", false},
		{"a folder denied", "", "d", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			ac := testAccess(t, map[string]string{"main/notes": "# Notes\n"})
			withUsers(t, ac, "bob")
			joinedSkipsIn(t, ac, "~/bob/home", []string{"p", "d/x"}, c.fifo, c.denied)
			got, err := ac.IterPagesStrict()
			if c.fails != (err != nil) {
				t.Fatalf("IterPagesStrict: %v, %v; want an error %v", got, err, c.fails)
			}
			has := func(slug string) bool {
				return slices.ContainsFunc(got, func(p pagefiles.PageFile) bool { return p.Slug == slug })
			}
			if !c.fails && (!has("main/notes") || !has("~/bob/home/p") || has("~/bob/home/s")) {
				t.Errorf("IterPagesStrict: %v; want main/notes and ~/bob/home/p, not the skipped page", got)
			}
		})
	}
}

// The space guides' reading takes a Skipped the router wrapped as the
// folder it names: that user's place unread, another space read.
func TestGuideReadingKeepsAWrappedSkip(t *testing.T) {
	accessOnDiskOnly(t, "a folder that can't be listed only a disk has")
	if !modetest.FolderModeHolds(t) {
		t.Skip("root lists any folder")
	}
	ac, _ := configAccess(t, entriesUser("bob", "")+entriesUser("carol", ""))
	writeSpace(t, ac, "garden", "members = carol:owns\n")
	joinedSkipsIn(t, ac, "garden", []string{"x"}, "", "")
	joinedSkipsIn(t, ac, "~/bob/home", []string{"p", "d/x"}, "", "d")
	garden, bobs := ac.PlaceOf("garden/x"), ac.PlaceOf("~/bob/home/x")
	g := ac.spaceGuidesReading()
	if !g.unread(bobs) || g.unread(garden) {
		t.Errorf("a wrapped skip of bob's folder: bob's unread %v, garden's unread %v", g.unread(bobs), g.unread(garden))
	}
}
