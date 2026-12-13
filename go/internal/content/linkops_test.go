package content

// Content's own tests of pointing a link at another page (LinkNewOp,
// RelinkOp) and of what a tag's rename is asked first (CheckTagRename):
// each says who may and who is refused, and that a refusal writes nothing.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/refusal"
)

// moveLinkPage writes a page at slug whose text links to [[target]]; its
// path.
func moveLinkPage(t *testing.T, cn *Content, slug, target string) string {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(slug+".md"))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("# Notes\n\nSee [["+target+"]].\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	return p
}

// A link to a new shared page, on one of alice's private pages or on a
// page of a space she writes in, points at the page in that folder; whoever
// doesn't see the page, reads its space alone, or asks for a page that
// would be no shared one, or is there already, is refused and the page is
// left as it was.
func TestLinkNewOpPointsALinkIntoItsPagesFolder(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	alice, bob, vera := access.AsUser("alice"), access.AsUser("bob"), access.AsUser("vera")
	own := moveLinkPage(t, cn, "spaces/~/alice/notes", "plan")
	dev := moveLinkPage(t, cn, "spaces/dev/notes", "plan")
	main := moveLinkPage(t, cn, "notes", "plan")
	writeTestPage(t, cn, "spaces/~/alice/there.md")
	moveLinkPage(t, cn, "spaces/~/alice/other", "there")
	before := map[string]string{own: fileText(t, own), dev: fileText(t, dev), main: fileText(t, main)}

	for _, c := range []struct {
		who       access.Asker
		on, slug  string
		kind      refusal.Refusal // 0: any refusal
		file      string
		whyRefuse string
	}{
		{bob, "spaces/~/alice/notes", "plan", refusal.RefusedNotFound, own, "bob doesn't see alice's private page"},
		{vera, "spaces/dev/notes", "plan", 0, dev, "vera reads dev alone"},
		{alice, "notes", "plan", refusal.RefusedNotFound, main, "the main space's page is a shared one"},
		{alice, "spaces/~/alice/notes", "spaces/dev/plan", 0, own, "spaces/dev/plan is no shared page"},
		{alice, "spaces/~/alice/other", "there", 0, "", "spaces/~/alice/there is there already"},
		{alice, "spaces/~/alice/missing", "plan", refusal.RefusedNotFound, "", "no page on"},
	} {
		target, err := cn.LinkNewOp(c.who, c.on, c.slug)
		if err == nil || (c.kind != 0 && !moveRefusedWith(err, c.kind)) {
			t.Errorf("%s: %q, %v; want refused (%s)", c.who.Name, target, err, c.whyRefuse)
		}
		if c.file != "" && fileText(t, c.file) != before[c.file] {
			t.Errorf("%s (%s): the page changed: %q", c.who.Name, c.whyRefuse, fileText(t, c.file))
		}
	}

	for _, c := range []struct {
		who      access.Asker
		on, want string
		file     string
	}{
		{alice, "spaces/~/alice/notes", "spaces/~/alice/plan", own},
		{alice, "spaces/dev/notes", "spaces/dev/plan", dev},
	} {
		target, err := cn.LinkNewOp(c.who, c.on, "plan")
		if err != nil || target != c.want {
			t.Fatalf("%s on %s: %q, %v; want %s", c.who.Name, c.on, target, err, c.want)
		}
		if got := fileText(t, c.file); !strings.Contains(got, "[["+c.want+"|plan]]") {
			t.Errorf("%s: the link isn't repointed: %q", c.on, got)
		}
		if _, err := os.Stat(filepath.Join(cn.Cfg.Data, filepath.FromSlash(c.want+".md"))); err == nil {
			t.Errorf("%s: the new page is made before its editor saves", c.want)
		}
	}
	// A page with no link to the slug is refused, unwritten.
	if _, err := cn.LinkNewOp(alice, "spaces/~/alice/there", "plan"); err == nil {
		t.Error("a page without a link to plan: not refused")
	}
	// Nor is a page of no space of its own, every user's guide that dana
	// writes as an admin: her private page would be one its readers miss.
	guide := moveLinkPage(t, cn, "wiki-guide", "plan")
	if target, err := cn.LinkNewOp(access.AsUser("dana"), "wiki-guide", "plan"); err == nil || fileText(t, guide) != "# Notes\n\nSee [[plan]].\n" {
		t.Errorf("dana on the guide: %q, %v, %q; want refused, unchanged", target, err, fileText(t, guide))
	}
	// Nor is one whose only link is from the top, with code in its words:
	// the page as it was, not a word of it masked (mdtext.MaskTopLinks).
	top := moveLinkPage(t, cn, "spaces/dev/top", "/plan|`p`")
	if _, err := cn.LinkNewOp(alice, "spaces/dev/top", "plan"); err == nil || fileText(t, top) != "# Notes\n\nSee [[/plan|`p`]].\n" {
		t.Errorf("a page linking [[/plan]] alone: %v, %q; want refused, unchanged", err, fileText(t, top))
	}
	// Nor one whose "[[plan|" is words before a link from the top, no link
	// itself (mdtext.WikilinkRE takes the inner one): left as it was.
	nest := moveLinkPage(t, cn, "spaces/dev/nest", "plan|[[/x]]")
	if _, err := cn.LinkNewOp(alice, "spaces/dev/nest", "plan"); err == nil || fileText(t, nest) != "# Notes\n\nSee [[plan|[[/x]]]].\n" {
		t.Errorf("a page whose [[plan| is words: %v, %q; want refused, unchanged", err, fileText(t, nest))
	}
}

