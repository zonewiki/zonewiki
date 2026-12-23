package shared

import (
	"fmt"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
)

// A move's question with the links it writes plain (MoveQuestion's
// plain): a sentence after the people's and the copies' names them, as
// written, "on it" for one page, "on them" for several, by the space
// they go to; its facts hold each, so its digest is another with a link
// more, and with none it says nothing of links.
func TestMoveAskPlainSaysTheLinks(t *testing.T) {
	cn := spacesWiki(t)
	ops := cn.PlaceOf(layouttest.Space("ops", "y"))
	opsSaid, _, _ := cn.SpaceWords(ops)
	opsTitle := opsSaid.String()
	dev, devOps := layouttest.Space("dev", "y"), layouttest.Space("ops", "y")
	one := map[string]string{dev: devOps}
	plain := map[string][]string{dev: {"[[plan]]", "[[roadmap|the roadmap]]"}}
	ask := moveAskedOf(t, cn, one, nil, plain)
	want := "Links on it to pages not everyone in " + opsTitle + " sees become plain text or lead to no page: [[plan]], [[roadmap|the roadmap]]."
	if ask == nil || !strings.HasSuffix(ask.Text(), want) {
		t.Fatalf("one page: %v, want it to end %q", ask, want)
	}
	for _, l := range plain[dev] {
		if fact := fmt.Sprintf("plain %q %q\n", dev, l); !strings.Contains(ask.Facts, fact) {
			t.Errorf("facts %q lack %q", ask.Facts, fact)
		}
	}
	none := moveAskedOf(t, cn, one, nil, nil) // nil where the test wiki's ops and dev see the same
	if none != nil && (strings.Contains(none.Text(), "plain text") || none.Digest() == ask.Digest()) {
		t.Errorf("no plain links: %v, digest %s beside %s", none, none.Digest(), ask.Digest())
	}
	more := map[string][]string{dev: {"[[plan]]", "[[roadmap|the roadmap]]", "[[late]]"}}
	if moveAskedOf(t, cn, one, nil, more).Digest() == ask.Digest() {
		t.Error("a link more: the same digest")
	}
	folder := map[string]string{layouttest.Space("dev", "f/a"): layouttest.Space("ops", "f/a"), layouttest.Space("dev", "f/b"): layouttest.Space("ops", "f/b")}
	both := map[string][]string{layouttest.Space("dev", "f/b"): {"[[b]]"}, layouttest.Space("dev", "f/a"): {"[[a]]", "[[b]]"}}
	if text := moveAskedOf(t, cn, folder, nil, both).Text(); !strings.HasSuffix(text, "Links on them to pages not everyone in "+opsTitle+" sees become plain text or lead to no page: [[a]], [[b]].") {
		t.Errorf("a folder: %q", text)
	}
}

// Many plain links: the first eight, each cut at 60 characters, then
// how many more; the facts hold every one whole.
func TestMoveAskPlainCutsALongList(t *testing.T) {
	cn := spacesWiki(t)
	dev := layouttest.Space("dev", "y")
	long := "[[" + strings.Repeat("é", 70) + "]]"
	links := []string{long}
	for i := 1; i < 11; i++ {
		links = append(links, fmt.Sprintf("[[p%d]]", i))
	}
	ask := moveAskedOf(t, cn, map[string]string{dev: layouttest.Space("ops", "y")}, nil, map[string][]string{dev: links})
	cut := "[[" + strings.Repeat("é", 58) + "…"
	if want := ": " + cut + ", [[p1]], [[p2]], [[p3]], [[p4]], [[p5]], [[p6]], [[p7]] and 3 more."; ask == nil || !strings.HasSuffix(ask.Text(), want) {
		t.Fatalf("eleven links: %v, want it to end %q", ask, want)
	}
	if !strings.Contains(ask.Facts, fmt.Sprintf("plain %q %q\n", dev, long)) || !strings.Contains(ask.Facts, "[[p10]]") {
		t.Errorf("the facts don't hold every link whole: %q", ask.Facts)
	}
}

// A move that stays with the same people but writes links plain still
// asks, of the links alone; one that writes none asks nothing.
func TestMoveAskPlainAsksWithinTheSamePeople(t *testing.T) {
	cn := spacesWiki(t)
	from, to := layouttest.Space("dev", "p"), layouttest.Space("dev", "q")
	if ask := moveAskedOf(t, cn, map[string]string{from: to}, nil, nil); ask != nil {
		t.Fatalf("no links: %v", ask)
	}
	ask := moveAskedOf(t, cn, map[string]string{from: to}, nil, map[string][]string{from: {"![[x]]"}})
	if ask == nil || !strings.HasPrefix(ask.Text(), "Links on it to pages not everyone in ") || !strings.HasSuffix(ask.Text(), " sees become plain text or lead to no page: ![[x]].") {
		t.Fatalf("plain links within the same people: %v", ask)
	}
}
