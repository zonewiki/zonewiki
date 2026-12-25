package accesstest

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// What a test reads back: a file's text as the wiki's store has it, the
// versions of the main space's history, the bytes the wiki holds.

// Rel: path's path from the wiki's folder, as the store names it.
func Rel(ac *access.Access, path string) string {
	rel, _ := filepath.Rel(ac.Cfg.Data, path)
	return filepath.ToSlash(rel)
}

// Read: the text at rel as the wiki's store holds it (a page's through its
// pages, a file's through its files); false where it can't be read.
func Read(ac *access.Access, rel string) (string, bool) {
	ctx := context.Background()
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		text, _, err := ac.PageStore().Read(ctx, slug)
		return text, err == nil
	}
	f, err := ac.FileStore().Open(ctx, rel)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return string(b), err == nil
}

// Text: the file rel as the wiki's store has it ("" where it has none).
func Text(ac *access.Access, rel string) string {
	text, _ := Read(ac, rel)
	return text
}

// File: the text of the file at path (absolute) as the wiki's store has it
// ("" where it has none): plaintest.FileText's on git.
func File(t *testing.T, ac *access.Access, path string) string {
	t.Helper()
	if !storetest.KeptWhole() {
		return plaintest.FileText(t, path)
	}
	return Text(ac, Rel(ac, path))
}

// Has: the wiki's store holds a file at path (absolute).
func Has(ac *access.Access, path string) bool {
	_, ok := Read(ac, Rel(ac, path))
	return ok
}

// DataFile: the text at rel, on git the file on disk; false where it can't
// be read.
func DataFile(t testing.TB, ac *access.Access, rel string) (string, bool) {
	t.Helper()
	if storetest.KeptWhole() {
		return Read(ac, rel) // a page through its pages, a file through its files
	}
	b, err := os.ReadFile(filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel)))
	return string(b), err == nil
}

// PageOrFile: the text of rel, "" when it isn't there: a page as the store
// has it, any other file as it is on disk, on every store.
func PageOrFile(ac *access.Access, rel string) string {
	if storetest.KeptWhole() && strings.HasSuffix(rel, ".md") {
		text, _, _ := ac.PageStore().Read(context.Background(), strings.TrimSuffix(rel, ".md"))
		return text
	}
	b, _ := os.ReadFile(filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel)))
	return string(b)
}

// PageText: the page slug's text as the wiki's store holds it
// (pagefiles.ReadText of its file on git); an error where it can't be read.
func PageText(ac *access.Access, slug string) (string, error) {
	if !storetest.KeptWhole() {
		return pagefiles.ReadText(ac.SafePath(slug))
	}
	text, _, err := ac.PageStore().Read(context.Background(), slug)
	return text, err
}

// PageIfThere: the page slug's text in the store, "" where it isn't there;
// one that can't be read fails the test.
func PageIfThere(t testing.TB, ac *access.Access, slug string) string {
	t.Helper()
	text, _, err := ac.PageStore().Read(context.Background(), slug)
	if err != nil && !errors.Is(err, storage.ErrNotExist) {
		t.Fatal(err)
	}
	return text
}

// MainHistory: the history of the store that keeps the main space: main's
// where the wiki is kept in a repository per space, else that of the one
// store "" of a wiki kept whole; its rels the wiki's.
func MainHistory(t testing.TB, ac *access.Access) storage.History {
	t.Helper()
	key := storage.StoreKey("")
	if slices.Contains(ac.HistoryKeys(), place.MainSpaceName) {
		key = place.MainSpaceName
	}
	h, err := ac.HistoryIn(key)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// Head: the version MainHistory holds last.
func Head(t testing.TB, ac *access.Access) string {
	t.Helper()
	v, err := MainHistory(t, ac).Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return string(v)
}

// HeadSHA: the commit the main space's repository is at
// (storetest.HeadSHA); another space's is storetest.HeadSHA's with its key.
func HeadSHA(t testing.TB, ac *access.Access) string {
	t.Helper()
	return storetest.HeadSHA(t, ac.Store, place.MainSpaceName)
}

// Change: the version v of MainHistory.
func Change(t testing.TB, ac *access.Access, v string) storage.Change {
	t.Helper()
	c, err := MainHistory(t, ac).Change(context.Background(), storage.Version(v))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// ChangedFiles: the rels the version v changed, in the history's order.
func ChangedFiles(t testing.TB, ac *access.Access, v string) []string {
	t.Helper()
	var rels []string
	for _, f := range Change(t, ac, v).Files {
		rels = append(rels, f.Rel)
	}
	return rels
}

// HeadFiles: the rels the version v changed ("": the last one), sorted.
func HeadFiles(t testing.TB, ac *access.Access, v string) []string {
	t.Helper()
	if v == "" {
		v = Head(t, ac)
	}
	rels := ChangedFiles(t, ac, v)
	slices.Sort(rels)
	return rels
}

// Back: the version back versions before the last, following first parents
// (back < 0: the first version); the test fails where the history holds
// fewer.
func Back(t testing.TB, ac *access.Access, back int) string {
	t.Helper()
	v := Head(t, ac)
	for n := 0; n != back; n++ {
		c := Change(t, ac, v)
		if len(c.Parents) == 0 {
			if back < 0 {
				break
			}
			t.Fatalf("no version %d back from the last: %s has no parent", back, v)
		}
		v = string(c.Parents[0])
	}
	return v
}

// VersionsSaying: MainHistory's versions whose message starts with prefix,
// the last first, each with the files it changed.
func VersionsSaying(t testing.TB, ac *access.Access, prefix string) []storage.Change {
	t.Helper()
	var out []storage.Change
	err := MainHistory(t, ac).Log(context.Background(), storage.LogAsk{In: storage.Whole(), Files: true}, func(c storage.Change) bool {
		if strings.HasPrefix(c.Message, prefix) {
			out = append(out, c)
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// UsedBytes: what the wiki holds, the test failed where its size can't be
// told.
func UsedBytes(t testing.TB, ac *access.Access, fresh bool) int64 {
	t.Helper()
	n, err := ac.UsedBytes(fresh)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// ForgetUsage: the next UsedBytes walks the wiki, and so does the first one
// after the test (the figure is the process's, not a test's).
func ForgetUsage(t testing.TB, ac *access.Access) {
	ac.ForgetUsage()
	t.Cleanup(ac.ForgetUsage)
}
