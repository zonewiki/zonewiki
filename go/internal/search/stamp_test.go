package search_test

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/content"
	"zonewiki/internal/search"
)

// searchStampHandEdit: the page slug's file written by hand as text, of
// the same size, its modification time put back as it was (an editor or
// a copy that keeps times): only the file's change time and inode say so.
func searchStampHandEdit(t *testing.T, wk *searchWiki, slug, text string) {
	t.Helper()
	path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug)+".md")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(text)) != st.Size() {
		t.Fatalf("not the same size: %d, %d", len(text), st.Size())
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(tmp, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
}

// A page edited by hand with its size and modification time kept is
// searched as it is now: the search's docs are keyed by the page's stamp,
// not its time.
func TestSearchSeesAHandEditThatKeepsTheTime(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{"a": "# A\n\nalpha one\n"})
	if hits := wk.SearchIndex(&content.Req{}).Search("alpha", 5); len(hits) != 1 {
		t.Fatalf("before: %d hits", len(hits))
	}
	searchStampHandEdit(t, wk, "a", "# A\n\nomega one\n")
	if hits := wk.SearchIndex(&content.Req{}).Search("omega", 5); len(hits) != 1 {
		t.Errorf("the page's docs: %d hits for omega", len(hits))
	}
	if hits := wk.ChunkIndex(&content.Req{}).Search("omega", 5); len(hits) != 1 {
		t.Errorf("the sections: %d hits for omega", len(hits))
	}
}

// The semantic index embeds a page edited by hand with its size and
// modification time kept anew: its pages are keyed by stamp.
func TestSemanticSeesAHandEditThatKeepsTheTime(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{"n": "# N\n\nbed early\n"})
	x := searchSemanticIndex(t, wk)
	x.Sync()
	searchStampHandEdit(t, wk, "n", "# N\n\nrent cash\n")
	if !x.Sync() {
		t.Error("the hand edit wasn't synced")
	}
}

// A doc's meta from before stamps (MetaVersion 1) is read as none, so a
// start reads the page and writes its index file anew.
func TestSearchReadsNoMetaFromBeforeStamps(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{"a": "# A\n\nalpha one\n"})
	docs := searchDocsOf(wk.SearchIndex(&content.Req{}))
	meta := search.DocMeta(docs[0])
	if _, ok := wk.DocFromMeta(meta, docs[0].Key); !ok {
		t.Fatal("this version's meta is refused")
	}
	meta[0] = 1
	if _, ok := wk.DocFromMeta(meta, docs[0].Key); ok {
		t.Error("a meta from before stamps is taken")
	}
}
