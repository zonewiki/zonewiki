package pages

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"

	"golang.org/x/text/unicode/norm"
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
		r, ok := parseUploadRef(target, "wiki.example.org")
		return ok && r.Folder == "spaces/dev" && slices.Contains(append([]string{`My" class="Deck.pdf`, "v1", "v1.", "My. Deck"}, uploadNamesFiles...), r.File)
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
		// a sentence's own marks after a first word
		"see /uploads/dev/a.png.":                                        "a.png",
		"see /uploads/dev/a.png, and":                                    "a.png",
		"/spaces/dev/_assets/a.png!!":                                    "a.png",
		"see /uploads/dev/a.png…":                                        "a.png",
		"see /uploads/dev/v1.":                                           "v1.", // a file of that name
		"see /uploads/dev/v1..":                                          "v1.",
		"see /uploads/dev/My. Deck":                                      "My. Deck",
		"see /uploads/dev/c.png.":                                        "c.png.", // no such file, as written
		"see /uploads/dev/a.png.bak":                                     "a.png.bak",
		"see /uploads/dev/...":                                           "...",
		"see /uploads/dev/a.png?p=1.":                                    "a.png?p=1.",
		"see /uploads/dev/a.png./b":                                      "",
		`"/uploads/dev/a.png."`:                                          "a.png.", // quoted, as written
		"see /uploads/dev/a.png" + strings.Repeat(".", 2000) + " and on": "a.png",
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
		for _, r := range uploadRefs(text, "wiki.example.org", uploadsThere{exists: there}) {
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
		for _, r := range uploadRefs(text, "wiki.example.org", uploadsThere{exists: nil}) {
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
	name := strings.Repeat("a", 256)              // no file's either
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
		"see /uploads/dev/a.png.":                                {"see /uploads/ops/a.png.", []string{"a.png"}},
		"see /uploads/dev/a.png, and":                            {"see /uploads/ops/a.png, and", []string{"a.png"}},
		"see /uploads/far/a.png.":                                {"see /uploads/far/a.png.", nil},
		"see /uploads/dev/" + name + " now":                      {"see /uploads/dev/" + name + " now", nil},
		"[a](/uploads/dev/" + name + ")":                         {"[a](/uploads/dev/" + name + ")", nil},
		"see https://wiki.example.org/uploads/dev/" + name:       {"see https://wiki.example.org/uploads/dev/" + name, nil},
		"[a](_assets/" + name + ") /uploads/dev/a.png":           {"[a](_assets/" + name + ") /uploads/ops/a.png", []string{"a.png"}},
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
		if got := accesstest.File(t, cn.Access, filepath.Join(cn.Cfg.Data, to+".md")); got != want.text+"\n" {
			t.Errorf("%s: moved as %q, want %q", text, got, want.text)
		}
		for _, n := range append([]string{"b-2.png"}, uploadNamesFiles...) {
			at := filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("ops"), n))
			if there := accesstest.Has(cn.Access, at); there != (n == "b.png" || slices.Contains(want.copied, n)) {
				t.Errorf("%s: %s in ops: %v, want %q copied", text, n, there, want.copied)
			} else if there && n != "b.png" && accesstest.File(t, cn.Access, at) != "dev's "+n {
				t.Errorf("%s: the copy %s holds %q", text, n, accesstest.File(t, cn.Access, at))
			}
		}
		for _, n := range uploadNamesFiles { // copied, not moved
			if !accesstest.Has(cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("dev"), n))) {
				t.Errorf("%s: %s is gone from dev", text, n)
			}
		}
	}
}

// linkRefs reads a definition whose title isn't closed: only the reading
// of a moved page's uploads takes it for no link.
func TestLinkRefsReadADefinitionWithItsTitleOpen(t *testing.T) {
	t.Parallel()
	const text = "[d]: /uploads/dev/Report (1).pdf"
	if got := linkRefs(text, nil); len(got) != 1 || got[0].link != "/uploads/dev/Report" {
		t.Errorf("%q, linkRefs: %+v", text, got)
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
	if accesstest.Has(cn.Access, filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Space("ops"), "My"))) {
		t.Error("ops has the file the first word names")
	}
}

