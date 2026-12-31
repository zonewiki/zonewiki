package pages

import (
	"errors"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// shareShownWiki: shareOpenWiki with share links on, and alice's links to
// targets, a folder's with a "/" at its end.
func shareShownWiki(t *testing.T, targets ...string) *Pages {
	t.Helper()
	cn := shareOpenWiki(t)
	cn.Cfg.ShareLinks = true
	for _, target := range targets {
		accesstest.Share(t, cn.Access, "alice", target, 7)
	}
	return cn
}

// shareShownDamaged: .zone/share-links holds what is no list.
func shareShownDamaged(t *testing.T, cn *Pages) {
	t.Helper()
	if err := os.WriteFile(cn.StatePath("share-links"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// shareShownTargets: what the links lead to, in their order.
func shareShownTargets(links []access.ShareLink) string {
	var names []string
	for _, l := range links {
		names = append(names, shared.ShareTargetNamed(l))
	}
	return strings.Join(names, " ")
}

// A page is shown by its own open links and by those of the folders above
// it, one not made yet by those that would show it; a hidden page and a guide
// by none, though a link names them.
func TestWhichShareLinksShowAPage(t *testing.T) {
	t.Parallel()
	cn := shareShownWiki(t, "main/plans/", "main/plans/sub/", "main/plans/next", "main/plans", "main/tagged", "main/bare/one")
	for slug, want := range map[string]string{
		"main/plans/next":          "main/plans/ main/plans/next",
		"main/plans/sub/deep":      "main/plans/ main/plans/sub/",
		"main/plans/sub/new":       "main/plans/ main/plans/sub/",
		"main/plans":               "main/plans",
		"main/bare/one":            "main/bare/one",
		"main/bare/two":            "",
		"main/plans-b/other":       "",
		"main/tagged":              "",
		"main/plans/tagged":        "",
		"main/plans/hidden/secret": "",
		"main/plans/hidden/new":    "",
		"main/plans/agents":        "",
		"~/alice/home/mine":        "",
	} {
		if links, err := cn.sharesShowing(slug); err != nil || shareShownTargets(links) != want {
			t.Errorf("%s is shown by %q, %v; want %q", slug, shareShownTargets(links), err, want)
		}
	}
	if _, err := cn.LiftShares([]string{"main/plans/next"}, "", nil); err != nil {
		t.Fatal(err)
	}
	if links, err := cn.sharesShowing("main/plans/next"); err != nil || shareShownTargets(links) != "main/plans/" {
		t.Errorf("with its own link moving, next is shown by %q, %v", shareShownTargets(links), err)
	}
	shareShownDamaged(t, cn)
	if links, err := cn.sharesShowing("main/bare/two"); err == nil {
		t.Errorf("with the links damaged: %v and no error", links)
	}
	if links, err := cn.sharesShowing("~/alice/home/mine"); err != nil || links != nil {
		t.Errorf("a private page, which no link can show, with the links damaged: %v, %v", links, err)
	}
	cn.Cfg.ShareLinks = false
	if links, err := cn.sharesShowing("main/plans/next"); err != nil || links != nil {
		t.Errorf("with share links off: %v, %v; want none, the damaged file not read", links, err)
	}
}

// A page in a shared folder whose tags can't be read is not said to be
// shown by none, nor a move of it, or to it, to ask nothing.
func TestAnUnreadPageIsNotSaidToBeUnshared(t *testing.T) {
	cn := shareShownWiki(t, "main/plans/")
	path := cn.PagePathKey("main/plans/next")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("next.md", path); err != nil {
		t.Fatal(err)
	}
	if links, err := cn.sharesShowing("main/plans/next"); err == nil {
		t.Errorf("shown by %q and no error", shareShownTargets(links))
	}
	for old, new := range map[string]string{"main/bare/one": "main/plans/next", "main/plans/next": "main/plans/other"} {
		gains, err := cn.sharesGained(map[string]string{old: new}, [2]string{}, func(string) (string, error) { return "# Next\n", nil })
		if err == nil {
			t.Errorf("%s to %s: gained %v and no error", old, new, gains)
		}
	}
	if gains, err := cn.sharesGained(map[string]string{"main/bare/one": "main/plans/one"}, [2]string{}, func(string) (string, error) { return "", os.ErrPermission }); err == nil {
		t.Errorf("a text that can't be read: gained %v and no error", gains)
	}
}

// A shared folder below the one that moves takes its link along, which shows
// there what a setting hid by the old name.
func TestALinkBelowAMovedFolderIsAskedByItsNewName(t *testing.T) {
	t.Parallel()
	cn := shareShownWiki(t, "main/secret/sub/")
	gains, err := cn.sharesGained(map[string]string{"main/secret/sub/y": "main/done/sub/y"}, [2]string{"main/secret", "main/done"},
		func(string) (string, error) { return "# Y\n", nil })
	if err != nil || len(gains) != 1 || shared.ShareTargetNamed(gains[0].Link) != "main/done/sub/" {
		t.Errorf("gained: %v, %v; want y by the link to main/done/sub/", gains, err)
	}
}

// Who has an account and is in the page's space is told of its links, or
// that they can't be told; no one else is told anything.
func TestWhoIsToldOfShareLinks(t *testing.T) {
	t.Parallel()
	cn := membersWiki(t)
	cn.Cfg.ShareLinks = true
	for _, slug := range []string{"dev/f/x", "main/f/x"} {
		accesstest.WriteOnDisk(t, cn.Access, slug+".md", "# X\n")
		shareOpenLink(t, cn, strings.TrimSuffix(slug, "/x"), true)
	}
	told := map[string][]string{"dev/f/x": {"alice"}, "main/f/x": {"alice", "bob", "dana", "vera"}}
	shareOpenLink(t, cn, "main/f", true)
	if said, err := cn.ShareSaidTo(access.AsUser("alice"), "main/f/x"); err != nil || said == nil || said.Count != 2 || !slices.Equal(said.Folders, []string{"main/f/"}) {
		t.Errorf("two links to one folder: %v, %v; want it named once", said, err)
	}
	for _, damaged := range []bool{false, true} {
		if damaged {
			shareShownDamaged(t, cn)
		}
		for slug, who := range told {
			for _, name := range []string{"alice", "bob", "carol", "dana", "vera", store.Visitor, ""} {
				said, err := cn.ShareSaidTo(access.AsUser(name), slug)
				want := slices.Contains(who, name)
				if (said != nil) != (want && !damaged) || (err != nil) != (want && damaged) {
					t.Errorf("%q asks of %s (the links damaged: %v): %v, %v; want them told: %v", name, slug, damaged, said, err, want)
				}
			}
		}
	}
}

// A move to where an open link shows the page asks first, saying whose
// address reads it; one the link shows already asks nothing for it, and is
// asked for another link. What stays hidden there asks nothing.
func TestAMoveToWhereALinkShowsItAsks(t *testing.T) {
	t.Parallel()
	alice := access.AsUser("alice")
	until := time.Now().UTC().Add(7 * 24 * time.Hour).Format("2 January")
	says := func(target, pages string) string {
		return "Whoever has the share link to " + target + ", without an account too, will read " + pages + " there, until " + until + "."
	}
	for name, c := range map[string]struct {
		links    []string
		from, to string // "/" at the end: folders
		want     string // the whole question; "": none
	}{
		"into the folder":          {[]string{"main/plans/"}, "main/bare/one", "main/plans/one", says("main/plans/", "“main/bare/one”")},
		"to a page's link":         {[]string{"main/never"}, "main/bare/one", "main/never", says("main/never", "“main/bare/one”")},
		"beside the folder":        {[]string{"main/plans/"}, "main/bare/one", "main/plans-b/one", ""},
		"within the folder":        {[]string{"main/plans/"}, "main/plans/next", "main/plans/sub/next", ""},
		"its own link along":       {[]string{"main/bare/one"}, "main/bare/one", "main/bare/three", ""},
		"its own, into the folder": {[]string{"main/bare/one", "main/plans/"}, "main/bare/one", "main/plans/one", says("main/plans/", "“main/bare/one”")},
		"into a second folder":     {[]string{"main/plans/", "main/plans/sub/"}, "main/plans/next", "main/plans/sub/next", says("main/plans/sub/", "“main/plans/next”")},
		"into two":                 {[]string{"main/plans/", "main/plans/sub/", "main/plans/"}, "main/bare/one", "main/plans/sub/one", says("main/plans/", "“main/bare/one”") + " " + says("main/plans/sub/", "“main/bare/one”")},
		"a noshare page":           {[]string{"main/plans/"}, "main/tagged", "main/plans/tagged2", ""},
		"into a noshare folder":    {[]string{"main/plans/"}, "main/bare/one", "main/plans/hidden/one", ""},
		"out of a noshare folder":  {[]string{"main/plans/"}, "main/plans/hidden/secret", "main/plans/secret", says("main/plans/", "“main/plans/hidden/secret”")},
		"a folder":                 {[]string{"main/plans/"}, "main/bare/", "main/plans/bare/", says("main/plans/", "2 pages (main/bare/one …)")},
		"a shared folder":          {[]string{"main/bare/"}, "main/bare/", "main/bear/", ""},
		"a shared folder whose hidden one loses its setting": {[]string{"main/secret/"}, "main/secret/", "main/done/", says("main/done/", "“main/secret/x”")},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cn := shareShownWiki(t, c.links...)
			ask := func() error {
				if from, ok := strings.CutSuffix(c.from, "/"); ok {
					_, err := cn.CheckFolderMove(alice, from, strings.TrimSuffix(c.to, "/"), "")
					return err
				}
				return cn.CheckTarget(alice, c.from, c.to, "")
			}
			got := ""
			if asked, ok := errors.AsType[*shared.AskError](ask()); ok {
				got = asked.Text()
			} else if err := ask(); err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("the question: %q, want %q", got, c.want)
			}
			cn.Cfg.ShareLinks = false
			if err := ask(); err != nil {
				t.Errorf("with share links off: %v, want nothing asked", err)
			}
		})
	}
}

// The operations put the question too, and take its yes until a link is made
// after it: a page's rename and a folder's.
func TestAYesFromBeforeAShareLinkIsNone(t *testing.T) {
	t.Parallel()
	alice := access.AsUser("alice")
	for name, move := range map[string]func(cn *Pages, ph shared.PagesHeld, yes string) error{
		"page": func(cn *Pages, ph shared.PagesHeld, yes string) error {
			_, _, err := cn.RenamePageOp(ph, alice, "main/bare/one", "main/plans/one", "", yes)
			return err
		},
		"folder": func(cn *Pages, ph shared.PagesHeld, yes string) error {
			_, _, _, err := cn.MoveFolderOp(ph, alice, "main/bare", "main/plans/bare", "", yes)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			cn := shareShownWiki(t, "main/plans/")
			movesHistoryOn(t, cn)
			ph := sharedtest.HoldPages(t, cn)
			first := sharedtest.DigestOf(move(cn, ph, ""))
			shareOpenLink(t, cn, "main/plans", true)
			second := sharedtest.DigestOf(move(cn, ph, first))
			if first == "" || second == "" || first == second {
				t.Fatalf("asked %q, and with that yes after another link %q", first, second)
			}
			if err := move(cn, ph, second); err != nil || accesstest.PageIfThere(t, cn.Access, "main/bare/one") != "" {
				t.Errorf("with the yes to both links: %v, or the page not moved", err)
			}
		})
	}
}

