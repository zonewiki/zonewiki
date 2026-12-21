package spaces

// Spaces' tests on whichever store keeps the wiki: what a hand puts in
// the wiki's folder, and whether a page is there, asked of that store.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// spacesByHand: text put at rel as a hand does it, outside Zonewiki: the
// file written in the wiki's folder (no commit), or, where the wiki is
// kept in another store (store.OpenerInUse(): the SQLite store), landed in
// it, which keeps no file of a page on disk (wikitest.ByHand's way for
// spaces' wiki, which is no wiki.Wiki).
func spacesByHand(t *testing.T, wk *spacesTestWiki, rel, text string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		spacesByHandRepo(t, wk, rel)
		p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		return
	}
	wk.PageStore() // opens the pages, which a Landing of Writes lands in
	l := store.Landing{Message: "By hand", Writes: []storage.Write{{Rel: rel, Text: &text}}}
	if _, err := wk.LandWrites(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

// spacesByHandRepo: where git keeps the wiki and the folder of the store
// rel is in isn't there yet, that store made a listed repository first
// (storetest.GitOn's also key), as its first write through Zonewiki makes
// it: a hand writes into a store Zonewiki made. A folder already there is
// left as the test made it (one with no repository is the test's case).
func spacesByHandRepo(t *testing.T, wk *spacesTestWiki, rel string) {
	t.Helper()
	key, _, ok := place.StoreOf(wk.Layout(), rel)
	if !ok || key == "" || !wk.Cfg.Caps.History {
		return
	}
	if _, err := os.Lstat(filepath.Join(wk.Cfg.Data, filepath.FromSlash(key))); errors.Is(err, fs.ErrNotExist) {
		storetest.GitOn(t, wk.Store, storage.StoreKey(key))
	}
}

// spaceFileAlone: the space name's file is text, written past Zonewiki
// and taken up, its store not made: a space made and never written to
// yet, or, where its store is there, its file changed alone
// (spacesWriteSpace makes the store's repository too).
func spaceFileAlone(t *testing.T, wk *spacesTestWiki, name, text string) {
	t.Helper()
	p := wk.StatePath(people.SpaceFilesDir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
}

// privateFileGone: the file of alice's private space name taken away and
// the change taken up, as Remove takes it: its folder and what is in it
// stay.
func privateFileGone(t *testing.T, wk *spacesTestWiki, name string) {
	t.Helper()
	if err := os.Remove(wk.StatePath(people.SpaceFilesDir, "~alice", name)); err != nil {
		t.Fatal(err)
	}
	wk.TakeSpacesNow()
}

// spacesPathByHand: the file at path (in the wiki's folder) holds text as
// a hand writes it: written on disk with mode where git keeps the wiki
// (its folder already there, as os.WriteFile wants it), else landed in
// its store as spacesByHand lands it.
func spacesPathByHand(t *testing.T, wk *spacesTestWiki, path, text string, mode os.FileMode) {
	t.Helper()
	if store.OpenerInUse() == nil {
		if err := os.WriteFile(path, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		return
	}
	spacesByHand(t, wk, spacesRelOf(t, wk, path), text)
}

// spacesRelOf: path's name in the wiki's folder, as its store names it.
func spacesRelOf(t *testing.T, wk *spacesTestWiki, path string) string {
	t.Helper()
	rel, err := filepath.Rel(wk.Cfg.Data, path)
	if err != nil || !filepath.IsLocal(rel) {
		t.Fatalf("%s: no file in the wiki's folder %s", path, wk.Cfg.Data)
	}
	return filepath.ToSlash(rel)
}

// spacesTasksByHand: the task file at path (in the wiki's folder) holds
// tasks as a hand writes it: written on disk (taskfiles.Write) where git
// keeps the wiki, else landed in its store as spacesByHand lands a page.
func spacesTasksByHand(t *testing.T, wk *spacesTestWiki, path string, tasks ...*access.Task) {
	t.Helper()
	if store.OpenerInUse() == nil {
		if err := taskfiles.Write(path, tasks, false); err != nil {
			t.Fatal(err)
		}
		return
	}
	text, err := taskmodel.Encode(tasks)
	if err != nil {
		t.Fatal(err)
	}
	spacesByHand(t, wk, spacesRelOf(t, wk, path), text)
}

// spacesGoneByHand: the file rel taken away by hand, outside Zonewiki:
// removed from the wiki's folder (nothing there is no error), or, where
// the wiki is kept in another store, its removal landed in it.
func spacesGoneByHand(t *testing.T, wk *spacesTestWiki, rel string) {
	t.Helper()
	if store.OpenerInUse() == nil {
		if err := os.Remove(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return
	}
	if !spacesThere(t, wk, rel) {
		return
	}
	wk.PageStore()
	l := store.Landing{Message: "By hand", Writes: []storage.Write{{Rel: rel}}}
	if _, err := wk.LandWrites(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

// spacesCommitAs: wk.GitCommit of paths by user where git keeps the wiki;
// else each landed in the wiki's store by user with message: a file put
// on disk with its text (the disk's copy then taken away), one only in
// the store with its text again, and what is neither, every file the
// store holds there, removed.
func spacesCommitAs(t *testing.T, wk *spacesTestWiki, user, message string, paths ...string) error {
	t.Helper()
	if store.OpenerInUse() == nil {
		return wk.GitCommit(user, message, paths...)
	}
	var writes []storage.Write
	for _, p := range paths {
		rel := spacesRelOf(t, wk, p)
		if b, err := os.ReadFile(p); err == nil {
			text := string(b)
			writes = append(writes, storage.Write{Rel: rel, Text: &text})
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		} else if b, err := spacesReadFile(t, wk, p); err == nil {
			text := string(b)
			writes = append(writes, storage.Write{Rel: rel, Text: &text})
		} else {
			for _, r := range spacesEntriesUnder(t, wk, rel) {
				writes = append(writes, storage.Write{Rel: r})
			}
		}
	}
	wk.PageStore()
	_, err := wk.LandWrites(context.Background(), store.Landing{User: user, Message: message, Writes: writes})
	return err
}

// spacesThere: the page or file rel is there: on disk (pagefiles.Exists)
// where git keeps the wiki, else in its store (a page asked by its slug).
func spacesThere(t *testing.T, wk *spacesTestWiki, rel string) bool {
	t.Helper()
	if store.OpenerInUse() == nil {
		return pagefiles.Exists(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
	}
	var err error
	if slug, page := strings.CutSuffix(rel, ".md"); page {
		_, err = wk.PageStore().Stat(context.Background(), slug)
	} else {
		_, err = wk.FileStore().Stat(context.Background(), rel)
	}
	if err != nil && !errors.Is(err, storage.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// spacesTextOf: the text of the page or file rel, on disk where git keeps
// the wiki, else in its store; "" where it isn't there.
func spacesTextOf(t *testing.T, wk *spacesTestWiki, rel string) string {
	t.Helper()
	if store.OpenerInUse() == nil {
		b, _ := os.ReadFile(filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)))
		return string(b)
	}
	if slug, page := strings.CutSuffix(rel, ".md"); page {
		text, _ := wk.PageText(nil, slug)
		return text
	}
	f, err := wk.FileStore().Open(context.Background(), rel)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	return string(b)
}

// spacesInStore: path's rel where the wiki is kept in a store other than
// git's and path lies in it; false where path is read on disk: git's
// wiki, Zonewiki's own state (.zone and the other dot files), or a path outside the wiki's folder.
func spacesInStore(wk *spacesTestWiki, path string) (string, bool) {
	if store.OpenerInUse() == nil {
		return "", false
	}
	rel, err := filepath.Rel(wk.Cfg.Data, path)
	if err != nil || !filepath.IsLocal(rel) {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if strings.HasPrefix(rel, ".") { // .zone, .zone-format, .git: on disk
		return "", false
	}
	return rel, true
}

// spacesReadFile: os.ReadFile of path, asked of the wiki's store where it
// keeps path (spacesInStore); an error that is os.ErrNotExist where the
// store hasn't it.
func spacesReadFile(t *testing.T, wk *spacesTestWiki, path string) ([]byte, error) {
	t.Helper()
	rel, ok := spacesInStore(wk, path)
	if !ok {
		return os.ReadFile(path)
	}
	f, err := wk.FileStore().Open(context.Background(), rel)
	if errors.Is(err, storage.ErrNotExist) {
		return nil, fmt.Errorf("%s: %w", rel, os.ErrNotExist)
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// spacesPageText: the text of the page slug, read as spacesReadFile reads
// its file.
func spacesPageText(t *testing.T, wk *spacesTestWiki, slug string) (string, error) {
	t.Helper()
	b, err := spacesReadFile(t, wk, filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug)+".md"))
	return string(b), err
}

// spacesFileText: the text of the file at path, "" where it can't be read
// (spacesReadFile).
func spacesFileText(t *testing.T, wk *spacesTestWiki, path string) string {
	t.Helper()
	b, _ := spacesReadFile(t, wk, path)
	return string(b)
}

// spacesExists: pagefiles.Exists of path, asked of the wiki's store where
// it keeps path: a file there, or a folder holding anything.
func spacesExists(t *testing.T, wk *spacesTestWiki, path string) bool {
	t.Helper()
	rel, ok := spacesInStore(wk, path)
	if !ok {
		return pagefiles.Exists(path)
	}
	if _, err := wk.FileStore().Stat(context.Background(), rel); err == nil {
		return true
	} else if !errors.Is(err, storage.ErrNotExist) && !errors.Is(err, syscall.EISDIR) {
		t.Fatal(err)
	}
	return len(spacesEntriesUnder(t, wk, rel)) > 0
}

// spacesEntriesUnder: the rels of every file the store holds below the
// folder rel.
func spacesEntriesUnder(t *testing.T, wk *spacesTestWiki, rel string) []string {
	t.Helper()
	var rels []string
	err := wk.FileStore().Entries(context.Background(), storage.Under(rel), func(e storage.Entry) bool {
		rels = append(rels, e.Rel)
		return true
	})
	if err != nil && !errors.Is(err, storage.ErrNotExist) {
		t.Fatal(err)
	}
	return rels
}

// spacesOnDiskOnly: wikitest.OnDiskOnly for spaces' tests (which can't
// import wikitest: it imports the wiki, which imports spaces): the test
// skipped where the wiki is kept in a store other than git's, since only
// a wiki kept as files on disk has what it checks (why).
func spacesOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if store.OpenerInUse() != nil {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}