// A name longer than a file system takes is a file's in SQLite's store: a
// page that links it takes it along.
func TestOnSQLiteAMoveTakesAlongAFileOfALongName(t *testing.T) {
	x4OnSQLite(t, "a move taking along a file of a long name")
	cn := movesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	name := strings.Repeat("長", 95) + ".pdf"
	in := func(space string) string { return layouttest.Uploads(layouttest.Space(space), name) }
	movesPutFile(t, cn, in("dev"), []byte("dev's"))
	from, to := layouttest.Space("dev", "y"), layouttest.Space("ops", "x2")
	movesPutFile(t, cn, from+".md", []byte("[a](/uploads/dev/"+name+")\n"))
	movesHistoryOn(t, cn)
	alice := access.AsUser("alice")
	if _, _, err := cn.RenamePageOp(ph, alice, from, to, "", yesTo(cn, alice, from, to)); err != nil {
		t.Fatal(err)
	}
	if !accesstest.Has(cn.Access, filepath.Join(cn.Cfg.Data, in("ops"))) {
		t.Error("the file was left behind")
	}
}

// A move's plan looks each name up once, however often its pages' texts
// ask for it, and a longer one only where a file's name begins so: a long
// text holds the pages no longer than the names there need. The next plan
// looks again.
func TestOnSQLiteAMovesPlanLooksANameUpOnce(t *testing.T) {
	fault, _ := x4OnSQLite(t, "a move's plan looking a name up once")
	cn := movesWiki(t)
	dev := func(n string) string { return layouttest.Uploads(layouttest.Space("dev"), n) }
	for _, n := range []string{"a.png", "a.png and more of it.pdf"} {
		movesPutFile(t, cn, dev(n), []byte("dev's"))
	}
	const line = "see /uploads/dev/a.png and more, [b](_assets/no b.png), /uploads/dev/no.png.\n"
	moved := map[string]string{}
	for _, n := range []string{"y", "z"} {
		movesPutFile(t, cn, layouttest.Space("dev", n)+".md", []byte(strings.Repeat(line, 50)))
		moved[layouttest.Space("dev", n)] = layouttest.Space("ops", n)
	}
	movesHistoryOn(t, cn)
	looks := map[string]int{}
	*fault = func(op, arg string) error {
		if op == "Files.Stat" && strings.HasPrefix(arg, dev("")) {
			looks[arg]++
		}
		return nil
	}
	for plans := 1; plans <= 2; plans++ {
		if plan, err := cn.PlanUploads(moved); err != nil || len(plan.Copies) != 1 {
			t.Fatalf("%d copies, %v", len(plan.Copies), err)
		}
		for _, n := range []string{"a.png", "a.png and more", "no b.png", "no.png"} {
			if looks[dev(n)] == 0 {
				t.Errorf("%s never looked up", n)
			}
		}
		if len(looks) != 6 { // up to "a.png and more," none begins with
			t.Errorf("looked up %d names: %v", len(looks), slices.Sorted(maps.Keys(looks)))
		}
		for rel, n := range looks {
			if n != plans {
				t.Errorf("%s looked up %d times in %d plans", rel, n, plans)
			}
		}
	}
}

// A name the store couldn't look at once refuses the move, whatever a
// later look would say: read as not there, the page would leave its file
// behind, untold.
func TestOnSQLiteANameUnreadOnceRefusesTheMove(t *testing.T) {
	fault, _ := x4OnSQLite(t, "a name the store couldn't look at once")
	cn := movesWiki(t)
	from := layouttest.Space("dev", "y")
	movesPutFile(t, cn, layouttest.Uploads(layouttest.Space("dev"), "My Deck.pdf"), []byte("dev's"))
	movesPutFile(t, cn, from+".md", []byte("see /uploads/dev/My Deck.pdf now\n"))
	movesHistoryOn(t, cn)
	rel, failed := layouttest.Uploads(layouttest.Space("dev"), "My Deck.pdf"), false
	*fault = func(op, arg string) error {
		if op != "Files.Stat" || arg != rel || failed {
			return nil
		}
		failed = true
		return errX4Unreadable
	}
	_, err := cn.PlanUploads(map[string]string{from: layouttest.Space("ops", "x2")})
	if err == nil || !strings.Contains(err.Error(), "My Deck.pdf can't be read") {
		t.Errorf("the plan with a file unread once: %v", err)
	}
}

// Where a place's names can't all be listed each longer name is asked for,
// so a file there is found all the same, none read as not there.
func TestOnSQLiteAMoveFindsALongerNameWhereNoneCanBeListed(t *testing.T) {
	fault, _ := x4OnSQLite(t, "a longer name in a folder that can't be listed")
	cn := movesWiki(t)
	from, dev := layouttest.Space("dev", "y"), layouttest.Uploads(layouttest.Space("dev"), "My Deck.pdf")
	movesPutFile(t, cn, dev, []byte("dev's"))
	movesPutFile(t, cn, from+".md", []byte("see /uploads/dev/My Deck.pdf. Now\n"))
	movesHistoryOn(t, cn)
	*fault = x4Failing("Files.Entries")
	plan, err := cn.PlanUploads(map[string]string{from: layouttest.Space("ops", "x2")})
	if err != nil || len(plan.Copies) != 1 || plan.Copies[0].Src != dev {
		t.Errorf("the plan with a folder not listed: %+v, %v", plan.Copies, err)
	}
}

