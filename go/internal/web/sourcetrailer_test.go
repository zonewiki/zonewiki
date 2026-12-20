package web

import (
	"net/http"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki/wikitest"
)

// The Source trailer of a hand commit in main's store, naming alice's
// journal page and dev's, is read per reader at Changes and at the page's
// History (CommitSaid, HideSourceNames): alice reads it as written; bob,
// a visitor and alice's connection given dev alone read no rel of either
// (the connection may name dev's page, which it reads, in another row),
// the part from outside kept where they see the row (bob); under OneStore
// it is shown as written, as before the stores.
func TestSourceTrailerHiddenPerReader(t *testing.T) {
	spacedWk, twinWk, _ := wikitest.DoorsTwins(t)
	spaced := spacedDoorsSideOf(t, spacedWk, place.SpaceStores)
	slug, named := wikitest.SourceTrailerCommit(t, spacedWk)
	for _, door := range []string{"/changes", "/history/" + slug} {
		for _, who := range []string{"alice", "bob", "", "conn"} {
			header := http.Header{}
			switch who {
			case "":
			case "conn":
				header.Set("Authorization", "Bearer "+spaced.bearer)
			default:
				header.Set("Cookie", gateSession(t, spacedWk, who).String())
			}
			body := gatesDo(t, spaced.h, "GET", "localhost", door, header, nil).Body.String()
			for _, rel := range named {
				if shown := strings.Contains(body, rel); shown != (who == "alice") && !(who == "conn" && rel == named[1]) {
					t.Errorf("%s at %s: %s shown %v: %.3000s", who, door, rel, shown, body)
				}
			}
			if (who == "alice" || who == "bob") && !strings.Contains(body, "from https://zone.example/") {
				t.Errorf("%s at %s: no Source: %.3000s", who, door, body)
			}
			if who == "bob" && (!strings.Contains(body, wikitest.SourceTrailerOutside) || !strings.Contains(body, "a private page")) {
				t.Errorf("bob at %s: the Source isn't kept where it names no place: %.3000s", door, body)
			}
		}
	}
	twin := spacedDoorsSideOf(t, twinWk, place.OneStore)
	slug, named = wikitest.SourceTrailerCommit(t, twinWk)
	for _, door := range []string{"/changes", "/history/" + slug} {
		body := gatesDo(t, twin.h, "GET", "localhost", door, http.Header{"Cookie": {gateSession(t, twinWk, "bob").String()}}, nil).Body.String()
		if want := "from https://zone.example/" + named[0] + " and " + named[1]; !strings.Contains(body, want) {
			t.Errorf("OneStore, bob at %s: no %q: %.3000s", door, want, body)
		}
	}
}
