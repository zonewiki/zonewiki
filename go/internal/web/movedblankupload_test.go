package web

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// A page moved from dev to ops, a link of its with a blank in the file's
// name: carol, in ops alone, never gets the file of dev the name's first
// word names; the one the page showed she gets, and one no link shows
// stays behind, the text as written.
func TestAMovedPageNeverTakesTheFileAFirstWordNames(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]struct {
		text  string
		taken bool // My Deck.pdf
	}{
		`<img srcset="_assets/My Deck.pdf 1x">`:                {`<img srcset="_assets/My Deck.pdf 1x">`, false},
		`[d]: /uploads/dev/My "x" Deck.pdf`:                    {`[d]: /uploads/dev/My "x" Deck.pdf`, false},
		"see https://wiki.example.org/uploads/dev/My Deck.pdf": {"see https://wiki.example.org/uploads/ops/My%20Deck.pdf", true},
		"see /uploads/dev/My Deck.pdf":                         {"see /uploads/ops/My%20Deck.pdf", true},
		`<img src="/uploads/dev/My Deck.pdf">`:                 {`<img src="/uploads/ops/My%20Deck.pdf">`, true},
		`<img src="/spaces/dev/_assets/My Deck.pdf">`:          {`<img src="/spaces/ops/_assets/My%20Deck.pdf">`, true},
		"[d](/uploads/dev/My Deck.pdf)":                        {"[d](/uploads/dev/My Deck.pdf)", false},
		"[d](< /uploads/dev/My Deck.pdf>)":                     {"[d](< /uploads/dev/My Deck.pdf>)", false},
		"[d](</uploads/dev/My Deck.pdf)":                       {"[d](</uploads/dev/My Deck.pdf)", false},
	} {
		wk := wikitest.New(t, map[string]string{"dev/c": text + "\n", "ops/o": "# O\n"})
		d := &linksDoors{t: t, l: place.SpaceStores, wk: wk}
		wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "carol:ops")
		wk.Store.Settings().BaseURL = "https://wiki.example.org"
		d.h = web(wk).NewHandler()
		storetest.GitOn(t, wk.Store)
		for _, n := range []string{"My", "My Deck.pdf"} {
			if code, body := uploadHrefsPost(t, wk, "alice", n, "page", "dev/c"); code != http.StatusOK {
				t.Fatalf("upload %s: %d %s", n, code, body)
			}
		}
		form := url.Values{"new_name": {"ops/c"}}
		w := d.do("alice", "POST", "/rename/dev/c", form)
		if m := movedBlankConfirmRE.FindStringSubmatch(d.do("alice", "GET", w.Header().Get("Location"), nil).Body.String()); m != nil {
			form.Set("confirmed", strings.ReplaceAll(m[1], "&#43;", "+"))
			d.do("alice", "POST", "/rename/dev/c", form)
		}
		if c := d.do("carol", "GET", "/page/ops/c", nil).Code; c != http.StatusOK {
			t.Errorf("%s: the page didn't move: %d", text, c)
			continue
		}
		if c := d.do("carol", "GET", "/uploads/ops/My", nil).Code; c != http.StatusNotFound {
			t.Errorf("%s: carol gets the file its first word names: %d", text, c)
		}
		if c := d.do("carol", "GET", "/uploads/ops/My%20Deck.pdf", nil).Code; (c == http.StatusOK) != want.taken {
			t.Errorf("%s: carol asks the file shown: %d, taken along: %v", text, c, want.taken)
		}
		if got, err := wk.Shared.ReadPage(context.Background(), "ops/c"); err != nil || got != want.text+"\n" {
			t.Errorf("%s: moved as %q (%v), want %q", text, got, err, want.text)
		}
	}
}

var movedBlankConfirmRE = regexp.MustCompile(`name="confirmed" value="([^"]*)"`)
