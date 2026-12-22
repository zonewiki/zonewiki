package pages

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
)

// uploadNamesFiles: files of dev's whose names begin as others' do.
var uploadNamesFiles = []string{"My", "My Deck", "My Deck.pdf", `My "x" Deck.pdf`, "Report", "Report (1).pdf", "Bob", "Bob's.pdf", "x", "x(1).png", "a.png", "b.png"}

// An address in a page's text names the longest file it can (a sentence
// can't tell a name's blanks from its own), a bare URL the one the page
// view links, a definition whose title isn't closed none; where no longer
// file is there, a first word is the name.
func TestAnUploadAddressNamesTheLongestFileThereIs(t *testing.T) {
	t.Parallel()
	const wiki = "https://wiki.example.org"
	there := func(target string) bool {
		r, ok := ParseUploadRef(target, "wiki.example.org")
		return ok && r.Folder == "spaces/dev" && slices.Contains(append([]string{`My" class="Deck.pdf`}, uploadNamesFiles...), r.File)
	}
	for text, want := range map[string]string{
		// in words
		"see /uploads/dev/My Deck.pdf":                             "My Deck.pdf",
		"see /uploads/dev/My Deck.pdf, and":                        "My Deck.pdf",
		"see /spaces/dev/_assets/My Deck.pdf.":                     "My Deck.pdf",
		"(/uploads/dev/My Deck.pdf)":                               "My Deck.pdf",
		"see /uploads/dev/My Deck.pdf?p=1 now":                     "My Deck.pdf",
		"see /uploads/dev/My Deck here":                            "My Deck",
		"see /uploads/dev/My Talk.pdf":                             "My",
		"see /uploads/dev/My Decks.pdf":                            "My", // no name ends within a word
		"see /uploads/dev/My\nDeck.pdf":                            "My",
		"see /uploads/dev/My?p=1 Deck.pdf":                         "My?p=1",
		"see /uploads/dev/Bob's.pdf":                               "Bob's.pdf",
		"see '/uploads/dev/Bob's.pdf' here":                        "Bob's.pdf",
		`see /uploads/dev/My "x" Deck.pdf here`:                    `My "x" Deck.pdf`,
		"see /uploads/dev/x(1).png":                                "x(1).png",
		"see /uploads/dev/x(2).png":                                "",
		`<p title="see /uploads/dev/My Deck.pdf">`:                 "My Deck.pdf",
		`<p title='"/uploads/dev/a.png' class="b">`:                "",
		`<p title="/uploads/dev/My" class="Deck.pdf">`:             "My",
		"- [x]: /uploads/dev/Report (1).pdf":                       "Report (1).pdf",
		"see /uploads/dev/a.png and /uploads/dev/b.png":            "a.png|b.png",
		"see /uploads/dev/My" + strings.Repeat(" ", 2000) + "Deck": "My",
		// a bare URL
		"see " + wiki + "/uploads/dev/Bob's.pdf here":            "Bob's.pdf",
		"see " + wiki + "/spaces/dev/_assets/Bob's.pdf here":     "Bob's.pdf",
		"see " + wiki + "/uploads/dev/Bob's.txt here":            "Bob's.txt", // no such file, never Bob
		"see " + wiki + "/uploads/dev/x(1).png":                  "x(1).png",
		"(" + wiki + "/uploads/dev/a.png)":                       "a.png",
		"see " + wiki + "/uploads/dev/a.png.":                    "a.png",
		"see " + wiki + "/uploads/dev/a.png, and":                "a.png",
		"**" + wiki + "/uploads/dev/a.png**":                     "a.png",
		"|" + wiki + "/uploads/dev/a.png|":                       "a.png",
		"see " + wiki + "/uploads/dev/My Deck.pdf":               "My Deck.pdf",
		`"` + wiki + `/uploads/dev/a.png"`:                       "a.png",
		`<p title="see ` + wiki + `/uploads/dev/a.png">`:         "a.png",
		"[" + wiki + "/uploads/dev/a.png](/uploads/dev/b.png)":   "b.png",
		"see ?to=" + wiki + "/uploads/dev/a.png":                 "",
		"see https://other.example.org/x?u=(/uploads/dev/a.png)": "",
		// a definition's title
		"[d]: /uploads/dev/Report (1).pdf":                    "",
		"[d]: /spaces/dev/_assets/Report (1).pdf":             "",
		`[d]: /uploads/dev/My "x" Deck.pdf`:                   "",
		"> [d]: /uploads/dev/Report (1).pdf":                  "",
		"- [d]: /uploads/dev/Report (1).pdf":                  "",
		"[d]: /uploads/dev/Report (1\n\n2)":                   "",
		"[d]: /uploads/dev/Report (1 (2)":                     "",
		"[d]: </uploads/dev/Report> (1).pdf":                  "",
		"[d]: /uploads/dev/Report (1) \nmore":                 "Report",
		"[d]: /uploads/dev/Report \"one\ntwo\"":               "Report",
		"[d]: </uploads/dev/Report (1).pdf> 'T'":              "Report (1).pdf",
		"[d]: /uploads/dev/Report\n(1).pdf":                   "Report",
		"[d](/uploads/dev/Report (1).pdf)":                    "",
		"[d]: /uploads/dev/Report\r\n[e]: /uploads/dev/a.png": "Report|a.png",
	} {
		var got []string
		for _, r := range UploadRefs(text, "wiki.example.org", there) {
			got = append(got, r.File+r.Keep)
		}
		if g := strings.Join(got, "|"); g != want {
			t.Errorf("%q: %q, want %q", text, g, want)
		}
	}
}