// A missing page's link is pointed at a page of its name that the user
// sees elsewhere (the editor's Did you mean); a page of that name in a space
// they aren't in is never one to point at (it would tell them it's there),
// nor is a page that exists, nor a page they don't see.
func TestRelinkOpPointsOnlyAtAPageTheUserSees(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	writePages(t, cn, "spaces/dev/plan", "spaces/far/plan")
	own := moveLinkPage(t, cn, "spaces/~/alice/notes", "plan")
	was := fileText(t, own)
	alice := &Req{User: access.AsUser("alice")}

	for _, c := range []struct {
		rq           *Req
		on, slug, to string
		kind         refusal.Refusal
		why          string
	}{
		{alice, "spaces/~/alice/notes", "plan", "spaces/far/plan", 0, "alice isn't in far"},
		{alice, "spaces/~/alice/notes", "plan", "spaces/dev/nothere", 0, "no such page"},
		{alice, "spaces/~/alice/notes", "x", "spaces/dev/x", 0, "x is there: no missing page"},
		{&Req{User: access.AsUser("bob")}, "spaces/~/alice/notes", "plan", "spaces/far/plan", refusal.RefusedNotFound, "bob doesn't see alice's page"},
		{alice, "spaces/~/alice/gone", "plan", "spaces/dev/plan", refusal.RefusedNotFound, "no page on"},
	} {
		err := cn.RelinkOp(c.rq, c.on, c.slug, c.to)
		if err == nil || (c.kind != 0 && !moveRefusedWith(err, c.kind)) {
			t.Errorf("%s → %s: %v; want refused (%s)", c.slug, c.to, err, c.why)
		}
		if fileText(t, own) != was {
			t.Fatalf("%s → %s (%s): the page changed: %q", c.slug, c.to, c.why, fileText(t, own))
		}
	}
	// A page in a space alice isn't in is refused as a page that isn't
	// there is, in words and in kind (its status): the answer doesn't tell
	// her it's there.
	far := cn.RelinkOp(alice, "spaces/~/alice/notes", "plan", "spaces/far/plan")
	none := cn.RelinkOp(alice, "spaces/~/alice/notes", "plan", "spaces/dev/nothere")
	farRf, farOk := refusal.RefusalOf(far)
	noneRf, noneOk := refusal.RefusalOf(none)
	if !farOk || !noneOk || farRf.Kind != noneRf.Kind || strings.ReplaceAll(far.Error(), "spaces/far/plan", "T") != strings.ReplaceAll(none.Error(), "spaces/dev/nothere", "T") {
		t.Errorf("far's page: %v; a page that isn't there: %v", far, none)
	}
	// Who reads the page's space alone doesn't point its links: refused
	// as read-only at the write, not before it, and the page unwritten.
	dev := moveLinkPage(t, cn, "spaces/dev/notes", "plan")
	devWas := fileText(t, dev)
	if err := cn.RelinkOp(&Req{User: access.AsUser("vera")}, "spaces/dev/notes", "plan", "spaces/dev/plan"); !moveRefusedWith(err, refusal.RefusedReadOnly) || fileText(t, dev) != devWas {
		t.Errorf("vera, who reads dev alone: %v, %q", err, fileText(t, dev))
	}
	if err := cn.RelinkOp(alice, "spaces/~/alice/notes", "plan", "spaces/dev/plan"); err != nil {
		t.Fatal(err)
	}
	if got := fileText(t, own); !strings.Contains(got, "[[spaces/dev/plan|plan]]") {
		t.Errorf("the link isn't repointed: %q", got)
	}
}