// The names a longer one is asked for by: decoded or as written, whatever
// follows; a name that is whole goes on to none.
func TestALongerUploadNameIsAskedForWhereOneBeginsSo(t *testing.T) {
	t.Parallel()
	names := newUploadNames([]string{"x", "My", "My Deck.pdf", "a%20b 5% x"})
	longer := longerNames("wiki.example.org", func(folder string) uploadNames {
		if folder != "spaces/dev" {
			return uploadNames{}
		}
		return names
	})
	for target, want := range map[string]bool{
		"/uploads/dev/My": true, "/uploads/dev/My%20Deck": true, "/uploads/dev/My Deck.pdf": false, "/uploads/dev/My Talk": false,
		"/uploads/dev/a%20b": true, "/uploads/dev/x": false, "/uploads/ops/My": false,
		"https://wiki.example.org/uploads/dev/": true, // no name yet
	} {
		if got := longer(target); got != want {
			t.Errorf("%s goes on: %v, want %v", target, got, want)
		}
	}
	if !uploadNames(nil).goOn("x") {
		t.Error("of names not known none goes on")
	}
}

// On a file system that takes two spellings of a name for one (a Mac's: letter
// case, an accent as its own character), an address still names the longest
// file there is, not a shorter one of that name; one that only starts the same
// isn't taken for it. The file system is one of the test's own, so this holds
// on any.
func TestAnUploadAddressNamesTheLongestFileWhereSpellingsAreOne(t *testing.T) {
	t.Parallel()
	files := []string{"zoo", "My", "my deck.pdf", "Über", "über Uns.pdf", "Caf\u00e9", "Caf\u00e9 Karte.pdf", "a", "a \u00c9t\u00e9.png", "Bob", "BOB'S LIST.pdf", "v", "v Vi\u1ec7t.pdf"}
	spelled := func(name string) string { return strings.ToLower(norm.NFC.String(name)) }
	there := uploadsThere{exists: func(target string) bool {
		r, ok := parseUploadRef(target, "")
		return ok && slices.ContainsFunc(files, func(f string) bool { return spelled(f) == spelled(r.File) })
	}, longer: longerNames("", func(string) uploadNames { return newUploadNames(files) })}
	for text, want := range map[string]string{
		"see /uploads/dev/my deck.pdf now":            "my deck.pdf", // as spelled
		"see /uploads/dev/My Deck.pdf now":            "My Deck.pdf",
		"see /uploads/dev/MY DECK.PDF, and":           "MY DECK.PDF",
		"see /uploads/dev/My Decks.pdf now":           "My",
		"see /uploads/dev/MY DECK.pdf.old now":        "MY DECK.pdf",
		"see /uploads/dev/My Talk.pdf now":            "My",
		"see /uploads/dev/bob's list.pdf now":         "bob's list.pdf",
		"see /uploads/dev/ÜBER UNS.pdf now":           "ÜBER UNS.pdf",
		"see /uploads/dev/%C3%9Cber %C3%9Cns.pdf now": "Über",
		"see /uploads/dev/A %C3%89t%C3%A9.png now":    "A \u00c9t\u00e9.png",
		"see /uploads/dev/Cafe\u0301 Karte.pdf now":   "Cafe\u0301 Karte.pdf",
		"see /uploads/dev/A E\u0301te\u0301.png now":  "A E\u0301te\u0301.png",
		"see /uploads/dev/a E%CC%81te%CC%81.png now":  "a E\u0301te\u0301.png",
		"see /uploads/dev/v Vi\u00ea\u0323t.pdf now":  "v Vi\u00ea\u0323t.pdf", // its accents in another order
	} {
		var got []string
		for _, r := range uploadRefs(text, "", there) {
			got = append(got, r.File)
		}
		if strings.Join(got, "|") != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}

// A private space's upload is read by the address its URL has, a user's
// personal space's too; a made space has no folder in its name.
func TestUploadRefsKnowAPrivateSpaces(t *testing.T) {
	refs := uploadRefs("![a](/spaces/~alice/journal/_assets/a%20b.png) ![b](/spaces/~alice/_assets/b.png) ![c](/dev/x/_assets/c.png)", "", uploadsThere{})
	if len(refs) != 2 || refs[0].Folder != "spaces/~alice/journal" || refs[0].File != "a b.png" || refs[1].Folder != "spaces/~alice" {
		t.Errorf("uploadRefs %+v", refs)
	}
}
