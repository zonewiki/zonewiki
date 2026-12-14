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
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// The helpers of content's tests that run on either store: the git
// store's files on disk, or, under the tag sqlitestore, the SQLite store
// (store.OpenStore). Content can't import wikitest (it imports the wiki,
// which imports content), so these are its copies of wikitest's
// LandTexts, ByHand, OnDiskOnly and NotYetOnSQLite, and what its tests
// read back through the store.

// storeOnDiskOnly: the test skipped on a store other than git's, since
// what it looks at only a disk or git has (wikitest.OnDiskOnly).
func storeOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if store.OpenStore != nil {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// storeNotYet: the test skipped on a store other than git's, since
// Zonewiki doesn't yet do there what it checks (why: the gap, and who
// owes it; wikitest.NotYetOnSQLite).
func storeNotYet(t testing.TB, why string) {
	t.Helper()
	if store.OpenStore != nil {
		t.Skip("not yet on this store: " + why)
	}
}

// storeLand: texts (rel to text; a nil *string removes) landed as user's
// version with message through the wiki's store, whichever keeps it: a
// test's setup of pages as Zonewiki writes them (wikitest.LandTexts), in
// place of files written on disk and committed by path. Returns the
// version's id.
func storeLand[S string | *string](t testing.TB, cn *Content, user, message string, texts map[string]S) string {
	t.Helper()
	rels := make([]string, 0, len(texts))
	for rel := range texts {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		w := storage.Write{Rel: rel}
		switch v := any(texts[rel]).(type) {
		case string:
			w.Text = &v
		case *string:
			w.Text = v
		}
		writes = append(writes, w)
	}
	cn.PageStore() // opens the pages, which a Landing of Writes lands in
	id, err := cn.Land(store.Landing{User: user, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// storeText: the address of a copy of s, a text for storeLand.
func storeText(s string) *string { return &s }

// storeRel: path's path from the wiki's folder, as the store names it.
func storeRel(cn *Content, path string) string {
	rel, _ := filepath.Rel(cn.Cfg.Data, path)
	return filepath.ToSlash(rel)
}

// storeRead: the text at rel as the wiki's store holds it (a page's
// through its pages, a file's through its files); false where it can't
// be read.
func storeRead(cn *Content, rel string) (string, bool) {
	ctx := context.Background()
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		text, _, err := cn.PageStore().Read(ctx, slug)
		return text, err == nil
	}
	f, err := cn.FileStore().Open(ctx, rel)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return string(b), err == nil
}

// storePage: the file rel as the wiki's store has it ("" where it has
// none).
func storePage(cn *Content, rel string) string {
	text, _ := storeRead(cn, rel)
	return text
}

// storeFile: the text of the file at path (absolute) as the wiki's store
// has it ("" where it has none): fileText's on git.
func storeFile(t *testing.T, cn *Content, path string) string {
	t.Helper()
	if store.OpenStore == nil {
		return fileText(t, path)
	}
	return storePage(cn, storeRel(cn, path))
}

// storeHas: the wiki's store holds a file at path (absolute).
func storeHas(cn *Content, path string) bool {
	_, ok := storeRead(cn, storeRel(cn, path))
	return ok
}

// storeHead: the version the wiki's history holds last.
func storeHead(t testing.TB, cn *Content) string {
	t.Helper()
	v, err := cn.HistoryStore().Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return string(v)
}

// storeOneAfter: the wiki's history holds one version after head, as its
// last: its parent is head.
func storeOneAfter(t testing.TB, cn *Content, head string) bool {
	t.Helper()
	c, err := cn.HistoryStore().Change(context.Background(), storage.Version(storeHead(t, cn)))
	if err != nil {
		t.Fatal(err)
	}
	return len(c.Parents) == 1 && string(c.Parents[0]) == head
}

// storeHeadFiles: the rels the version v of the wiki's history changed
// ("": its last), sorted.
func storeHeadFiles(t testing.TB, cn *Content, v string) []string {
	t.Helper()
	if v == "" {
		v = storeHead(t, cn)
	}
	c, err := cn.HistoryStore().Change(context.Background(), storage.Version(v))
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, f := range c.Files {
		rels = append(rels, f.Rel)
	}
	slices.Sort(rels)
	return rels
}

// storeRoot: the first version of the wiki's history, followed back from
// its last.
func storeRoot(t testing.TB, cn *Content) string {
	t.Helper()
	return storeBack(t, cn, -1)
}

// storeBack: the version back versions before the wiki's last, following
// first parents (back < 0: the first version); the test fails where the
// history holds fewer.
func storeBack(t testing.TB, cn *Content, back int) string {
	t.Helper()
	v := storage.Version(storeHead(t, cn))
	for n := 0; n != back; n++ {
		c, err := cn.HistoryStore().Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Parents) == 0 {
			if back < 0 {
				break
			}
			t.Fatalf("no version %d back from the last: %s has no parent", back, v)
		}
		v = c.Parents[0]
	}
	return string(v)
}

// storeShort: a version's id cut to n, as a short sha is; an id shorter
// than n (a store that counts its versions) whole.
func storeShort(v string, n int) string { return v[:min(n, len(v))] }

// storeLandByHand: writes landed in the SQLite store's database through a
// handle of its own, no hook told (wikitest.ByHand's way), as user's
// version with message ("": "By hand"; any name, an upload too, a move by
// From); the version's id ("" for no writes).
func storeLandByHand(t testing.TB, cn *Content, user, message string, writes []storage.Write) string {
	t.Helper()
	return storeLandByHandAs(t, cn, user, "", message, writes)
}

// storeLandByHandAs: storeLandByHand with the author's address email, as
// a hand committing as "user <email>" gives it.
func storeLandByHandAs(t testing.TB, cn *Content, user, email, message string, writes []storage.Write) string {
	t.Helper()
	all := func(string) bool { return true }
	s, err := store.OpenStore.Open(filepath.Join(cn.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if len(writes) == 0 {
		return ""
	}
	if message == "" {
		message = "By hand"
	}
	l, err := s.Land(context.Background(), storage.Landing{User: user, Email: email, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return string(l.Version)
}

// storeByHand: text put at rel (nil: removed) as a hand does it, outside
// Zonewiki: the file written in (or removed from) the wiki's folder on
// git, or landed in the SQLite store's database by hand.
func storeByHand(t testing.TB, cn *Content, rel string, text *string) {
	t.Helper()
	if store.OpenStore != nil {
		storeLandByHand(t, cn, "", "", []storage.Write{{Rel: rel, Text: text}})
		return
	}
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
	if text == nil {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(*text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// storeByHandAt: text put at path (absolute) as a hand does it.
func storeByHandAt(t testing.TB, cn *Content, path, text string) {
	t.Helper()
	storeByHand(t, cn, storeRel(cn, path), &text)
}

// storeTasksByHand: tasks put in the task file at path (absolute) as a
// hand does it.
func storeTasksByHand(t testing.TB, cn *Content, path string, tasks ...*access.Task) {
	t.Helper()
	text, err := taskmodel.Encode(tasks)
	if err != nil {
		t.Fatal(err)
	}
	storeByHandAt(t, cn, path, text)
}

// storeMirror: the files at rels (paths from the wiki's folder) as the
// test wrote them on disk, taken into the wiki's store as a hand does it:
// nothing more on git, which reads the disk; on the SQLite store each
// landed by hand, the file there now or gone. A hidden one (.zone, .git)
// stays on disk alone.
func storeMirror(t testing.TB, cn *Content, rels ...string) {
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
			w.Text = storeText(string(b))
		} else if !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		writes = append(writes, w)
	}
	storeLandByHand(t, cn, "", "", writes)
}

// storeCommit: GitCommit of the files at paths (absolute; a folder: every
// file in it but hidden ones and the store's database) as the test wrote
// them on disk: on git that commit; on the SQLite store, which can't land
// files written on disk, their texts landed through it as user's version
// with message (storeLand's way), one whose file is gone removed; the
// files that aren't pages by hand (storeMirror).
func storeCommit(t testing.TB, cn *Content, user, message string, paths ...string) error {
	if store.OpenStore == nil {
		return cn.GitCommit(user, message, paths...)
	}
	var writes []storage.Write
	var files []string
	for _, p := range paths {
		err := filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
			rel := storeRel(cn, path)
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
			writes = append(writes, storage.Write{Rel: rel, Text: storeText(string(b))})
			return err
		})
		if err != nil {
			return err
		}
	}
	storeMirror(t, cn, files...)
	if len(writes) == 0 {
		return nil
	}
	cn.PageStore()
	_, err := cn.Land(store.Landing{User: user, Message: message, Writes: writes})
	return err
}