// Where the links can't be read a move is refused, saying who mends it, and
// nothing moves; so for one that no link shows.
func TestAMoveIsRefusedWhereShareLinksCantBeRead(t *testing.T) {
	t.Parallel()
	cn := shareShownWiki(t, "main/plans/")
	movesHistoryOn(t, cn)
	shareShownDamaged(t, cn)
	_, _, err := cn.RenamePageOp(sharedtest.HoldPages(t, cn), access.AsUser("alice"), "main/bare/one", "main/bare/three", "", "")
	if r, ok := refusal.RefusalOf(err); !ok || !strings.Contains(r.Text(), "whether strangers would read it there") || !strings.Contains(r.Text(), "Ask an admin of this wiki") {
		t.Errorf("the move: %v, want it refused before its landing, naming whom to ask", err)
	}
	if accesstest.PageIfThere(t, cn.Access, "main/bare/one") == "" {
		t.Error("the page is gone")
	}
}

// While a sweep isn't written whose settings couldn't read main's file,
// alice's link may open again: a move to where it shows is refused, and the
// line can't tell; swept, the move asks. So too while one isn't written that
// ends her link, her right given back since: a restart forgets that it was
// lost, and the link opens. While it is lost, no move is refused.
func TestAMoveIsRefusedWhileASweepMayBringAShareLinkBack(t *testing.T) {
	t.Parallel()
	cn := shareShownWiki(t, "main/plans/")
	move := func() error {
		return cn.CheckTarget(access.AsUser("alice"), "main/bare/one", "main/plans/one", "")
	}
	had := cn.Settings()
	accesstest.WriteSpace(t, cn.Access, "main", "no line of it\n")
	cn.TakeSpacesNow()
	broken := cn.Settings()
	cn.Current.Store(had)
	lock := cn.StatePath("share-links.lock")
	unswept := func(s *people.Settings) {
		t.Helper()
		if err := errors.Join(os.Remove(lock), os.Mkdir(lock, 0o700)); err != nil {
			t.Fatal(err)
		}
		if _, err := cn.SweepShares(s); err == nil {
			t.Fatal("a sweep that can't be written says nothing")
		}
	}
	unswept(broken)
	if r, ok := refusal.RefusalOf(move()); !ok || r.Text() != string(msgSharesUnread) {
		t.Errorf("the move while the sweep isn't written: %v, want it refused", move())
	}
	if said, err := cn.ShareSaidTo(access.AsUser("alice"), "main/plans/next"); err == nil {
		t.Errorf("the line says %+v, want that it can't be told", said)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if n, err := cn.SweepShares(had); n != 0 || err != nil {
		t.Errorf("swept later: %d, %v; want no link ended", n, err)
	}
	if _, ok := errors.AsType[*shared.AskError](move()); !ok {
		t.Errorf("swept later the move: %v, want it asked", move())
	}

	alice := *had.Users["alice"]
	alice.Disabled = true
	lost := had.WithUsers(map[string]*people.User{"alice": &alice})
	unswept(lost)
	if r, ok := refusal.RefusalOf(move()); !ok || r.Text() != string(msgSharesUnread) {
		t.Errorf("alice's right given back, the sweep of its loss not written: %v, want the move refused", move())
	}
	cn.Current.Store(lost)
	if said, err := cn.ShareSaidTo(access.AsUser("bob"), "main/plans/next"); said != nil || err != nil {
		t.Errorf("while alice is disabled the line says %+v, %v; want none", said, err)
	}
}

// A note of alice's own moved to the wiki, or appended to a page, where a
// link shows it: the one question says who in the space sees it and that the
// link's strangers do. A note with a noshare tag takes it to the page, which
// hides that; where an append leaves the tag behind as text, it is asked.
func TestANoteToASharedPageAsksOnce(t *testing.T) {
	t.Parallel()
	alice := access.AsUser("alice")
	const note = "~/alice/home/2026-01-02_10-00-00_idea"
	for text, strangers := range map[string]map[string]bool{
		"# Idea\n\nx\n":                            {"promoted": true, "appended": true},
		"---\ntags: noshare\n---\n# Idea\n\nx\n":   {},
		"\n---\ntags: noshare\n---\n# Idea\n\nx\n": {"appended": true},
	} {
		cn := shareShownWiki(t, "main/plans/")
		accesstest.WriteOnDisk(t, cn.Access, note+".md", text)
		movesHistoryOn(t, cn)
		ph := sharedtest.HoldPages(t, cn)
		doors := map[string]func(yes string) error{
			"promoted": func(yes string) error { return cn.CheckQuicknoteMove(alice, note, "main/plans/idea", yes) },
			"appended": func(yes string) error {
				_, _, _, err := cn.AppendQuicknote(ph, alice, note, "main/plans/next", "Idea", "", yes)
				return err
			},
		}
		for _, name := range slices.Backward(slices.Sorted(maps.Keys(doors))) { // the append, which takes the note, last
			asked, ok := errors.AsType[*shared.AskError](doors[name](""))
			if !ok || !strings.Contains(asked.Text(), "earlier versions stay with") || strings.Contains(asked.Text(), "the share link to main/plans/,") != strangers[name] {
				t.Fatalf("%s, %q: %v; want one question, of the strangers too: %v", name, text, asked, strangers[name])
			}
			if err := doors[name](asked.Digest()); err != nil {
				t.Errorf("%s with the yes: %v", name, err)
			}
		}
	}
}
