package pages

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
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
// who doesn't is told why in the words of any refused write, anyone outside
// nothing, not whether it is there. What no link can show is refused with why.
func TestWhoMakesAShareLink(t *testing.T) {
	t.Parallel()
	cn := shareMakeWiki(t)
	cn.sharesMade.Limit = 1000
	const hidden = "---\ntags: noshare\n---\n# H\n"
	accesstest.WriteOnDisk(t, cn.Access, "main/h.md", hidden)
	accesstest.WriteOnDisk(t, cn.Access, "main/g/h.md", hidden)
	cn.Current.Store(noshareSwapTo(cn, nil, "noshare"))
	accesstest.WriteSpace(t, cn.Access, "attic", "title = Attic\nmembers = alice:owns\narchived = yes\n")
	accesstest.WriteSpace(t, cn.Access, "barn", "title = Barn\nmembers = alice:owns, bob:reads\n")
	for _, slug := range []string{"attic/p", "attic/f/x", "barn/p"} {
		accesstest.WriteOnDisk(t, cn.Access, slug+".md", "# X\n")
	}
	const (
		viewer   = "You can read this wiki but not change it: you are a viewer. Ask an admin of this wiki."
		archived = "Attic is archived: nothing in it changes. Its owners unarchive it under Archived on Spaces."
		guide    = "A guide is for who writes here, so no share link shows it."
	)
	for _, c := range []struct{ user, space, target, want string }{
		{"alice", "dev", "dev/p", ""},
		{"alice", "dev", "dev/f/", ""},
		{"bob", "main", "main/p", ""},
		{"vera", "main", "main/p", viewer},
		{"bob", "barn", "barn/p", "You can read Barn but not change it: you read it alone. Ask one of its owners."},
		{"alice", "attic", "attic/p", archived},
		{"alice", "attic", "attic/f/", archived},
		{"bob", "attic", "attic/p", "404"},
		{"dana", "attic", "attic/p", "404"},
		{"bob", "dev", "dev/p", "404"},  // outside
		{"dana", "dev", "dev/p", "404"}, // an admin outside
		{"dana", "dev", "dev/none", "404"},
		{"bob", "dev", "dev/f/", "404"}, // no word of whether a folder is there, or has such a page
		{"bob", "dev", "dev/none/", "404"},
		{"dana", "dev", "dev/none/", "404"},
		{"vera", "main", "main/none/", viewer},
		{"vera", "main", "main/g/", viewer},
		{store.Visitor, "main", "main/p", "404"},
		{"", "main", "main/p", "404"},
		{"alice", "main", "dev/p", "404"}, // by another space's name
		{"alice", "dev", "main/p", "404"},
		{"alice", "", "spaces/~alice/index", "404"},
		{"alice", "dev", "dev/none", "404"},
		{"alice", "dev", "dev/f/../p", "404"},
		{"alice", "dev", "dev/", "No share link shows a whole space. Share a page or a folder in it."},
		{"dana", "main", "main/AGENTS", guide},
		{"bob", "main", "main/AGENTS", guide}, // who writes here, but no guide
		{"bob", "main", "main/f/CLAUDE", guide},
		{"bob", "dev", "dev/AGENTS", "404"},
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
	for _, c := range []struct{ space, members, want string }{
		{"dev", "alice:reads", "You can read dev but not change it: you read it alone. Ask one of its owners."},
		{"barn", "bob:owns", "404"},
	} {
		asked := false
		cn.Clock = func() time.Time {
			if !asked { // the settings' own look asks the time too
				asked = true
				accesstest.WriteSpace(t, cn.Access, c.space, "members = "+c.members+"\n")
			}
			return time.Now()
		}
		if _, err := shareMakeAs(t, cn, "alice", c.space, c.space+"/p", 7); shareMakeSaid(err) != c.want {
			t.Errorf("%s has %s alone meanwhile: %v, want %q", c.space, c.members, err, c.want)
		}
	}
	cn.Clock = nil
	late := access.AsUser("alice") // let in with the password she had before
	late.Since = cn.Settings().WithUsers(map[string]*people.User{"alice": {Name: "alice", PasswordHash: "before"}})
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		_, _, err := cn.MakeShareOp(t.Context(), ph, late, "main", ShareTarget{"main/p", false}, 7)
		if got := shareMakeSaid(err); got != "No link was made: your account or this space was changed at the same time. Try again." {
			t.Errorf("a new password meanwhile: %q", got)
		}
	})
	cn.Cfg.ShareLinks = false
	if _, err := shareMakeAs(t, cn, "alice", "main", "main/p", 7); shareMakeSaid(err) != "404" {
		t.Errorf("switched off: %v", err)
	}
}

