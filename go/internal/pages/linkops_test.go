package pages

import (
	"os"
	"path"
	"path/filepath"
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

// linkSharedWiki: dev/notes links to the missing [[idea]]; alice writes in
// dev, carol reads it alone, bob doesn't see it; all three write in main.
func linkSharedWiki(t *testing.T) (*Pages, func() string) {
	t.Helper()
	pg := movedAcrossWiki(t, map[string]string{"dev/notes": linkSharedText, "dev/there": "# There\n", "main/taken": "# Taken\n"})
	accesstest.Groups(t, pg.Access, nil, "alice", "bob", "carol")
	accesstest.WriteSpace(t, pg.Access, "dev", "members = alice:owns, carol:reads\n")
	return pg, func() string { return accesstest.File(t, pg.Access, filepath.Join(pg.Cfg.Data, "dev", "notes.md")) }
}

const linkSharedText = "# N\n\n[[Idea]] [[idea|that]] [[x]] [[taken]] [[there]] [[gone]]\n"

// Make it shared instead: every link to the missing page of its own space
// points at the shared page, in one commit of that space, which names no
// page of main; main's history has none. And back (Make it a page of
// @dev): a bare link leads there already, nothing written; one from the
// top, as the first way wrote it, is to the shared page on purpose.
func TestLinkNewOpPointsABareLinkAtTheSharedPage(t *testing.T) {
	t.Parallel()
	pg, notes := linkSharedWiki(t)
	ph, alice := sharedtest.HoldPages(t, pg), access.AsUser("alice")
	mainLog, devLog := movedLinksSaidLog(t, pg, "main"), movedLinksSaidLog(t, pg, "dev")
	if target, err := pg.LinkNewOp(ph, alice, "dev/notes", "dev/idea"); err != nil || target != "main/idea" {
		t.Fatalf("%q, %v; want main/idea", target, err)
	}
	if got, want := notes(), "# N\n\n[[/main/idea|Idea]] [[/main/idea|that]] [[x]] [[taken]] [[there]] [[gone]]\n"; got != want {
		t.Errorf("the links: %q, want %q", got, want)
	}
	if got := movedLinksSaidLog(t, pg, "main"); got != mainLog {
		t.Errorf("main's history: %q, was %q", got, mainLog)
	}
	added := strings.TrimSuffix(movedLinksSaidLog(t, pg, "dev"), devLog)
	if strings.Count(added, "\x00") != 1 || strings.Contains(added, "main") {
		t.Errorf("dev's new commits: %q; want one, naming no page of main", added)
	}
	was := notes()
	if target, err := pg.LinkNewOp(ph, alice, "dev/notes", "main/idea"); err == nil || notes() != was {
		t.Errorf("back by a link from the top: %q, %q; want refused, unchanged", target, notes())
	}
	if target, err := pg.LinkNewOp(ph, alice, "dev/notes", "main/gone"); err != nil || target != "dev/gone" || notes() != was {
		t.Errorf("back by a bare link: %q, %v, %q; want dev/gone, unchanged", target, err, notes())
	}
}

// Make it shared instead points a link that names the page of its space
// from the top too: only the shared page is named so on purpose.
func TestLinkNewOpPointsATopLinkIntoTheSpaceAtTheSharedPage(t *testing.T) {
	t.Parallel()
	pg := movedAcrossWiki(t, map[string]string{"dev/notes": "# N\n\n[[/dev/idea|x]] [[Idea]] [[/main/plan]] `[[/dev/idea]]`\n", "dev/top": "# T\n\n[[/dev/idea|x]]\n"})
	accesstest.Groups(t, pg.Access, nil, "alice")
	accesstest.WriteSpace(t, pg.Access, "dev", "members = alice:owns\n")
	ph := sharedtest.HoldPages(t, pg)
	for on, want := range map[string]string{
		"dev/notes": "# N\n\n[[/main/idea|x]] [[/main/idea|Idea]] [[/main/plan]] `[[/dev/idea]]`\n",
		"dev/top":   "# T\n\n[[/main/idea|x]]\n",
	} {
		target, err := pg.LinkNewOp(ph, access.AsUser("alice"), on, "dev/idea")
		if got := accesstest.Text(pg.Access, on+".md"); err != nil || target != "main/idea" || got != want {
			t.Errorf("%s: %q, %v, %q; want %q", on, target, err, got, want)
		}
	}
}

// Make it a page of @dev is offered (LinkNewPoints) just where LinkNewOp
// has a link to go by: a bare one, leading there already, never one from
// the top alone, whose refusal says that it stays, nor none.
func TestLinkNewPointsAsLinkNewOpDoes(t *testing.T) {
	t.Parallel()
	pg := movedAcrossWiki(t, map[string]string{"dev/bare": "[[idea]]\n", "dev/top": "[[/main/idea]]\n", "dev/both": "[[/main/idea]] [[idea]]\n",
		"dev/none": "[[x]] `[[idea]]`\n"})
	accesstest.Groups(t, pg.Access, nil, "alice")
	accesstest.WriteSpace(t, pg.Access, "dev", "members = alice:owns\n")
	ph, alice := sharedtest.HoldPages(t, pg), access.AsUser("alice")
	for on, says := range map[string]string{"dev/bare": "", "dev/both": "", "dev/top": "by its full name", "dev/none": "has no link to"} {
		_, err := pg.LinkNewOp(ph, alice, on, "main/idea")
		if (err == nil) != (says == "") || err != nil && !strings.Contains(err.Error(), says) {
			t.Errorf("%s: %v; want %q", on, err, says)
		}
		if got := pg.LinkNewPoints(on, "main/idea", "dev/idea"); got != (says == "") {
			t.Errorf("%s: offered %v, the click answers %v", on, got, err)
		}
	}
	if pg.LinkNewPoints("dev/gone", "main/idea", "dev/idea") {
		t.Error("offered for a page that isn't there")
	}
}

// A page the store can't look at, the linking one or either new one, is no
// page to make shared; the log says which and why, the refusal doesn't.
func TestLinkSharedTargetLogsAPageItCouldntLookAt(t *testing.T) {
	storeOnDiskOnly(t, "an entry the disk can't show (no permission, a link loop, a socket)")
	for _, blocked := range []string{"dev/linking", "dev/idea", "main/idea"} {
		pg, _ := linkSharedWiki(t)
		on := "dev/notes"
		if blocked == "dev/linking" {
			on = blocked
		}
		pageThereBlocked(t, pg, "a socket by its name", blocked)
		var target string
		var err error
		said := plaintest.StderrOf(t, func() { target, err = pg.LinkSharedTarget(access.AsUser("alice"), on, "dev/idea") })
		if err == nil || target != "" || strings.Contains(err.Error(), "no file") {
			t.Errorf("%s: %q, %v; want refused, in its own words", blocked, target, err)
		}
		if !strings.Contains(said, "link new page: "+blocked+" couldn't be looked up") {
			t.Errorf("%s: the log: %q", blocked, said)
		}
	}
	pg, _ := linkSharedWiki(t)
	if said := plaintest.StderrOf(t, func() { _, _ = pg.LinkSharedTarget(access.AsUser("alice"), "dev/notes", "dev/taken") }); said != "" {
		t.Errorf("a shared page there already is logged: %q", said)
	}
}

// No link is pointed at a shared page by who may not change its page, nor
// where either page is there, or none by the name is linked.
func TestLinkNewOpLeavesALinkItMayNotShare(t *testing.T) {
	t.Parallel()
	pg, notes := linkSharedWiki(t)
	ph := sharedtest.HoldPages(t, pg)
	devLog := movedLinksSaidLog(t, pg, "dev")
	for _, c := range []struct{ who, on, slug, why string }{
		{"carol", "dev/notes", "dev/idea", "carol reads dev alone"},
		{"bob", "dev/notes", "dev/idea", "bob doesn't see dev"},
		{"alice", "dev/none", "dev/idea", "no page on"},
		{"alice", "dev/notes", "dev/there", "dev/there is there"},
		{"alice", "dev/notes", "dev/taken", "main/taken is there"},
		{"alice", "dev/notes", "dev/unlinked", "no link to it"},
		{"alice", "dev/notes", "~/alice/home/idea", "another space's page"},
	} {
		if target, err := pg.LinkNewOp(ph, access.AsUser(c.who), c.on, c.slug); err == nil {
			t.Errorf("%s: %q, want refused", c.why, target)
		}
	}
	if got := notes(); got != linkSharedText || movedLinksSaidLog(t, pg, "dev") != devLog {
		t.Errorf("dev/notes changed: %q", got)
	}
}

// A link to a new shared page by its address (/page/main/plan: a bare
// [[plan]] names a page of the linking page's own space), on one of
// alice's private pages or on a page of a space she writes in, points at
// the page in that folder; whoever doesn't see the page, reads its space
// alone, or asks for a page that would be no shared one, or is there
// already, is refused and the page is left as it was.
func TestLinkNewOpPointsALinkIntoItsPagesFolder(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice, bob, vera := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("vera")
	own := linkOpsHrefPage(t, cn, layouttest.Own("alice", "notes"), "main/plan")
	dev := linkOpsHrefPage(t, cn, layouttest.Space("dev", "notes"), "main/plan")
	main := moveLinkPage(t, cn, "main/notes", "plan")
	accesstest.WritePage(t, cn.Access, layouttest.Own("alice", "there.md"))
	moveLinkPage(t, cn, layouttest.Own("alice", "other"), "there")
	before := map[string]string{own: accesstest.File(t, cn.Access, own), dev: accesstest.File(t, cn.Access, dev), main: accesstest.File(t, cn.Access, main)}

	for _, c := range []struct {
		who       access.Asker
		on, slug  string
		kind      refusal.Refusal // 0: any refusal
		file      string
		whyRefuse string
	}{
		{bob, layouttest.Own("alice", "notes"), "main/plan", refusal.RefusedNotFound, own, "bob doesn't see alice's private page"},
		{vera, layouttest.Space("dev", "notes"), "main/plan", 0, dev, "vera reads dev alone"},
		{alice, "main/notes", "main/plan", refusal.RefusedNotFound, main, "the main space's page is a shared one"},
		{alice, layouttest.Own("alice", "notes"), layouttest.Space("dev", "plan"), 0, own, "dev/plan is no shared page"},
		{alice, layouttest.Own("alice", "other"), "there", 0, "", "~/alice/home/there is there already"},
		{alice, layouttest.Own("alice", "missing"), "plan", refusal.RefusedNotFound, "", "no page on"},
	} {
		target, err := cn.LinkNewOp(ph, c.who, c.on, c.slug)
		if err == nil || (c.kind != 0 && !storetest.RefusedWith(err, c.kind)) {
			t.Errorf("%s: %q, %v; want refused (%s)", c.who.Name, target, err, c.whyRefuse)
		}
		if c.file != "" && accesstest.File(t, cn.Access, c.file) != before[c.file] {
			t.Errorf("%s (%s): the page changed: %q", c.who.Name, c.whyRefuse, accesstest.File(t, cn.Access, c.file))
		}
	}

	for _, c := range []struct {
		who      access.Asker
		on, want string
		file     string
	}{
		{alice, layouttest.Own("alice", "notes"), layouttest.Own("alice", "plan"), own},
		{alice, layouttest.Space("dev", "notes"), layouttest.Space("dev", "plan"), dev},
	} {
		// One from the top stays, refused; a bare link names the page of its
		// own space already: that page is the one to make, the link as it is.
		onTop, onBare := path.Dir(c.on)+"/ontop", path.Dir(c.on)+"/bare"
		topFile, bareFile := moveLinkPage(t, cn, onTop, "/main/plan"), moveLinkPage(t, cn, onBare, "plan")
		if target, err := cn.LinkNewOp(ph, c.who, onTop, "main/plan"); err == nil || accesstest.File(t, cn.Access, topFile) != "# Notes\n\nSee [[/main/plan]].\n" {
			t.Errorf("%s on %s, linked from the top: %q, %q; want refused, unchanged", c.who.Name, onTop, target, accesstest.File(t, cn.Access, topFile))
		}
		if target, err := cn.LinkNewOp(ph, c.who, onBare, "main/plan"); err != nil || target != c.want {
			t.Fatalf("%s on %s: %q, %v; want %s", c.who.Name, onBare, target, err, c.want)
		}
		if got := accesstest.File(t, cn.Access, bareFile); got != "# Notes\n\nSee [[plan]].\n" {
			t.Errorf("%s: the link changed: %q", onBare, got)
		}
		target, err := cn.LinkNewOp(ph, c.who, c.on, "main/plan")
		if err != nil || target != c.want {
			t.Fatalf("%s on %s: %q, %v; want %s", c.who.Name, c.on, target, err, c.want)
		}
		if got := accesstest.File(t, cn.Access, c.file); got != "# Notes\n\nSee [plan](/page/"+c.want+").\n" {
			t.Errorf("%s: the link isn't repointed: %q", c.on, got)
		}
		if _, err := os.Stat(filepath.Join(cn.Cfg.Data, filepath.FromSlash(c.want+".md"))); err == nil || accesstest.Has(cn.Access, filepath.Join(cn.Cfg.Data, filepath.FromSlash(c.want+".md"))) {
			t.Errorf("%s: the new page is made before its editor saves", c.want)
		}
	}
	// A page with no link to the slug is refused, unwritten.
	if _, err := cn.LinkNewOp(ph, alice, layouttest.Own("alice", "there"), "main/plan"); err == nil {
		t.Error("a page without a link to plan: not refused")
	}
	// Nor is a page of no space of its own, every user's guide that dana
	// writes as an admin: her private page would be one its readers miss.
	guide := linkOpsHrefPage(t, cn, "main/wiki-guide", "main/plan")
	if target, err := cn.LinkNewOp(ph, access.AsUser("dana"), "main/wiki-guide", "main/plan"); err == nil || accesstest.File(t, cn.Access, guide) != "# Notes\n\nSee [plan](/page/main/plan).\n" {
		t.Errorf("dana on the guide: %q, %v, %q; want refused, unchanged", target, err, accesstest.File(t, cn.Access, guide))
	}
	// Nor is one whose only link is from the top, with code in its words:
	// the page as it was, not a word of it masked (mdtext.MaskTopLinks).
	top := moveLinkPage(t, cn, layouttest.Space("dev", "top"), "/main/plan|`p`")
	if _, err := cn.LinkNewOp(ph, alice, layouttest.Space("dev", "top"), "main/plan"); err == nil || accesstest.File(t, cn.Access, top) != "# Notes\n\nSee [[/main/plan|`p`]].\n" {
		t.Errorf("a page linking [[/main/plan]] alone: %v, %q; want refused, unchanged", err, accesstest.File(t, cn.Access, top))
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

// linkOpsHrefPage: moveLinkPage, its link a markdown one to the address
// of the page target.
func linkOpsHrefPage(t *testing.T, cn *Pages, slug, target string) string {
	t.Helper()
	accesstest.ByHand(t, cn.Access, slug+".md", storeText("# Notes\n\nSee [plan](/page/"+target+").\n"))
	return filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md"))
}