// What stops an address: another link before what closes it, nothing
// that opens it, a parenthesis in it no file explains; and of two links
// one in the other the outer is the link. A query written with its
// characters escaped stays escaped, blanks too.
func TestAnUploadAddressEndsWhereItsLinkDoes(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		`"/uploads/dev/a.png?x [f](b) "`:                                 "",
		`x/uploads/dev/a.png x`:                                          "",
		`see /uploads/dev/x(1).png`:                                      "",
		`<a href="/uploads/dev/a.png?[y](/uploads/dev/b.png)">`:          "a.png ?[y](/uploads/dev/b.png)",
		`<img src=/uploads/dev/A&amp;B.png?x&#32;onclick=alert(1)&#9;b>`: "A&B.png ?x&#32;onclick=alert(1)&#32;b",
	} {
		var got []string
		for _, r := range UploadRefs(text, "wiki.example.org", nil) {
			got = append(got, r.File+" "+r.Keep)
		}
		if g := strings.Join(got, "|"); g != want {
			t.Errorf("%q: %q, want %q", text, g, want)
		}
	}
	for _, text := range []string{
		`<img srcset="_assets/My Deck.pdf 1x">`, `<img srcset="_assets/My Deck.pdf 1x, /x.png 2x">`,
		"[d]: _assets/Report (1).pdf", `[d]: _assets/My "x" Deck.pdf`,
	} {
		if got := relativeUploadRefs(text, nil); slices.ContainsFunc(got, func(r relUploadRef) bool { return strings.HasPrefix(r.link, "_assets/") }) {
			t.Errorf("%q, relative: %+v", text, got)
		}
	}
}

