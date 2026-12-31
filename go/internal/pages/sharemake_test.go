package pages

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// shareMakeWiki: membersWiki with share links on, a page and a folder in dev
// and in main.
func shareMakeWiki(t *testing.T) *Pages {
	t.Helper()
	cn := membersWiki(t)
	cn.Cfg.ShareLinks = true
	for _, slug := range []string{"dev/p", "dev/f/x", "main/p", "main/f/x"} {
		accesstest.WriteOnDisk(t, cn.Access, slug+".md", "# X\n")
	}
	return cn
}

// shareMakeAs: MakeShareOp of user's, a folder's with a "/" at its end.
func shareMakeAs(t *testing.T, cn *Pages, user, space, target string, days int) (token string, err error) {
	t.Helper()
	slug, folder := strings.CutSuffix(target, "/")
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		token, _, err = cn.MakeShareOp(t.Context(), ph, access.AsUser(user), space, ShareTarget{slug, folder}, days)
	})
	if (token == "") != (err != nil) {
		t.Errorf("%s's link to %s: a token %v beside %v", user, target, token != "", err)
	}
	return token, err
}

// shareMakeSaid: a refusal's words, "404" for one that says nothing is there,
// "" for none.
func shareMakeSaid(err error) string {
	pe, ok := refusal.RefusalOf(err)
	switch {
	case err == nil:
		return ""
	case !ok:
		return "not a refusal: " + err.Error()
	case pe.Kind == refusal.RefusedNotFound:
		return "404"
	}
	return pe.Text()
}

// Who writes in the target's space makes a link to a page or folder in it;
// who only reads there is told so, anyone else nothing, not whether it is
// there. What no link can show is refused with why.
func TestWhoMakesAShareLink(t *testing.T) {
	t.Parallel()
	cn := shareMakeWiki(t)
	cn.sharesMade.Limit = 1000
	const hidden = "---\ntags: noshare\n---\n# H\n"
	accesstest.WriteOnDisk(t, cn.Access, "main/h.md", hidden)
	accesstest.WriteOnDisk(t, cn.Access, "main/g/h.md", hidden)
	cn.Current.Store(noshareSwapTo(cn, nil, "noshare"))
	const notWriter = "Only who writes in this space makes a share link in it."
	for _, c := range []struct{ user, space, target, want string }{
		{"alice", "dev", "dev/p", ""},
		{"alice", "dev", "dev/f/", ""},
		{"bob", "main", "main/p", ""},
		{"vera", "main", "main/p", notWriter}, // a viewer
		{"bob", "dev", "dev/p", "404"},        // outside
		{"dana", "dev", "dev/p", "404"},       // an admin outside
		{"dana", "dev", "dev/none", "404"},
		{"bob", "dev", "dev/f/", "404"}, // no word of whether a folder is there, or has such a page
		{"bob", "dev", "dev/none/", "404"},
		{"dana", "dev", "dev/none/", "404"},
		{"vera", "main", "main/none/", notWriter},
		{"vera", "main", "main/g/", notWriter},
		{store.Visitor, "main", "main/p", "404"},
		{"", "main", "main/p", "404"},
		{"alice", "main", "dev/p", "404"}, // by another space's name
		{"alice", "dev", "main/p", "404"},
		{"alice", "", "spaces/~alice/index", "404"},
		{"alice", "dev", "dev/none", "404"},
		{"alice", "dev", "dev/f/../p", "404"},
		{"alice", "dev", "dev/", "No share link shows a whole space. Share a page or a folder in it."},
		{"dana", "main", "main/AGENTS", "A guide is for who writes here, so no share link shows it."},
		{"alice", "main", "main/none/", "There is no page in main/none/ that a share link could show."},
		{"alice", "main", "main/g/", "There is no page in main/g/ that a share link could show."},
		{"alice", "main", "main/h", "This page isn't for sharing (its tags or the settings say so), so no share link shows it."},
	} {
		_, err := shareMakeAs(t, cn, c.user, c.space, c.target, 7)
		if got := shareMakeSaid(err); got != c.want {
			t.Errorf("%q makes a link to %s in %q: %q, want %q", c.user, c.target, c.space, got, c.want)
		}
	}
	if _, err := shareMakeAs(t, cn, "alice", "dev", "dev/p", 365); shareMakeSaid(err) != "A share link holds for 7, 30 or 90 days." {
		t.Errorf("a link for a year: %v", err)
	}
	// The right goes once it was asked, before the link is written: the hour's
	// count asks the time between the two.
	asked := false
	cn.Clock = func() time.Time {
		if !asked { // the settings' own look asks the time too
			asked = true
			accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:reads\n")
		}
		return time.Now()
	}
	if _, err := shareMakeAs(t, cn, "alice", "dev", "dev/p", 7); shareMakeSaid(err) != notWriter {
		t.Errorf("the right to write lost meanwhile: %v", err)
	}
	cn.Clock = nil
	cn.Cfg.ShareLinks = false
	if _, err := shareMakeAs(t, cn, "alice", "main", "main/p", 7); shareMakeSaid(err) != "404" {
		t.Errorf("switched off: %v", err)
	}
}

