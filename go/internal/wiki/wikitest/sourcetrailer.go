// A commit made by hand whose Source trailer names other spaces' pages
// (SourceTrailerCommit), for the doors' tests of the Source per reader.

package wikitest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki"
)

// SourceTrailerOutside: the part of SourceTrailerCommit's Source that
// names no place of the wiki, shown to every reader of the commit: it
// stands first, as a name hidden takes the rest of its line.
const SourceTrailerOutside = "https://en.wikipedia.org/wiki/Quill"

// SourceTrailerCommit: a commit made by hand in the main space's store of
// wk (a DoorsTwins wiki) by an author no user is (without one it would be
// Zonewiki's, as the repository's config says), adding the page by-hand, written by an
// assistant (its Assistant trailer) whose Source trailer names
// SourceTrailerOutside, then alice's journal page and dev's (DoorsAims, in
// a URL of the wiki and alone); its page's slug, and the two rels it names.
func SourceTrailerCommit(t *testing.T, wk *wiki.Wiki) (slug string, named []string) {
	t.Helper()
	l := wk.Store.Layout()
	aims := DoorsAims(l)
	journal, dev := aims["journal"].Rel, aims["dev"].Rel
	dir := wk.Store.Cfg.Data
	if l == place.SpaceStores {
		dir = filepath.Join(dir, place.MainSpaceName)
	}
	slug = strings.TrimPrefix(l.MainFolder()+"/by-hand", "/")
	if err := os.WriteFile(filepath.Join(dir, "by-hand.md"), []byte("# By hand\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	msg := "add by hand\n\nAssistant: Claude\nSource: " + SourceTrailerOutside + " and https://zone.example/" + journal + " and " + dev
	for _, args := range [][]string{{"add", "by-hand.md"}, {"commit", "--author", "Rosa Hand <rosa@example.com>", "-m", msg}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", args[0], err, out)
		}
	}
	return slug, []string{journal, dev}
}
