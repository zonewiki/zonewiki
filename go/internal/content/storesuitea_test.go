package content

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// The helpers of content's tests that run on either store: the git
// store's files on disk, or, under the tag sqlitestore, the SQLite
// store (store.OpenStore). Content can't import wikitest (it imports the
// wiki), so these are its copies of wikitest's LandTexts, OnDiskOnly and
// NotYetOnSQLite.

// storeLandA: texts (rel to text; nil removes) landed as user's version
// with message through the wiki's store, whichever keeps it: a test's
// setup of pages as Zonewiki writes them (wikitest.LandTexts). Returns
// the version's id.
func storeLandA(t testing.TB, cn *Content, user, message string, texts map[string]*string) string {
	t.Helper()
	rels := make([]string, 0, len(texts))
	for rel := range texts {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		writes = append(writes, storage.Write{Rel: rel, Text: texts[rel]})
	}
	cn.PageStore() // opens the pages, which a Landing of Writes lands in
	id, err := cn.Land(store.Landing{User: user, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// storeTextA: the address of a copy of s, a text for storeLandA.
func storeTextA(s string) *string { return &s }

// storePageA: the file rel (its path from the wiki's folder: a page's
// ends in ".md") as the wiki's store has it ("" where it has none).
func storePageA(cn *Content, rel string) string {
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		text, _, err := cn.PageStore().Read(context.Background(), slug)
		if err != nil {
			return ""
		}
		return text
	}
	f, err := cn.FileStore().Open(context.Background(), rel)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return ""
	}
	return string(b)
}

// storeOnDiskOnlyA: the test skipped on a store other than git's, since
// what it looks at only a disk or git has (wikitest.OnDiskOnly).
func storeOnDiskOnlyA(t testing.TB, why string) {
	t.Helper()
	if store.OpenStore != nil {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// storeNotYetA: the test skipped on a store other than git's, since
// Zonewiki doesn't yet do there what it checks (wikitest.NotYetOnSQLite).
func storeNotYetA(t testing.TB, why string) {
	t.Helper()
	if store.OpenStore != nil {
		t.Skip("not yet on this store: " + why)
	}
}

// storeMirrorA: the files at rels (paths from the wiki's folder) as the
// test wrote them on disk, taken into the wiki's store as a hand does it
// (foldersByHand): nothing more on git, which reads the disk; on the
// SQLite store each landed in its database through a handle of its own,
// no hook told (wikitest.ByHand), the file there now or gone. A hidden
// one (.zone, .git) stays on disk alone.
func storeMirrorA(t testing.TB, cn *Content, rels ...string) {
	t.Helper()
	if store.OpenStore == nil {
		return
	}
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		if strings.HasPrefix(rel, ".") || strings.Contains(rel, "/.") {
			continue // Zonewiki's and git's own (.zone, .git), on disk on every store
		}
		w := storage.Write{Rel: rel}
		if b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err == nil {
			w.Text = storeTextA(string(b))
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		writes = append(writes, w)
	}
	all := func(string) bool { return true }
	s, err := store.OpenStore.Open(filepath.Join(cn.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if len(writes) == 0 {
		return
	}
	if _, err := s.Land(context.Background(), storage.Landing{Message: "By hand", Writes: writes}); err != nil {
		t.Fatal(err)
	}
}

// storeRelA: path's path from the wiki's folder, as the store names it.
func storeRelA(cn *Content, path string) string {
	rel, _ := filepath.Rel(cn.Cfg.Data, path)
	return filepath.ToSlash(rel)
}

// storeFileA: the text of the file at path as the wiki's store has it
// ("" where it has none): fileText's on git.
func storeFileA(t *testing.T, cn *Content, path string) string {
	t.Helper()
	if store.OpenStore == nil {
		return fileText(t, path)
	}
	return storePageA(cn, storeRelA(cn, path))
}

// storeCommitA: GitCommit of the files at paths (absolute; a folder: every
// file in it but hidden ones and the store's database) as the test wrote
// them on disk: on git that commit; on the SQLite store, which can't land
// files written on disk, their texts landed through it as user's version
// with message (storeLandA's way), one whose file is gone removed; the
// files that aren't pages by hand (storeMirrorA).
func storeCommitA(t testing.TB, cn *Content, user, message string, paths ...string) error {
	if store.OpenStore == nil {
		return cn.GitCommit(user, message, paths...)
	}
	var writes []storage.Write
	var files []string
	for _, p := range paths {
		err := filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			rel := storeRelA(cn, path)
			switch {
			case errors.Is(err, fs.ErrNotExist) && path == p:
				writes = append(writes, storage.Write{Rel: rel})
				return nil
			case err != nil:
				return err
			case path != cn.Cfg.Data && (strings.HasPrefix(d.Name(), ".") || strings.HasPrefix(d.Name(), store.DBName)):
				if d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			case d.IsDir():
				return nil
			}
			if strings.Contains("/"+rel, "/_assets/") {
				files = append(files, rel) // an upload: landed by hand, as Zonewiki's Writes take no upload
				return nil
			}
			b, err := os.ReadFile(path)
			writes = append(writes, storage.Write{Rel: rel, Text: storeTextA(string(b))})
			return err
		})
		if err != nil {
			return err
		}
	}
	storeMirrorA(t, cn, files...)
	if len(writes) == 0 {
		return nil
	}
	cn.PageStore()
	_, err := cn.Land(store.Landing{User: user, Message: message, Writes: writes})
	return err
}