// Ten links an hour a user, revoked ones counted; 50 open a space.
func TestHowManyShareLinksAreMade(t *testing.T) {
	t.Parallel()
	cn := shareMakeWiki(t)
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	cn.Clock = func() time.Time { return now }
	links := func() []access.ShareLink {
		t.Helper()
		all, err := cn.Shares()
		if err != nil {
			t.Fatal(err)
		}
		return all
	}
	for i := range ShareLinksPerHour {
		if _, err := shareMakeAs(t, cn, "alice", "dev", "dev/p", 7); err != nil {
			t.Fatal(i, err)
		}
		if err := cn.RevokeShareOp(access.AsUser("alice"), "dev", links()[0].ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := shareMakeAs(t, cn, "alice", "dev", "dev/p", 7); !errors.Is(err, ErrShareLinksPerHour) {
		t.Errorf("one more in the hour: %v", err)
	}
	if _, err := shareMakeAs(t, cn, "bob", "main", "main/p", 7); err != nil {
		t.Errorf("another user's first: %v", err)
	}
	for i := range 51 {
		now = now.Add(time.Hour / ShareLinksPerHour)
		want := ""
		if i == 50 {
			want = "This space has 50 open share links, the most it may have. Revoke one first."
		}
		if _, err := shareMakeAs(t, cn, "alice", "dev", "dev/f/", 7); i >= ShareLinksPerHour && shareMakeSaid(err) != want {
			t.Fatalf("link %d: %v", i, err)
		} else if err != nil && i < ShareLinksPerHour { // the hour of the first ten
			if _, _, err := cn.MakeShare(access.AsUser("alice"), "dev/f", true, 7); err != nil {
				t.Fatal(err)
			}
		}
	}
	if n := len(links()); n != 51 {
		t.Errorf("%d links, want dev's 50 and bob's", n)
	}
}

// A link's maker, an owner of its space and an admin revoke it, by its own
// space's name alone; anyone else is told of no such link, and it stays. The
// spaces' log says who did what, of which space, and nothing else.
func TestWhoRevokesAShareLink(t *testing.T) {
	t.Parallel()
	cn := shareMakeWiki(t)
	accesstest.Users(t, cn.Access, "alice", "bob", "carol", "dana", "eve", "rita")
	cn.Settings().Users["dana"].Role = people.RoleAdmin
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns, bob:writes, eve:writes, rita:reads\n")
	cases := []struct {
		user, space string
		may         bool
	}{
		{"bob", "dev", true}, {"alice", "dev", true}, {"dana", "dev", true}, // maker, owner, admin outside
		{"eve", "dev", false}, {"rita", "dev", false}, {"carol", "dev", false}, {store.Visitor, "dev", false}, {"", "dev", false},
		{"bob", "main", false}, {"alice", "main", false}, {"dana", "main", false}, {"dana", "", false},
	}
	cn.sharesMade.Limit = 1000
	for _, c := range cases {
		token, err := shareMakeAs(t, cn, "bob", "dev", "dev/p", 7)
		if err != nil {
			t.Fatal(err)
		}
		links, err := cn.Shares()
		if err != nil || len(links) == 0 {
			t.Fatal(links, err)
		}
		id := links[len(links)-1].ID
		if got := shareMakeSaid(cn.RevokeShareOp(access.AsUser(c.user), c.space, id)); (got == "") != c.may || got != "" && got != "404" {
			t.Errorf("%q revokes bob's link as one of %q: %q, want it done: %v", c.user, c.space, got, c.may)
		}
		if _, err := cn.FindShare(token, cn.Settings()); (err != nil) != c.may {
			t.Errorf("after %q revoked it (%v), it opens: %v", c.user, c.may, err)
		}
	}
	log, err := os.ReadFile(cn.StatePath(people.SpacesLogName))
	if err != nil {
		t.Fatal(err)
	}
	made, revoked := strings.Count(string(log), `"by":"bob","space":"dev","share":"made"}`), strings.Count(string(log), `"space":"dev","share":"revoked"}`)
	if made != len(cases) || revoked != 3 || strings.Contains(string(log), "dev/p") {
		t.Errorf("%d made and %d revoked, the log:\n%s", made, revoked, log)
	}
	// A log that can't be written: the link is made all the same.
	if err := errors.Join(os.Remove(cn.StatePath(people.SpacesLogName)), os.Mkdir(cn.StatePath(people.SpacesLogName), 0o700)); err != nil {
		t.Fatal(err)
	}
	if _, err := shareMakeAs(t, cn, "bob", "dev", "dev/p", 7); err != nil {
		t.Errorf("the log can't be written: %v", err)
	}
}

// Share link… is offered to who makes one or sees one: with the links that
// show the page or the folder, those of folders above too, and which of them
// the asker may revoke.
func TestWhoIsOfferedAShareLink(t *testing.T) {
	t.Parallel()
	cn := shareMakeWiki(t)
	offered := func(user, target string) string {
		slug, folder := strings.CutSuffix(target, "/")
		o, err := cn.ShareOfferTo(access.AsUser(user), ShareTarget{slug, folder})
		if err != nil {
			return "unread"
		}
		if o == nil {
			return "-"
		}
		said := []string{o.Space}
		if o.May {
			said = append(said, "makes")
		}
		for _, l := range o.Links {
			said = append(said, "["+l.Folder+" "+l.By+map[bool]string{true: " revokes]", false: "]"}[l.Revocable])
		}
		return strings.Join(said, " ")
	}
	check := func(when string, want map[string]string) {
		t.Helper()
		for ask, want := range want {
			user, target, _ := strings.Cut(ask, " ")
			if got := offered(user, target); got != want {
				t.Errorf("%s, %s is offered of %s: %q, want %q", when, user, target, got, want)
			}
		}
	}
	check("no link", map[string]string{"alice dev/p": "dev makes", "alice dev/f/": "dev makes", "alice dev/": "-", "bob dev/p": "-",
		"dana dev/p": "-", "vera main/p": "-", store.Visitor + " main/p": "-"})
	for _, target := range []string{"main/f/", "main/f/x", "main/p"} {
		if _, err := shareMakeAs(t, cn, "alice", "main", target, 7); err != nil {
			t.Fatal(err)
		}
	}
	check("three links", map[string]string{
		"alice main/f/x": "main makes [main/f/ alice revokes] [ alice revokes]", "alice main/f/": "main makes [main/f/ alice revokes]",
		"alice main/f/deep/": "main makes [main/f/ alice revokes]", "vera main/f/x": "main [main/f/ alice] [ alice]",
		"bob main/p": "main makes [ alice]", store.Visitor + " main/f/x": "-"})
	shareShownDamaged(t, cn)
	check("the links damaged", map[string]string{"alice main/p": "unread", "vera main/f/": "unread", store.Visitor + " main/p": "-", "bob dev/p": "-"})
	cn.Cfg.ShareLinks = false
	check("off", map[string]string{"alice main/p": "-", "alice main/f/": "-"})
}
