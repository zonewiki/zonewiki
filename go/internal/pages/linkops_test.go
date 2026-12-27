package pages

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// The new page's editor says whose it will be (LinksInSpace) for a page of
// the linking page's own space alone, to who may change that page; where
// the store can't say whether that one is there, not, and the log says why.
func TestLinksInSpaceGoesByWhoMayChangeTheLinkingPage(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	pg := movedAcrossWiki(t, map[string]string{"dev/notes": "[[idea]]\n", "main/notes": "[[idea]]\n"})
	accesstest.Groups(t, pg.Access, nil, "alice", "bob", "carol")
	accesstest.WriteSpace(t, pg.Access, "dev", "members = alice:owns, carol:reads\n")
	pageThereBlocked(t, pg, "a socket by its name", "dev/linking")
	for _, c := range []struct {
		who, on, slug string
		want          bool
		log, why      string
	}{
		{"alice", "dev/notes", "dev/idea", true, "", "dev's own page"},
		{"carol", "dev/notes", "dev/idea", false, "", "carol reads dev alone"},
		{"bob", "dev/notes", "dev/idea", false, "", "bob doesn't see dev"},
		{"alice", "dev/none", "dev/idea", false, "", "no page on"},
		{"alice", "dev/notes", "main/idea", false, "", "a shared page"},
		{"alice", "dev/notes", "~/alice/home/idea", false, "", "another space's page"},
		{"alice", "main/notes", "main/idea", false, "", "a link on a shared page"},
		{"alice", "", "dev/idea", false, "", "no linking page"},
		{"alice", "dev/linking", "dev/idea", false, "link new page: dev/linking couldn't be looked up", "a page the store can't look at"},
	} {
		var got bool
		said := plaintest.StderrOf(t, func() { got = pg.LinksInSpace(access.AsUser(c.who), c.on, c.slug) })
		if got != c.want || strings.Contains(said, "link new page: ") != (c.log != "") || !strings.Contains(said, c.log) {
			t.Errorf("%s: %v, want %v; the log: %q", c.why, got, c.want, said)
		}
	}
}

// A missing page's link is pointed at a page of its name that the user
// sees elsewhere (the editor's Did you mean); a page of that name in a space
// they aren't in is never one to point at (it would tell them it's there),
// nor is a page that exists, nor a page they don't see.
func TestRelinkOpPointsOnlyAtAPageTheUserSees(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.WritePages(t, cn.Access, layouttest.Space("dev", "plan"), layouttest.Space("far", "plan"))
	own := moveLinkPage(t, cn, layouttest.Own("alice", "notes"), "plan]], [[x")
	was := accesstest.File(t, cn.Access, own)
	alice := &shared.Req{User: access.AsUser("alice")}

	for _, c := range []struct {
		rq           *shared.Req
		on, slug, to string
		kind         refusal.Refusal
		why          string
	}{
		{alice, layouttest.Own("alice", "notes"), layouttest.Own("alice", "plan"), layouttest.Space("far", "plan"), 0, "alice isn't in far"},
		{alice, layouttest.Own("alice", "notes"), layouttest.Own("alice", "plan"), layouttest.Space("dev", "nothere"), 0, "no such page"},
		{alice, layouttest.Own("alice", "notes"), layouttest.Own("alice", "x"), layouttest.Space("dev", "x"), 0, "x is there: no missing page"},
		{&shared.Req{User: access.AsUser("bob")}, layouttest.Own("alice", "notes"), layouttest.Own("alice", "plan"), layouttest.Space("far", "plan"), refusal.RefusedNotFound, "bob doesn't see alice's page"},
		{alice, layouttest.Own("alice", "gone"), layouttest.Own("alice", "plan"), layouttest.Space("dev", "plan"), refusal.RefusedNotFound, "no page on"},
	} {
		err := cn.RelinkOp(ph, c.rq, c.on, c.slug, c.to)
		if err == nil || (c.kind != 0 && !storetest.RefusedWith(err, c.kind)) {
			t.Errorf("%s → %s: %v; want refused (%s)", c.slug, c.to, err, c.why)
		}
		if accesstest.File(t, cn.Access, own) != was {
			t.Fatalf("%s → %s (%s): the page changed: %q", c.slug, c.to, c.why, accesstest.File(t, cn.Access, own))
		}
	}
	// A page in a space alice isn't in is refused as a page that isn't
	// there is, in words and in kind (its status): the answer doesn't tell
	// her it's there.
	far := cn.RelinkOp(ph, alice, layouttest.Own("alice", "notes"), layouttest.Own("alice", "plan"), layouttest.Space("far", "plan"))
	none := cn.RelinkOp(ph, alice, layouttest.Own("alice", "notes"), layouttest.Own("alice", "plan"), layouttest.Space("dev", "nothere"))
	farRf, farOk := refusal.RefusalOf(far)
	noneRf, noneOk := refusal.RefusalOf(none)
	if !farOk || !noneOk || farRf.Kind != noneRf.Kind || strings.ReplaceAll(far.Error(), layouttest.Space("far", "plan"), "T") != strings.ReplaceAll(none.Error(), layouttest.Space("dev", "nothere"), "T") {
		t.Errorf("far's page: %v; a page that isn't there: %v", far, none)
	}
	// A page whose "[[plan|" is words before a link from the top, no link
	// itself (mdtext.WikilinkRE takes the inner one), is left as it was.
	nest := moveLinkPage(t, cn, layouttest.Own("alice", "nest"), "plan|[[/x]]")
	if err := cn.RelinkOp(ph, alice, layouttest.Own("alice", "nest"), layouttest.Own("alice", "plan"), layouttest.Space("dev", "plan")); err == nil || accesstest.File(t, cn.Access, nest) != "# Notes\n\nSee [[plan|[[/x]]]].\n" {
		t.Errorf("a page whose [[plan| is words: %v, %q; want refused, unchanged", err, accesstest.File(t, cn.Access, nest))
	}
	// One whose only link is from the top, with code in its words, is to
	// that page on purpose: refused saying so, the page as it was, not a
	// word of it masked (mdtext.MaskTopLinks).
	top := moveLinkPage(t, cn, layouttest.Space("dev", "top"), "/main/plan|`p`")
	if err := cn.RelinkOp(ph, alice, layouttest.Space("dev", "top"), "main/plan", layouttest.Space("dev", "plan")); err == nil || !strings.Contains(err.Error(), "by its full name") || accesstest.File(t, cn.Access, top) != "# Notes\n\nSee [[/main/plan|`p`]].\n" {
		t.Errorf("a page linking [[/main/plan]] alone: %v, %q; want refused, unchanged", err, accesstest.File(t, cn.Access, top))
	}
	// Who reads the page's space alone doesn't point its links: refused
	// as read-only at the write, not before it, and the page unwritten.
	dev := moveLinkPage(t, cn, layouttest.Space("dev", "notes"), "missing/plan")
	devWas := accesstest.File(t, cn.Access, dev)
	if err := cn.RelinkOp(ph, &shared.Req{User: access.AsUser("vera")}, layouttest.Space("dev", "notes"), layouttest.Space("dev", "missing", "plan"), layouttest.Space("dev", "plan")); !storetest.RefusedWith(err, refusal.RefusedReadOnly) || accesstest.File(t, cn.Access, dev) != devWas {
		t.Errorf("vera, who reads dev alone: %v, %q", err, accesstest.File(t, cn.Access, dev))
	}
	if err := cn.RelinkOp(ph, alice, layouttest.Own("alice", "notes"), layouttest.Own("alice", "plan"), layouttest.Space("dev", "plan")); err != nil {
		t.Fatal(err)
	}
	if got := accesstest.File(t, cn.Access, own); !strings.Contains(got, "[[/dev/plan|plan]]") {
		t.Errorf("the link isn't repointed: %q", got)
	}
}