// What can't be read or looked at makes no link, and is an error, not a
// refusal that says what is there: whether the page is there, its text, which
// has its tags, and a folder's pages.
func TestNoShareLinkToWhatCantBeReadSQLite(t *testing.T) {
	cn, fail := x3FailingWiki(t, storetest.EntriesUser("alice", ""), nil)
	cn.Cfg.ShareLinks = true
	for _, rel := range []string{"main/p.md", "main/f/x.md"} {
		accesstest.LandEdit(t, cn.Access, "alice", rel, "# X\n", false)
	}
	for _, c := range []struct {
		word, target string
		tags         map[string]bool // without any, the page isn't looked at for them
	}{
		{"Stat main/p", "main/p", nil},
		{"Read main/p", "main/p", map[string]bool{"noshare": true}},
		{"Names", "main/f/", nil},
	} {
		cn.Settings().NoshareTags = c.tags
		*fail = c.word
		_, err := shareMakeAs(t, cn, "alice", "main", c.target, 7)
		*fail = ""
		if !errors.Is(err, storetest.ErrFailing) {
			t.Errorf("%s fails: %v, want its error", c.word, err)
		}
		if links, err := cn.Shares(); err != nil || len(links) != 0 {
			t.Errorf("%s fails: links %v, %v", c.word, links, err)
		}
	}
	for _, target := range []string{"main/p", "main/f/"} {
		if _, err := shareMakeAs(t, cn, "alice", "main", target, 7); err != nil {
			t.Errorf("%s, read again: %v", target, err)
		}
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
	// Its maker, no longer in the space, is told of no link; asked of the right
	// alone, as the sweep has ended the link by then.
	links, err := cn.Shares()
	if err != nil || len(links) == 0 {
		t.Fatal(links, err)
	}
	last := links[len(links)-1]
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns\n")
	if got := shareMakeSaid(cn.RevokeShareOp(access.AsUser("bob"), "dev", last.ID)); got != "404" || cn.mayRevokeShare(access.AsUser("bob"), "dev", last) {
		t.Errorf("bob, out of the space, revokes the link he made: %q", got)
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
			said = append(said, "["+l.Folder+" "+l.By+map[bool]string{true: " revokes", false: ""}[l.Revocable]+strings.TrimRight(" "+l.Asleep, " ")+"]")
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
	// Tagged since, the page opens for no link: who made one to it still finds
	// it there, to end it, and nobody finds more than before.
	if _, err := shareMakeAs(t, cn, "bob", "main", "main/p", 7); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"main/p", "main/f/x"} {
		accesstest.WriteOnDisk(t, cn.Access, slug+".md", "---\ntags: noshare\n---\n# X\n")
	}
	cn.Current.Store(noshareSwapTo(cn, nil, "noshare"))
	check("the pages tagged", map[string]string{"alice main/p": "main [ alice revokes noshare]", "bob main/p": "main [ bob revokes noshare]",
		"alice main/f/x": "main [ alice revokes noshare]", "bob main/f/x": "-", "vera main/p": "-", "dana main/f/x": "-", store.Visitor + " main/p": "-",
		"alice main/f/": "main makes [main/f/ alice revokes]"})
	if said, err := cn.ShareSaidTo(access.AsUser("alice"), "main/p"); said != nil || err != nil {
		t.Errorf("the line above a tagged page says strangers read it: %+v, %v", said, err)
	}
	shareShownDamaged(t, cn)
	check("the links damaged", map[string]string{"alice main/p": "unread", "vera main/f/": "unread", store.Visitor + " main/p": "-", "bob dev/p": "-"})
	cn.Cfg.ShareLinks = false
	check("off", map[string]string{"alice main/p": "-", "alice main/f/": "-"})
}

// Who owns a space is listed every share link into it, and an admin; who
// only made one, or reads, writes or is no one there, none, and no error
// either. What opens nothing just now is listed and says why. An admin outside
// reads who made each and until when, not what it shows nor why it sleeps.
func TestWhichShareLinksASpaceListsToWhom(t *testing.T) {
	t.Parallel()
	cn := shareMakeWiki(t)
	accesstest.Users(t, cn.Access, "alice", "bob", "dana", "fred", "rita")
	cn.Settings().Users["dana"].Role, cn.Settings().Users["fred"].Role = people.RoleAdmin, people.RoleAdmin
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns, bob:writes, fred:reads, rita:reads\n")
	for _, slug := range []string{"dev/gone", "dev/hidden", "dev/moved", "dev/lost/x"} {
		accesstest.WriteOnDisk(t, cn.Access, slug+".md", "# X\n")
	}
	for _, target := range []string{"dev/p", "dev/f/", "dev/hidden", "dev/gone", "dev/moved", "dev/lost/"} {
		if _, err := shareMakeAs(t, cn, "bob", "dev", target, 7); err != nil {
			t.Fatal(target, err)
		}
	}
	if _, err := shareMakeAs(t, cn, "bob", "main", "main/p", 7); err != nil {
		t.Fatal(err)
	}
	if _, err := cn.LiftShares([]string{"dev/moved"}, "", nil); err != nil {
		t.Fatal(err)
	}
	accesstest.WriteOnDisk(t, cn.Access, "dev/hidden.md", "---\ntags: noshare\n---\n# X\n")
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "dev", "gone.md")); err != nil {
		t.Fatal(err)
	}
	cn.Current.Store(noshareSwapTo(cn, []string{"dev/lost/"}, "noshare"))
	listed := func(user string, spaces ...string) string {
		rows, err := cn.SpaceShares(t.Context(), access.AsUser(user), spaces)
		if err != nil {
			return "unread"
		}
		var said []string
		for space := range rows {
			if !slices.Contains(spaces, space) || user == "alice" && space != "dev" {
				t.Errorf("%s, asking of %q, is given the links into %s", user, spaces, space)
			}
		}
		for _, space := range spaces {
			for _, l := range rows[space] {
				if l.ID == "" || l.Until == "" || l.By != "bob" || !l.Revocable {
					t.Errorf("%s is listed %+v", user, l)
				}
				said = append(said, strings.TrimSpace(l.Page+l.Folder+" "+l.Asleep))
			}
			if len(rows[space]) == 0 {
				said = append(said, "-")
			}
		}
		return strings.Join(said, ", ")
	}
	check := func(when string, want map[string]string) {
		t.Helper()
		for user, want := range want {
			if got := listed(user, "dev"); got != want {
				t.Errorf("%s, %q is listed of dev: %q, want %q", when, user, got, want)
			}
		}
	}
	all := "dev/p, dev/f/, dev/hidden noshare, dev/gone gone, dev/moved moving, dev/lost/ none"
	check("six links", map[string]string{"alice": all, "fred": all, "dana": ", , , , , ", "bob": "-", "rita": "-", "carol": "-", store.Visitor: "-", "": "-"})
	if got := listed("dana", "main", "dev", "nospace"); got != "main/p, , , , , , , -" {
		t.Errorf("an admin is listed of two spaces and none: %q", got)
	}
	if got := listed("alice", "main", "dev"); got != "-, "+all {
		t.Errorf("an owner of one of two spaces is listed: %q", got)
	}
	narrowed := access.AsUser("dana").WithSpaces([]string{"main"})
	if rows, err := cn.SpaceShares(t.Context(), narrowed, []string{"main", "dev"}); err != nil || len(rows["main"]) != 1 || len(rows["dev"]) > 0 {
		t.Errorf("an admin whose asking reaches main alone is listed %+v, %v", rows, err)
	}
	links, err := cn.Shares()
	if err == nil && shareMakeSaid(cn.RevokeShareOp(narrowed, "dev", links[0].ID)) != "404" {
		t.Error("an admin whose asking reaches main alone revokes a link of dev's")
	}
	for i := range links {
		links[i].Made = time.Now().Add(time.Hour)
	}
	kept, jsonErr := json.Marshal(links)
	if err := errors.Join(err, jsonErr, os.WriteFile(cn.StatePath("share-links"), kept, 0o600)); err != nil {
		t.Fatal(err)
	}
	check("the clock set back", map[string]string{"alice": "dev/p shut, dev/f/ shut, dev/hidden shut, dev/gone shut, dev/moved moving, dev/lost/ shut", "dana": ", , , , , "})
	shareShownDamaged(t, cn)
	check("damaged", map[string]string{"alice": "unread", "dana": "unread", "bob": "-", "rita": "-", store.Visitor: "-"})
	cn.Cfg.ShareLinks = false
	check("off", map[string]string{"alice": "-", "dana": "-"})
}