// A page moved from dev to ops copies exactly the files its text shows,
// under their whole names, and leaves its text as written where it shows
// none; ops's own b.png stays, and a file of a space its mover isn't in
// is never copied, whatever names it.
func TestAMovedPageCopiesTheFilesItShowsAndNoOther(t *testing.T) {
	t.Parallel()
	long := strings.Repeat(" and more words", 60) // longer than a name can be
	for text, want := range map[string]struct {
		text   string
		copied []string
	}{
		`<img srcset="_assets/My Deck.pdf 1x">`:                  {`<img srcset="_assets/My Deck.pdf 1x">`, nil},
		"[d]: /uploads/dev/Report (1).pdf":                       {"[d]: /uploads/dev/Report (1).pdf", nil},
		"[d]: _assets/Report (1).pdf":                            {"[d]: _assets/Report (1).pdf", nil},
		"see https://wiki.example.org/uploads/dev/Bob's.pdf now": {"see https://wiki.example.org/uploads/ops/Bob%27s.pdf now", []string{"Bob's.pdf"}},
		"see https://wiki.example.org/uploads/dev/a.png.":        {"see https://wiki.example.org/uploads/ops/a.png.", []string{"a.png"}},
		"see /uploads/dev/My Deck.pdf now":                       {"see /uploads/ops/My%20Deck.pdf now", []string{"My Deck.pdf"}},
		"see /uploads/dev/Bob's.pdf now":                         {"see /uploads/ops/Bob%27s.pdf now", []string{"Bob's.pdf"}},
		"see /uploads/dev/a.png" + long:                          {"see /uploads/ops/a.png" + long, []string{"a.png"}},
		"see /uploads/far/My Deck.pdf now":                       {"see /uploads/far/My Deck.pdf now", nil},
		`<a href="/uploads/dev/a.png?[y](_assets/b.png)">x</a>`:  {`<a href="/uploads/ops/a.png?[y](_assets/b.png)">x</a>`, []string{"a.png"}},
	} {
		cn := movesWiki(t)
		cn.Settings().BaseURL = "https://wiki.example.org"
		ph := sharedtest.HoldPages(t, cn)
		for _, n := range uploadNamesFiles {
			movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), n), []byte("dev's "+n))
			movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("far"), n), []byte("far's "+n))
		}
		movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("ops"), "b.png"), []byte("ops's own"))
		from, to := layouttest.Space("dev", "y"), layouttest.Space("ops", "x2")
		movesPutFile(t, cn, from+".md", []byte(text+"\n"))
		movesHistoryOn(t, cn)
		alice := access.AsUser("alice")
		if _, _, err := cn.RenamePageOp(ph, alice, from, to, "", yesTo(cn, alice, from, to)); err != nil {
			t.Errorf("%s: %v", text, err)
			continue
		}
		if got := storeFile(t, cn, filepath.Join(cn.Cfg.Data, to+".md")); got != want.text+"\n" {
			t.Errorf("%s: moved as %q, want %q", text, got, want.text)
		}
		for _, n := range append([]string{"b-2.png"}, uploadNamesFiles...) {
			at := filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("ops"), n))
			if there := storeHas(cn, at); there != (n == "b.png" || slices.Contains(want.copied, n)) {
				t.Errorf("%s: %s in ops: %v, want %q copied", text, n, there, want.copied)
			} else if there && n != "b.png" && storeFile(t, cn, at) != "dev's "+n {
				t.Errorf("%s: the copy %s holds %q", text, n, storeFile(t, cn, at))
			}
		}
	}
}

// The format step reads a definition whose title isn't closed as before:
// only a move takes it for no link.
func TestTheFormatReadsADefinitionWithItsTitleOpen(t *testing.T) {
	t.Parallel()
	const text = "[d]: /uploads/dev/Report (1).pdf"
	if got := formatLinkRefs(text, nil); len(got) != 1 || got[0].link != "/uploads/dev/Report" {
		t.Errorf("%q, the format's: %+v", text, got)
	}
}

// A longer name the store can't look at refuses the move, never read as
// not there: the page would take along the file its first word names.
func TestOnSQLiteAMoveRefusesALongerNameTheStoreCantLookAt(t *testing.T) {
	fault, _ := x4OnSQLite(t, "a move refusing a longer name it can't look at")
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	dev := func(n string) string { return layouttest.Uploads(layouttest.Space("dev"), n) }
	for _, n := range []string{"My", "My Deck.pdf"} {
		movesPutFile(t, cn, dev(n), []byte("dev's "+n))
	}
	from, to := layouttest.Space("dev", "y"), layouttest.Space("ops", "x2")
	movesPutFile(t, cn, from+".md", []byte("see /uploads/dev/My Deck.pdf now\n"))
	movesHistoryOn(t, cn)
	*fault = x4FailingOn("Files.Stat", dev("My Deck.pdf"))
	alice := access.AsUser("alice")
	_, _, err := cn.RenamePageOp(ph, alice, from, to, "", yesTo(cn, alice, from, to))
	*fault = nil
	if err == nil || !strings.Contains(err.Error(), "My Deck.pdf can't be read") {
		t.Errorf("the move with a file unread: %v", err)
	}
	if storeHas(cn, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("ops"), "My"))) {
		t.Error("ops has the file the first word names")
	}
}