// The pages of slug's last name the user sees, slug aside, by slug, at most
// limit: never one of a space they aren't in, nor in sharing mode a page
// not for sharing.
func TestSameNamePagesAreOnlyWhatTheUserSees(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	accesstest.WritePages(t, cn.Access, "main/plan", layouttest.Space("dev", "plan"), layouttest.Space("far", "plan"), layouttest.Own("alice", "plan"), "main/secret/plan", layouttest.Space("dev", "plans"))
	for _, c := range []struct {
		user    string
		sharing bool
		limit   int
		want    string
	}{
		{"alice", false, 9, layouttest.Space("dev", "plan") + " main/secret/plan " + layouttest.Own("alice", "plan")},
		{"alice", true, 9, layouttest.Space("dev", "plan") + " " + layouttest.Own("alice", "plan")},
		{"alice", false, 1, layouttest.Space("dev", "plan")},
		{"bob", false, 9, layouttest.Space("far", "plan") + " main/secret/plan"},
		{"erin", false, 9, "main/secret/plan"},
	} {
		rq := &shared.Req{User: access.AsUser(c.user), Sharing: c.sharing}
		if got := strings.Join(cn.SameNamePages(rq, "main/plan", c.limit), " "); got != c.want {
			t.Errorf("%s (sharing %v, limit %d): %q, want %q", c.user, c.sharing, c.limit, got, c.want)
		}
	}
}

// A rename keeps a link from the wiki's top one: [[/main/idea]] stays the
// main space's page on purpose (mdtext.TopLink), bare links stay bare.
func TestRewritePageLinksKeepsALinkFromTheTop(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	text := "[[/main/idea|idea]], [[ /main/idea#s|x]], [[/main/idea]] and [[idea]]\n"
	want := "[[/main/ideas/new|idea]], [[/main/ideas/new#s|x]], [[/main/ideas/new]] and [[ideas/new]]\n"
	if got := cn.RewritePageLinks(text, "main/idea", "main/ideas/new", "main/notes", ""); got != want {
		t.Errorf("rename %q, want %q", got, want)
	}
}
