package pages

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// grepStoresWiki: a git wiki in a store per space (main, alice's home, bob's
// home, each its store and folder) with users alice and bob, its pages
// these rels and texts written on disk.
func grepStoresWiki(t *testing.T, files map[string]string) *Pages {
	t.Helper()
	cn := testPages(t, nil)
	keys := []storage.StoreKey{"main", "~/alice/home", "~/bob/home"}
	for _, k := range keys {
		if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, filepath.FromSlash(string(k))), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for rel, text := range files {
		p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cn.SplitStores(keys)
	accesstest.Users(t, cn.Access, "alice", "bob")
	cn.Cfg.Caps.History = true
	return cn
}

// On a wiki kept in a store per space the grep is each store's git grep
// (look-ahead, which Go's RE2 refuses, matches), told what the asker
// sees: another user's private page is never a hit, nor read (a pattern
// that gives up on a line holding a word, PCRE's match limit, fails only
// where that word's line is read).
func TestGrepOverStoresIsGitsOverWhatTheAskerSees(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("the SQLite store keeps a wiki whole, in one store")
	}
	t.Parallel()
	cn := grepStoresWiki(t, map[string]string{
		"main/a.md":                "# A\nneedle!\n",
		"~/alice/home/mine.md":     "needle! hers\n",
		"~/bob/home/secret.md":     "needle! his\n",
		"main/notes/hay.md":        "needle?\n",
		"~/bob/home/deep/other.md": "needle!\n",
		"~/bob/home/diary.md":      "quokkaflute" + grepStoresLong,
		"main/shared.md":           "zebracorn" + grepStoresLong,
	})
	if cn.GrepsWithGo() {
		t.Fatal("a git wiki in a store per space greps with Go")
	}
	hits, err := cn.GrepPages(t.Context(), access.AsUser("alice"), "needle(?=!)", false)
	if got := fmt.Sprint(hits); err != nil || got != "[{main/a 2 needle!} {~/alice/home/mine 1 needle! hers}]" {
		t.Errorf("alice's grep: %s, %v", got, err)
	}
	if _, err := cn.GrepPages(t.Context(), access.AsUser("alice"), grepStoresGivesUp("zebracorn"), false); err == nil {
		t.Error("the pattern doesn't give up where it reads the word")
	}
	if hits, err := cn.GrepPages(t.Context(), access.AsUser("alice"), grepStoresGivesUp("quokkaflute"), false); err != nil || hits != nil {
		t.Errorf("alice's grep read bob's diary: %v, %v", hits, err)
	}
	hits, err = cn.GrepPages(t.Context(), access.AsUser("bob"), "NEEDLE(?=! H)", true)
	if got := fmt.Sprint(hits); err != nil || got != "[{~/bob/home/secret 1 needle! his}]" {
		t.Errorf("bob's grep: %s, %v", got, err)
	}
}

// grepStoresLong: the rest of a line long enough for grepStoresGivesUp
// to give up on.
const grepStoresLong = " and some more words, so that the line is long enough to give up on\n"

// grepStoresGivesUp: a PCRE pattern that gives up on a line holding word
// (its characters taken two ways each, past PCRE's match limit) and
// matches no other line (tests/test_privacy.py's gives_up_on).
func grepStoresGivesUp(word string) string {
	return "^(?=.*" + word + ")(?:.|.)*(*FAIL)"
}