// What opens nothing is said of a folder's link as a stranger would find it:
// no page in it shows, or, where none does and something in it can't be read,
// that; with one that shows, nothing. So of a page that can't be read, never
// that it isn't for sharing. Whether a noshare tag is set or not.
func TestAFoldersShareLinkIsAsleepWhereNoPageShows(t *testing.T) {
	plaintest.Alone(t)
	cn := shareMakeWiki(t)
	cn.sharesMade.Limit = 1000
	accesstest.Users(t, cn.Access, "alice")
	accesstest.WriteSpace(t, cn.Access, "dev", "members = alice:owns\n")
	const tagged = "---\ntags: noshare\n---\n# X\n"
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, "dev", rel) }
	write := func(rel, text string) error { accesstest.WriteOnDisk(t, cn.Access, "dev/"+rel+".md", text); return nil }
	lock := func(rel string, mode os.FileMode) error {
		accesstest.LockFolder(t, cn.Access, "dev/"+rel, mode)
		return nil
	}
	cases := []struct {
		name           string       // of a folder, its page x in it, or of a page ("page…")
		then           func() error // what becomes of it
		want, untagged string       // with the tag noshare set, and with none
	}{
		{"gone", func() error { return errors.Join(os.Remove(at("gone/x.md")), os.Remove(at("gone"))) }, "none", "none"},
		{"empty", func() error { return os.Remove(at("empty/x.md")) }, "none", "none"},
		{"guide", func() error { return os.Rename(at("guide/x.md"), at("guide/agents.md")) }, "none", "none"},
		{"tagged", func() error { return write("tagged/x", tagged) }, "none", ""},
		{"sealed", func() error { return lock("sealed", 0) }, "unread", "unread"},
		{"closed", func() error { return errors.Join(os.Remove(at("closed/x.md")), lock("closed", 0o444)) }, "unread", "unread"},
		{"unread", func() error { return os.Chmod(at("unread/x.md"), 0) }, "unread", "unread"},
		{"below", func() error {
			return errors.Join(write("below/s/y", "# Y\n"), lock("below/s", 0), os.Remove(at("below/x.md")))
		}, "unread", "unread"},
		{"beside", func() error {
			return errors.Join(write("beside/s/y", "# Y\n"), lock("beside/s", 0), write("beside/x", tagged))
		}, "unread", ""},
		{"one", func() error { return write("one/a", tagged) }, "", ""},
		{"most", func() error {
			return errors.Join(write("most/a", "# A\n"), os.Chmod(at("most/a.md"), 0), write("most/s/y", "# Y\n"), lock("most/s", 0))
		}, "", ""},
		{"page", func() error { return errors.Join(os.Remove(at("page.md")), os.Symlink("page.md", at("page.md"))) }, "unread", "unread"},
		{"pageunread", func() error { return os.Chmod(at("pageunread.md"), 0) }, "unread", "unread"},
		{"pagegone", func() error { return os.Remove(at("pagegone.md")) }, "gone", "gone"},
	}
	for _, c := range cases {
		slug, folder := "dev/"+c.name+"/x", "/"
		if strings.HasPrefix(c.name, "page") {
			slug, folder = "dev/"+c.name, ""
		}
		accesstest.WriteOnDisk(t, cn.Access, slug+".md", "# X\n")
		if _, err := shareMakeAs(t, cn, "alice", "dev", "dev/"+c.name+folder, 7); err != nil {
			t.Fatal(c.name, err)
		}
		if err := c.then(); err != nil {
			t.Fatal(c.name, err)
		}
	}
	for _, tags := range [][]string{{"noshare"}, nil} {
		cn.Current.Store(noshareSwapTo(cn, nil, tags...))
		rows, err := cn.SpaceShares(t.Context(), access.AsUser("alice"), []string{"dev"})
		if err != nil || len(rows["dev"]) != len(cases) {
			t.Fatalf("%+v, %v", rows, err)
		}
		for i, c := range cases {
			want := c.want
			if tags == nil {
				want = c.untagged
			}
			if got := rows["dev"][i].Asleep; got != want {
				t.Errorf("%s, the tags %q: asleep %q, want %q", c.name, tags, got, want)
			}
		}
	}
}

// However many links lead to one page or folder, it is looked at once for the
// list, a folder to its first page that shows, and again for the next list.
func TestLinksToOneTargetAreLookedAtOnceOnSQLite(t *testing.T) {
	read, reads := new(func()), 0
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return shareOpenDuring{Store: s, during: read} })
	cn.Cfg.ShareLinks = true
	shareOpenSettled(t, cn)
	cn.Current.Store(noshareSwapTo(cn, nil))
	cn.Settings().Users["alice"].Role = people.RoleAdmin
	shareOpenSay(t, cn, "# Next\n")
	other := "# Other\n"
	accesstest.ByHand(t, cn.Access, "main/plans/other.md", &other)
	for range 3 {
		shareOpenLink(t, cn, "main/plans/next", false)
		shareOpenLink(t, cn, "main/plans", true)
	}
	var count func()
	count = func() { reads++; *read = count }
	*read = count
	for _, want := range []int{2, 4} {
		rows, err := cn.SpaceShares(t.Context(), access.AsUser("alice"), []string{"main"})
		if err != nil || len(rows["main"]) != 6 || reads != want {
			t.Errorf("%d reads, want %d: %+v, %v", reads, want, rows, err)
		}
	}
}