// The pages of slug's last name the user sees, slug aside, by slug, at most
// limit: never one of a space they aren't in, nor in sharing mode a page
// not for sharing.
func TestSameNamePagesAreOnlyWhatTheUserSees(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	writePages(t, cn, "plan", "spaces/dev/plan", "spaces/far/plan", "spaces/~/alice/plan", "secret/plan", "spaces/dev/plans")
	for _, c := range []struct {
		user    string
		sharing bool
		limit   int
		want    string
	}{
		{"alice", false, 9, "secret/plan spaces/dev/plan spaces/~/alice/plan"},
		{"alice", true, 9, "spaces/dev/plan spaces/~/alice/plan"},
		{"alice", false, 1, "secret/plan"},
		{"bob", false, 9, "secret/plan spaces/far/plan"},
		{"erin", false, 9, "secret/plan"},
	} {
		rq := &Req{User: access.AsUser(c.user), Sharing: c.sharing}
		if got := strings.Join(cn.SameNamePages(rq, "plan", c.limit), " "); got != c.want {
			t.Errorf("%s (sharing %v, limit %d): %q, want %q", c.user, c.sharing, c.limit, got, c.want)
		}
	}
}

// moveTaggedTask: a task of user's tagged tags, in their private list own
// (private) or in the shared list team.
func moveTaggedTask(t *testing.T, cn *Content, user, title string, private bool, tags ...string) {
	t.Helper()
	data := jsonobj.Obj{}
	data.Set("title", title)
	data.Set("tags", tags)
	if private {
		data.Set("list", ownList(t, cn, user))
	} else {
		data.Set("list", teamList(t, cn, user))
	}
	if _, err := cn.CreateTask(access.AsUser(user), data, commitwords.TaskCreated.Say()); err != nil {
		t.Fatal(err)
	}
}

// A tag's rename is asked of what the user sees: their own private tag and
// a shared one go; another user's private tag is one that isn't there; a
// new name in use is refused unless they merge; a name that is empty or
// would end an embed's value is refused.
func TestCheckTagRenameGoesByWhatTheUserSees(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withUsers(t, cn, "alice", "bob")
	moveTaggedTask(t, cn, "alice", "Mine", true, "urgent")
	moveTaggedTask(t, cn, "alice", "Later", true, "soon")
	moveTaggedTask(t, cn, "bob", "Ours", false, "shared")
	alice, bob := access.AsUser("alice"), access.AsUser("bob")

	for _, c := range []struct {
		who            access.Asker
		tag, to, which string
	}{
		{alice, "urgent", "asap", "her own private tag"},
		{alice, "shared", "common", "a shared tag"},
		{bob, "shared", "common", "his shared tag"},
		{alice, "urgent", "soon", ""}, // merge, below
	} {
		merge := c.which == ""
		plan, err := cn.CheckTagRename(c.who, c.tag, c.to, merge)
		if err != nil || plan == nil || plan.Old != c.tag {
			t.Errorf("%s: %s → %s (%s): %v", c.who.Name, c.tag, c.to, c.which, err)
		}
	}
	for _, c := range []struct {
		who     access.Asker
		tag, to string
		kind    refusal.Refusal
		why     string
	}{
		{bob, "urgent", "asap", refusal.RefusedNotFound, "alice's private tag"},
		{alice, "nothing", "asap", refusal.RefusedNotFound, "a tag no one has"},
		{alice, "urgent", "soon", refusal.RefusedExists, "soon is in use, no merge"},
		{alice, "urgent", "", 0, "no new name"},
		{alice, "", "asap", 0, "no tag"},
		{alice, "urgent", "a,b", 0, "a comma ends an embed's value"},
		{alice, "urgent", "urgent", refusal.RefusedUnchanged, "the same name"},
	} {
		if plan, err := cn.CheckTagRename(c.who, c.tag, c.to, false); err == nil || (c.kind != 0 && !moveRefusedWith(err, c.kind)) {
			t.Errorf("%s: %s → %s (%s): %v, %v; want refused", c.who.Name, c.tag, c.to, c.why, plan, err)
		}
	}
	// What the check found on pages is told only where the user sees it.
	writePages(t, cn, "spaces/~/bob/list")
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "spaces/~/bob/list.md"), []byte("# L\n\n[[tasks: tag=shared]]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "board.md"), []byte("# B\n\n[[tasks: tag=shared]]\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	plan, err := cn.CheckTagRename(alice, "shared", "common", false)
	if err != nil {
		t.Fatal(err)
	}
	if got := plan.VisibleSlugs(cn, alice); !slices.Contains(got, "board") || slices.Contains(got, "spaces/~/bob/list") {
		t.Errorf("alice is told of %v: board, never bob's private page", got)
	}
}

// A rename keeps a link from the wiki's top one: [[/idea]] stays the shared
// page on purpose (mdtext.TopLink), bare links stay bare.
func TestRewritePageLinksKeepsALinkFromTheTop(t *testing.T) {
	t.Parallel()
	cn := moveWiki(t)
	text := "[[/idea|idea]], [[ /idea#s|x]], [[/idea]] and [[idea]]\n"
	want := "[[/ideas/new|idea]], [[/ideas/new#s|x]], [[/ideas/new]] and [[ideas/new]]\n"
	if got := cn.RewritePageLinks(text, "idea", "ideas/new", "notes", ""); got != want {
		t.Errorf("rename %q, want %q", got, want)
	}
}
