package shared

import (
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
)

// moveAskCopiesFiles: the copies of a move into to, each copy's file name
// in to's uploads to the source's in dev's.
func moveAskCopiesFiles(to string, names map[string]string) map[string]string {
	files := map[string]string{}
	for copy, src := range names {
		files[layouttest.Uploads(to, copy)] = layouttest.Uploads(layouttest.Space("dev"), src)
	}
	return files
}

// A move's question with the files it copies (MoveQuestion's copied): a
// sentence for each space they go to, by its title, after the people's;
// "it shows" for one page, "they show" for several; each name quoted, A–Z
// by the copy's, a renamed copy with both. Its digest is another with a
// file more, and with none it names no file.
func TestMoveAskCopiesSaysEachSpacesFiles(t *testing.T) {
	cn := spacesWiki(t)
	ops, main := cn.PlaceOf(layouttest.Space("ops", "y")), cn.PlaceOf("main/y")
	opsSaid, _, _ := cn.SpaceWords(ops)
	opsTitle := opsSaid.String()
	mainSaid, _, _ := cn.SpaceWords(main)
	mainTitle := mainSaid.String()
	one := map[string]string{layouttest.Space("dev", "y"): layouttest.Space("ops", "y")}
	toOps := map[place.Place]map[string]string{ops: moveAskCopiesFiles(layouttest.Space("ops"),
		map[string]string{"a.png": "a.png", "b-2.png": "b.png", "b c, d.png": "b c, d.png"})}
	ask := moveAskedOf(t, cn, one, toOps, nil)
	want := " The files it shows are copied to " + opsTitle + ": “a.png”, “b c, d.png”, “b.png” as “b-2.png”."
	if ask == nil || !strings.HasSuffix(ask.Text(), want) {
		t.Fatalf("one page: %v, want it to end %q", ask, want)
	}
	if none := moveAskedOf(t, cn, one, nil, nil); none == nil || strings.Contains(none.Text(), "copied") || none.Digest() == ask.Digest() {
		t.Errorf("no copies: %v, digest %s beside %s", none, none.Digest(), ask.Digest())
	}
	more := moveAskCopiesFiles(layouttest.Space("ops"), map[string]string{"a.png": "a.png", "b-2.png": "b.png", "b c, d.png": "b c, d.png", "late.png": "late.png"})
	if moveAskedOf(t, cn, one, map[place.Place]map[string]string{ops: more}, nil).Digest() == ask.Digest() {
		t.Error("a file more: the same digest")
	}
	folder := map[string]string{layouttest.Space("dev", "f/a"): layouttest.Space("ops", "f/a"), layouttest.Space("dev", "f/b"): layouttest.Space("ops", "f/b"),
		layouttest.Space("dev", "z"): "main/z"}
	both := map[place.Place]map[string]string{
		ops:  moveAskCopiesFiles(layouttest.Space("ops"), map[string]string{"a.png": "a.png"}),
		main: {"_assets/a.png": layouttest.Uploads(layouttest.Space("dev"), "a.png")},
	}
	text := moveAskedOf(t, cn, folder, both, nil).Text()
	for _, w := range []string{" The files they show are copied to " + opsTitle + ": “a.png”.", " The files it shows are copied to " + mainTitle + ": “a.png”."} {
		if strings.Count(text, w) != 1 {
			t.Errorf("two spaces: %q, want %q once", text, w)
		}
	}
}
