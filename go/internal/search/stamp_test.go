package search_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
)

// searchStampHandEdit: the page slug's file written by hand as text, of
// the same size, its modification time put back as it was (an editor or
// a copy that keeps times): only the file's change time and inode say so.
// inPlace writes into the file itself, so that only its change time moves
// (the git store's stamp: change time, size and inode); otherwise a new
// file is renamed over it, a new inode.
func searchStampHandEdit(t *testing.T, wk *searchWiki, slug, text string, inPlace bool) {
	t.Helper()
	path := filepath.Join(wk.Cfg.Data, filepath.FromSlash(slug)+".md")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(text)) != st.Size() {
		t.Fatalf("not the same size: %d, %d", len(text), st.Size())
	}
	target := path + ".tmp"
	if inPlace {
		// A change time is taken from a clock that may tick only every few
		// milliseconds: past one tick, the write's is the file's new one.
		time.Sleep(20 * time.Millisecond)
		target = path
	}
	if err := os.WriteFile(target, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(target, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	if !inPlace {
		if err := os.Rename(target, path); err != nil {
			t.Fatal(err)
		}
	}
	if now, err := os.Stat(path); err != nil || !now.ModTime().Equal(st.ModTime()) || now.Size() != st.Size() || os.SameFile(now, st) != inPlace {
		t.Fatalf("not the hand edit asked for (in place %v): %v", inPlace, err)
	}
}

// searchStampEdits: the hand edits searchStampHandEdit makes, by name.
var searchStampEdits = map[string]bool{"renamed": false, "in place": true}

// A page edited by hand with its size and modification time kept is
// searched as it is now, whether a new file was renamed over it or it was
// written in place: the search's docs are keyed by the page's stamp, not
// its time.
func TestSearchSeesAHandEditThatKeepsTheTime(t *testing.T) {
	searchOnDiskOnly(t, "a hand edit that keeps a file's size and modification time, which only a file on disk has")
	t.Parallel()
	for name, inPlace := range searchStampEdits {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := testSearch(t, map[string]string{"main/a": "# A\n\nalpha one\n"})
			if hits := wk.SearchIndex(&shared.Req{}).Search("alpha", 5); len(hits) != 1 {
				t.Fatalf("before: %d hits", len(hits))
			}
			searchStampHandEdit(t, wk, "main/a", "# A\n\nomega one\n", inPlace)
			if hits := wk.SearchIndex(&shared.Req{}).Search("omega", 5); len(hits) != 1 {
				t.Errorf("the page's docs: %d hits for omega", len(hits))
			}
			if hits := wk.ChunkIndex(&shared.Req{}).Search("omega", 5); len(hits) != 1 {
				t.Errorf("the sections: %d hits for omega", len(hits))
			}
		})
	}
}

// The semantic index embeds a page edited by hand with its size and
// modification time kept anew, renamed over or written in place: its
// pages are keyed by stamp. The page is found by its new meaning, no
// longer by its old one.
func TestSemanticSeesAHandEditThatKeepsTheTime(t *testing.T) {
	searchOnDiskOnly(t, "a hand edit that keeps a file's size and modification time, which only a file on disk has")
	t.Parallel()
	for name, inPlace := range searchStampEdits {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := testSearch(t, map[string]string{"main/n": "# N\n\nbed early\n"})
			x := searchSemanticIndex(t, wk)
			x.Sync()
			all := func(string, bool) bool { return true }
			if hits := x.SearchWhere("sleep", all, 5); len(hits) != 1 {
				t.Fatalf("before: %d hits for sleep", len(hits))
			}
			searchStampHandEdit(t, wk, "main/n", "# N\n\nrent cash\n", inPlace)
			if !x.Sync() {
				t.Error("the hand edit wasn't synced")
			}
			if hits := x.SearchWhere("money", all, 5); len(hits) != 1 {
				t.Errorf("the page's new vectors: %d hits for money", len(hits))
			}
			if hits := x.SearchWhere("sleep", all, 5); len(hits) != 0 {
				t.Errorf("the page's old vectors: %d hits for sleep", len(hits))
			}
		})
	}
}

// A doc's meta from before stamps (MetaVersion 1) is read as none, so a
// start reads the page and writes its index file anew.
func TestSearchReadsNoMetaFromBeforeStamps(t *testing.T) {
	t.Parallel()
	wk := testSearch(t, map[string]string{"main/a": "# A\n\nalpha one\n"})
	docs := searchDocsOf(wk.SearchIndex(&shared.Req{}))
	meta := search.DocMeta(docs[0])
	if _, ok := wk.DocFromMeta(meta, docs[0].Key); !ok {
		t.Fatal("this version's meta is refused")
	}
	meta[0] = 1
	if _, ok := wk.DocFromMeta(meta, docs[0].Key); ok {
		t.Error("a meta from before stamps is taken")
	}
}
