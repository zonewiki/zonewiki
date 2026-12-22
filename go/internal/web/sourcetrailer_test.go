package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// The Source trailer of a hand commit in main's store, naming alice's
// journal page and dev's, is read per reader at Changes and at the page's
// History (CommitSaid, HideSourceNames): alice and bob, who read main
// whole, as written, as it was made by hand; a visitor and alice's
// connection given dev alone read no rel of either (the connection may name
// dev's page, which it reads, in another row); under OneStore it is shown
// as written, as before the stores.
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
				if shown := strings.Contains(body, rel); shown != (who == "alice" || who == "bob") && !(who == "conn" && rel == named[1]) {
					t.Errorf("%s at %s: %s shown %v: %.3000s", who, door, rel, shown, body)
				}
			}
			if (who == "alice" || who == "bob") && !strings.Contains(body, "from https://") {
				t.Errorf("%s at %s: no Source: %.3000s", who, door, body)
			}
		}
	}
	twin := spacedDoorsSideOf(t, twinWk, place.OneStore)
	slug, named = wikitest.SourceTrailerCommit(t, twinWk)
	for _, door := range []string{"/changes", "/history/" + slug} {
		body := gatesDo(t, twin.h, "GET", "localhost", door, http.Header{"Cookie": {gateSession(t, twinWk, "bob").String()}}, nil).Body.String()
		if want := "from " + wikitest.SourceTrailerOutside + " and https://zone.example/" + named[0] + " and " + named[1]; !strings.Contains(body, want) {
			t.Errorf("OneStore, bob at %s: no %q: %.3000s", door, want, body)
		}
	}
}

// The source of a commit Zonewiki wrote for alice before a landing took
// other stores' names out (store's otherStoresNamed), so made here with git
// as by her, naming her journal page and dev's, is partly hidden from bob, in main alone, at Changes and at
// the page's History: neither page, but what stands before them; alice reads it whole.
func TestSourceOfACommitZonewikiWroteIsPartlyHidden(t *testing.T) {
	wk, _, _ := wikitest.DoorsTwins(t)
	h := spacedDoorsSideOf(t, wk, place.SpaceStores).h
	aims := wikitest.DoorsAims(place.SpaceStores)
	journal, dev := aims["journal"].Rel, aims["dev"].Rel
	file := filepath.Join(wk.Store.Cfg.Data, "main", "for-alice.md")
	if err := os.WriteFile(file, []byte("# For alice\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	source := wikitest.SourceTrailerOutside + " and https://zone.example/" + journal + " and " + dev
	for _, args := range [][]string{{"add", "for-alice.md"}, {"commit", "-q", "--author", "alice <" + history.AuthorEmail("alice") + ">",
		"-m", "add for alice\n\nAssistant: Claude\nSource: " + source}} {
		if r := storetest.GitIn(t, wk.Store, "main", args...); r.Code != 0 {
			t.Fatalf("git %s: %s", args[0], r.Stderr)
		}
	}
	for _, door := range []string{"/changes", "/history/main/for-alice"} {
		for who, whole := range map[string]bool{"alice": true, "bob": false} {
			body := gatesDo(t, h, "GET", "localhost", door, http.Header{"Cookie": {gateSession(t, wk, who).String()}}, nil).Body.String()
			if !strings.Contains(body, wikitest.SourceTrailerOutside) {
				t.Errorf("%s at %s: not the source's open part: %.3000s", who, door, body)
			}
			if strings.Contains(body, source) != whole || !whole && (strings.Contains(body, journal) || strings.Contains(body, dev)) {
				t.Errorf("%s at %s: the source whole, want %v: %.3000s", who, door, whole, body)
			}
		}
	}
}
