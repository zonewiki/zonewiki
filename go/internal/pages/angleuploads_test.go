package pages

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
)

// A link in angle brackets names its file whole, spaces and all, in every
// form an upload's address has (its _assets/ and /uploads/…, with the
// wiki's own address before it or not), never the file its first word
// names; another site's, and a path below no upload, is none.
func TestAnAngleBracketsUploadLinkIsReadWhole(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][]string{
		"[d](</_assets/My Deck.pdf>)":                                     {"|My Deck.pdf|"},
		"[d](</spaces/dev/_assets/My Deck.pdf>)":                          {"spaces/dev|My Deck.pdf|"},
		"[d](</uploads/dev/My Deck.pdf>)":                                 {"spaces/dev|My Deck.pdf|"},
		"[d](</uploads/main/My Deck.pdf>)":                                {"|My Deck.pdf|"},
		"[d]: </uploads/~alice/journal/My Deck.pdf> \"T\"":                {"spaces/~alice/journal|My Deck.pdf|"},
		"[d](<https://wiki.example.org/uploads/dev/My (1) Deck.pdf#p=2>)": {"spaces/dev|My (1) Deck.pdf|#p=2"},
		"[d](<https://other.example.org/uploads/dev/My Deck.pdf>)":        nil,
		"[d](</uploads/dev/sub dir/My Deck.pdf>)":                         nil,
		"[d](</_assets/sub dir/My Deck.pdf>)":                             nil,
		"[a](</uploads/dev/a b.pdf>) [c](/uploads/dev/c.pdf)":             {"spaces/dev|a b.pdf|", "spaces/dev|c.pdf|"},
	} {
		var got []string
		for _, r := range uploadRefs(text, "wiki.example.org", uploadsThere{exists: nil}) {
			got = append(got, r.Folder+"|"+r.File+"|"+r.Keep)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

// An address names the file the page's link names, whole, or none: never
// the one its first word names, whatever form it is written in; a real
// link after one that is none is read.
func TestAnUploadAddressWithABlankIsReadWholeOrNotAtAll(t *testing.T) {
	t.Parallel()
	deck := []string{"spaces/dev|My Deck.pdf|"}
	a := []string{"spaces/dev|a.png|"}
	for text, want := range map[string][]string{
		// a quoted attribute's value, whole
		`<img src="/uploads/dev/My Deck.pdf">`:                           deck,
		`<img src="/spaces/dev/_assets/My Deck.pdf">`:                    deck,
		`<a href='/uploads/dev/My Deck.pdf'>d</a>`:                       deck,
		`<a href=" /uploads/dev/My Deck.pdf ">d</a>`:                     deck,
		`<video poster="/uploads/dev/My Deck.pdf#t=1"></video>`:          {"spaces/dev|My Deck.pdf|#t=1"},
		`<img data-src="/uploads/dev/My Deck.pdf">`:                      deck,
		`<p style="background:url('/uploads/dev/My Deck.pdf')">`:         deck,
		`<a href="/uploads/dev/My&#32;Deck.pdf?a=1&amp;b=2">`:            {"spaces/dev|My Deck.pdf|?a=1&amp;b=2"},
		`<a href="/uploads/dev/a.png?a=1&amp;b=2">`:                      {"spaces/dev|a.png|?a=1&amp;b=2"},
		`<a href="/uploads/dev/sub dir/a.png">d</a>`:                     nil,
		`<img src=/uploads/dev/My Deck.pdf>`:                             {"spaces/dev|My|"}, // what a browser reads
		`<img src="/uploads/dev/My Deck.pdf`:                             nil,
		`<img srcset="/uploads/dev/My Deck.pdf 1x">`:                     nil,
		`<img srcset="/uploads/dev/My Deck.pdf, /uploads/dev/a.png 2x">`: a,
		`<img srcset="/uploads/dev/a,b.png 1x">`:                         {"spaces/dev|a,b.png|"},
		// a bare address with a blank: no link
		"[d](/uploads/dev/My Deck.pdf)":                         nil,
		"[d](/uploads/dev/My Deck.pdf \"T\")":                   nil,
		"[d](https://wiki.example.org/uploads/dev/My Deck.pdf)": nil,
		"[d]( /uploads/dev/My Deck.pdf)":                        nil,
		"[d](\n/uploads/dev/My Deck.pdf)":                       nil,
		"[d](/_assets/My Deck)":                                 nil,
		"[d](/uploads/dev/My Deck.pdf) [f](/uploads/dev/a.png)": a,
		"[d]\n\n[d]: /uploads/dev/My Deck.pdf":                  nil,
		"[d](/uploads/dev/x(1).png)":                            {"spaces/dev|x(1).png|"},
		"[d](/_assets/My Deck.pdf)":                             {"|My Deck.pdf|"}, // the render links it
		// "<" with a blank after it, or not closed
		"[d](< /uploads/dev/My Deck.pdf>)":                                  nil,
		"[d](< /spaces/dev/_assets/My Deck.pdf>)":                           nil,
		"[d](< /uploads/dev/My Deck.pdf)":                                   nil,
		"[d](</uploads/dev/My Deck.pdf)":                                    nil,
		"[d](</_assets/My Deck.pdf)":                                        nil,
		"[d](</uploads/dev/b.png?x) [f](/uploads/dev/a.png) ->":             a,
		"[d](</spaces/dev/_assets/b.png?x) [f](/uploads/dev/a.png) ->":      a,
		"[d](</spaces/dev/_assets/b.png) [f](/spaces/dev/_assets/a.png) ->": a,
		// a title, in each quoting
		`[d](/uploads/dev/a.png "Some Title")`:        a,
		`[d](/uploads/dev/a.png 'Some Title')`:        a,
		`[d](/uploads/dev/a.png (Some Title))`:        a,
		`[d](/spaces/dev/_assets/a.png 'Some Title')`: a,
		"[d](/uploads/dev/a.png\n\"Some Title\" )":    a,
		`[d](</uploads/dev/My Deck.pdf> 'T')`:         deck,
		"[d]\n\n[d]: /uploads/dev/a.png 'Some Title'": a,
		`[d](/uploads/dev/My%20Deck.pdf "T")`:         deck,
		// written out, no link
		"see /uploads/dev/a.png in words":                     a,
		"see (/uploads/dev/a.png) and \"/uploads/dev/a.png\"": {"spaces/dev|a.png|", "spaces/dev|a.png|"},
		"- [x]: /uploads/dev/a.png done today":                a,
		"<https://wiki.example.org/uploads/dev/a.png>":        a,
	} {
		var got []string
		for _, r := range uploadRefs(text, "wiki.example.org", uploadsThere{exists: nil}) {
			got = append(got, r.Folder+"|"+r.File+"|"+r.Keep)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
	for text, want := range map[string]int{
		"[d](_assets/My Deck)":              0,
		"[d]\n\n[d]: _assets/My Deck.pdf":   0,
		"[d](_assets/a.png 'Some Title')":   1,
		"[d](_assets/My Deck.pdf 'T') text": 0, // no file there says the name is whole
	} {
		if got := relativeUploadRefs(text, nil); len(got) != want {
			t.Errorf("%s, relative: %+v, want %d", text, got, want)
		}
	}
}

// A page moved to another space takes along the file its link in angle
// brackets names, under each address, and links the copy; the file the
// name's first word names stays, and nothing of it is copied.
func TestAMovedPagesAngleBracketsUploadLinkTakesItsFile(t *testing.T) {
	t.Parallel()
	for address, want := range map[string]string{
		"/spaces/dev/_assets/My Deck.pdf": "[d](</spaces/ops/_assets/My%20Deck.pdf>)\n",
		"/uploads/dev/My Deck.pdf":        "[d](</uploads/ops/My%20Deck.pdf>)\n",
	} {
		cn := movesWiki(t)
		ph := sharedtest.HoldPages(t, cn)
		for _, n := range []string{"My", "My Deck.pdf"} {
			movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), n), []byte(n))
		}
		from, to := layouttest.Space("dev", "y"), layouttest.Space("ops", "x2")
		movesPutFile(t, cn, from+".md", []byte("[d](<"+address+">)\n"))
		movesHistoryOn(t, cn)
		alice := access.AsUser("alice")
		if _, _, err := cn.RenamePageOp(ph, alice, from, to, "", yesTo(cn, alice, from, to)); err != nil {
			t.Errorf("%s: %v", address, err)
			continue
		}
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, to+".md")); got != want {
			t.Errorf("%s: moved: %q, want %q", address, got, want)
		}
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("ops"), "My Deck.pdf"))); got != "My Deck.pdf" {
			t.Errorf("%s: the copy holds %q", address, got)
		}
		if accesstest.Has(cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("ops"), "My"))) {
			t.Errorf("%s: the file its first word names was copied", address)
		}
	}
}
