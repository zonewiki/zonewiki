package pages

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
)

const proposalGuide = "main/wiki-guide"

// proposalPages: pages with a wiki's guide of that text ("": none) in git,
// the admins dana and erin and the editor alice; dana's assistant.
func proposalPages(t *testing.T, text string) (*Pages, access.Asker) {
	t.Helper()
	pg := testPages(t, nil)
	accesstest.Users(t, pg.Access, "alice", "dana", "erin")
	pg.Settings().Users["dana"].Role, pg.Settings().Users["erin"].Role = people.RoleAdmin, people.RoleAdmin
	storetest.GitOn(t, pg.Store)
	if text != "" {
		accesstest.Land(t, pg.Access, "erin", "Say it", map[string]string{proposalGuide + ".md": text})
	}
	dana := access.AsUser("dana")
	dana.ByToken = true
	return pg, dana
}

// propose: ProposeGuideOp of text appended, or whole, with the summary.
func propose(t *testing.T, pg *Pages, who access.Asker, slug, summary, text string, whole bool) (earlier Earlier, unchanged bool, err error) {
	t.Helper()
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		earlier, unchanged, err = pg.ProposeGuideOp(ph, who, slug, GuideChange{Summary: summary, Via: "Claude"}, whole, func(old string) (string, error) {
			if whole {
				return text, nil
			}
			return old + text, nil
		})
	})
	return earlier, unchanged, err
}

// proposed: propose, which must go through; the one proposal that waits.
func proposed(t *testing.T, pg *Pages, who access.Asker, summary, text string, whole bool, want Earlier) WaitingGuide {
	t.Helper()
	earlier, unchanged, err := propose(t, pg, who, proposalGuide, summary, text, whole)
	if err != nil || unchanged || earlier != want {
		t.Fatalf("proposing %q: earlier %v, unchanged %v, %v; want earlier %v", text, earlier, unchanged, err, want)
	}
	waiting := proposalsWaiting(t, pg, 1)
	return waiting[0]
}

// proposalsWaiting: what erin is shown, n proposals and none unread.
func proposalsWaiting(t *testing.T, pg *Pages, n int) []WaitingGuide {
	t.Helper()
	waiting, unread, err := pg.WaitingGuides(access.AsUser("erin"))
	if err != nil || len(unread) != 0 || len(waiting) != n {
		t.Fatalf("waiting: %+v, unread %+v, %v; want %d", waiting, unread, err, n)
	}
	return waiting
}

func confirmGuide(pg *Pages, who access.Asker, id string) (already bool, err error) {
	pg.WithPagesLocked(func(ph shared.PagesHeld) { _, already, err = pg.ConfirmGuideOp(ph, who, id) })
	return already, err
}

func dismissGuide(pg *Pages, who access.Asker, whose, slug, id string) (err error) {
	pg.WithPagesLocked(func(ph shared.PagesHeld) { err = pg.DismissGuideOp(ph, who, whose, slug, id) })
	return err
}

// refusedAs: err is a refusal of the kind k.
func refusedAs(err error, k refusal.Refusal) bool {
	rf, ok := refusal.RefusalOf(err)
	return ok && rf.Kind == k
}

// guideIs: the guide's text is want ("": no page), and the main space's
// newest version head.
func guideIs(t *testing.T, pg *Pages, when, want, head string) {
	t.Helper()
	text, there, err := pg.GuideText(proposalGuide)
	if err != nil || text != want || there != (want != "") {
		t.Errorf("%s: the guide reads %q, there %v, %v; want %q", when, text, there, err, want)
	}
	if now := storetest.HeadSHA(t, pg.Store, "main"); head != "" && now != head {
		t.Errorf("%s: a version was made", when)
	}
}

// An admin's assistant proposes changes of the guide, one built on the
// other, and nothing is written; an admin confirms them by the id shown, in
// one commit of their own that says whose assistant it was, and no
// assistant's; an id from before the last change, and one confirmed
// already, are refused.
func TestAGuidesProposalIsConfirmedAsShown(t *testing.T) {
	t.Parallel()
	pg, dana := proposalPages(t, "# Guide\n")
	head, erin := storetest.HeadSHA(t, pg.Store, "main"), access.AsUser("erin")
	first := proposed(t, pg, dana, "Say A (MCP)", "A\n", false, EarlierNone)
	p := proposed(t, pg, dana, "Say B", "B\n", false, EarlierKept)
	guideIs(t, pg, "proposed", "# Guide\n", head)
	if p.Text != "# Guide\nA\nB\n" || p.Base != "# Guide\n" || p.Now != p.Base || p.Refused != nil || p.Who != "dana" || p.New ||
		len(p.Changes) != 2 || p.Changes[0].Summary != "Say A (MCP)" || p.Changes[1].Via != "Claude" || p.ID == first.ID {
		t.Errorf("the proposal: %+v", p)
	}
	// What its assistant said of it names dana's own pages to her alone.
	said := GuideChange{Summary: "From ~/dana/home/diary", Source: "~/dana/home/plan"}
	if told := pg.GuideChangeTold(erin, p.Page, said); strings.Contains(told.Summary, "diary") || strings.Contains(told.Source, "plan") {
		t.Errorf("erin is told of dana's pages: %+v", told)
	}
	if told := pg.GuideChangeTold(access.AsUser("dana"), p.Page, said); told != said {
		t.Errorf("dana is told %+v", told)
	}
	if _, err := confirmGuide(pg, erin, first.ID); !refusedAs(err, refusal.RefusedNotFound) {
		t.Errorf("confirmed by the id it had before: %v", err)
	}
	guideIs(t, pg, "an old id", "# Guide\n", head)
	if already, err := confirmGuide(pg, erin, p.ID); err != nil || already {
		t.Fatalf("confirmed: already %v, %v", already, err)
	}
	guideIs(t, pg, "confirmed", "# Guide\nA\nB\n", "")
	log, err := pg.GitLog(pg.PagePathKey(proposalGuide), 1)
	if err != nil || len(log) != 1 || log[0].Author != "erin" || log[0].ByAssistant() ||
		log[0].Msg != "Update main/wiki-guide as the assistant of dana proposed: Say A (MCP); Say B" {
		t.Errorf("its commit: %+v, %v", log, err)
	}
	proposalsWaiting(t, pg, 0)
	if _, err := confirmGuide(pg, erin, p.ID); !refusedAs(err, refusal.RefusedNotFound) {
		t.Errorf("confirmed twice: %v", err)
	}
}

// What becomes of a change that waits when another is proposed: a whole
// text replaces it with its words; the page changed since, it is dropped;
// the page's own text leaves none; a change that fails leaves it as it was.
func TestAGuidesProposalTakesTheEarliersPlace(t *testing.T) {
	t.Parallel()
	pg, dana := proposalPages(t, "# Guide\n")
	proposed(t, pg, dana, "Say A", "A\n", false, EarlierNone)
	if p := proposed(t, pg, dana, "All new", "# New\n", true, EarlierReplaced); p.Text != "# New\n" || len(p.Changes) != 1 || p.Changes[0].Summary != "All new" {
		t.Errorf("replaced whole: %+v", p)
	}
	accesstest.Land(t, pg.Access, "erin", "Say more", map[string]string{proposalGuide + ".md": "# Guide\nmore\n"})
	p := proposed(t, pg, dana, "Say B", "B\n", false, EarlierOutdated)
	if p.Text != "# Guide\nmore\nB\n" || len(p.Changes) != 1 {
		t.Errorf("made from the page changed since: %+v", p)
	}
	no := errors.New("no such words")
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		if earlier, _, err := pg.ProposeGuideOp(ph, dana, proposalGuide, GuideChange{}, false, func(string) (string, error) { return "", no }); err != no || earlier != EarlierKept {
			t.Errorf("a change that fails: %v, %v", earlier, err)
		}
	})
	if left := proposalsWaiting(t, pg, 1)[0]; left.ID != p.ID {
		t.Errorf("a change that failed took the other's place: %+v", left)
	}
	if earlier, unchanged, err := propose(t, pg, dana, proposalGuide, "", "# Guide\nmore\n", true); err != nil || !unchanged || earlier != EarlierReplaced {
		t.Errorf("the page's own text: %v, %v, %v", earlier, unchanged, err)
	}
	proposalsWaiting(t, pg, 0)
}

// A guide that isn't there is proposed, built on and made by the yes; with
// none waiting, a change of a page that isn't there is refused.
func TestAGuideThatIsntThereIsProposed(t *testing.T) {
	t.Parallel()
	pg, dana := proposalPages(t, "")
	if _, _, err := propose(t, pg, dana, proposalGuide, "", "A\n", false); !refusedAs(err, refusal.RefusedNotFound) {
		t.Errorf("a change of no page: %v", err)
	}
	proposed(t, pg, dana, "", "# Guide\n", true, EarlierNone)
	p := proposed(t, pg, dana, "", "A\n", false, EarlierKept)
	guideIs(t, pg, "proposed", "", "")
	if !p.New || p.Refused != nil {
		t.Errorf("the proposal: %+v", p)
	}
	if _, err := confirmGuide(pg, access.AsUser("erin"), p.ID); err != nil {
		t.Fatal(err)
	}
	guideIs(t, pg, "confirmed", "# Guide\nA\n", "")
	if log, err := pg.GitLog(pg.PagePathKey(proposalGuide), 1); err != nil || len(log) != 1 || log[0].Msg != "Create main/wiki-guide as the assistant of dana proposed" {
		t.Errorf("its commit: %+v, %v", log, err)
	}

	p = proposed(t, pg, dana, "", "B\n", false, EarlierNone)
	accesstest.ByHand(t, pg.Access, proposalGuide+".md", nil)
	if _, err := confirmGuide(pg, access.AsUser("erin"), p.ID); !refusedAs(err, refusal.RefusedConflict) {
		t.Errorf("confirmed for a page gone since: %v", err)
	}
	guideIs(t, pg, "gone since", "", "")
}

// Confirm asks everything again: what changed since the proposal was made,
// or shown, is refused with its reason, which the page says too, nothing is
// written and the proposal stays.
func TestAGuidesProposalIsConfirmedOnlyAsItStands(t *testing.T) {
	t.Parallel()
	guide, grown := "# Guide\n", "# By hand\n"+strings.Repeat("x", guideProposalMost)
	for name, c := range map[string]struct {
		before func(pg *Pages)
		who    access.Asker
		kind   refusal.Refusal
		now    string // the page after
		told   bool   // the page that shows it gives the same reason
	}{
		"the page changed": {func(pg *Pages) {
			accesstest.ByHand(t, pg.Access, proposalGuide+".md", new("# By hand\n"))
		}, access.AsUser("erin"), refusal.RefusedConflict, "# By hand\n", true},
		"the page grown": {func(pg *Pages) {
			accesstest.ByHand(t, pg.Access, proposalGuide+".md", new(grown))
		}, access.AsUser("erin"), refusal.RefusedTooLarge, grown, true},
		"the proposer lowered":  {func(pg *Pages) { pg.Settings().Users["dana"].Role = people.RoleEditor }, access.AsUser("erin"), refusal.RefusedConflict, guide, true},
		"the proposer disabled": {func(pg *Pages) { pg.Settings().Users["dana"].Disabled = true }, access.AsUser("erin"), refusal.RefusedConflict, guide, true},
		"the proposer gone":     {func(pg *Pages) { delete(pg.Settings().Users, "dana") }, access.AsUser("erin"), refusal.RefusedConflict, guide, true},
		"an editor":             {func(*Pages) {}, access.AsUser("alice"), refusal.RefusedNotFound, guide, false},
		"an admin's assistant":  {func(*Pages) {}, access.Asker{Name: "erin", ByToken: true}, refusal.RefusedNotFound, guide, false},
	} {
		pg, dana := proposalPages(t, guide)
		p := proposed(t, pg, dana, "", "A\n", false, EarlierNone)
		c.before(pg)
		head := storetest.HeadSHA(t, pg.Store, "main")
		_, err := confirmGuide(pg, c.who, p.ID)
		if !refusedAs(err, c.kind) {
			t.Errorf("%s: %v; want a refusal of kind %v", name, err, c.kind)
		}
		guideIs(t, pg, name, c.now, head)
		left := proposalsWaiting(t, pg, 1)[0]
		if c.told && (left.Refused == nil || err == nil || left.Refused.Error() != err.Error()) || !c.told && left.Refused != nil {
			t.Errorf("%s: shown as %v, refused as %v", name, left.Refused, err)
		}
		if !c.told { // who may not confirm is told of none, and dismisses none
			if waiting, unread, err := pg.WaitingGuides(c.who); waiting != nil || unread != nil || err != nil {
				t.Errorf("%s is shown %v, %v, %v", name, waiting, unread, err)
			}
			if err := dismissGuide(pg, c.who, "dana", proposalGuide, p.ID); !refusedAs(err, refusal.RefusedNotFound) {
				t.Errorf("%s dismisses it: %v", name, err)
			}
			proposalsWaiting(t, pg, 1)
		}
	}
}

// A change of a folder's guide proposed for an owner whose account is gone
// from the settings, though the space's list still names them, can't be
// confirmed: in the main space, which everyone is in, as in a made one.
func TestAGuidesProposalOfAnOwnerWithoutAnAccount(t *testing.T) {
	t.Parallel()
	for slug, c := range map[string][3]string{
		"main/f/CLAUDE": {place.MainSpaceFile, "members = everyone, erin:owns, bob:owns\n", "# F\n"},
		"dev/a/AGENTS":  {"dev", "members = erin:owns, bob:owns\n", carriedText},
	} {
		pg, _ := carriedPages(t)
		accesstest.WriteSpace(t, pg.Access, c[0], c[1])
		if _, _, err := propose(t, pg, access.Asker{Name: "bob", ByToken: true}, slug, "", "more\n", false); err != nil {
			t.Fatal(err)
		}
		if w := proposalsWaiting(t, pg, 1)[0]; w.Refused != nil {
			t.Errorf("%s, before: %v", slug, w.Refused)
		}
		delete(pg.Settings().Users, "bob")
		w := proposalsWaiting(t, pg, 1)[0]
		if _, err := confirmGuide(pg, access.AsUser("erin"), w.ID); w.Refused == nil || !refusedAs(err, refusal.RefusedConflict) {
			t.Errorf("%s: shown as %v, confirmed: %v", slug, w.Refused, err)
		}
		if text, _, err := pg.GuideText(slug); err != nil || text != c[2] {
			t.Errorf("%s reads %q, %v", slug, text, err)
		}
	}
}

// A change by hand between Confirm's look at the page and its write is not
// written over: the proposal was made from text not yet in git, whose
// commit comes first, and the page is edited as that is made.
func TestConfirmingAGuideWritesOverNoChangeByHand(t *testing.T) {
	t.Parallel()
	pg, dana := proposalPages(t, "# Guide\n")
	accesstest.LandDraft(t, pg.Access, "erin", proposalGuide+".md", "# Guide, a draft\n")
	p := proposed(t, pg, dana, "", "A\n", false, EarlierNone)
	accesstest.EditOnNextCommit(t, pg.Access, pg.PagePathKey(proposalGuide), "# By hand\n")
	if _, err := confirmGuide(pg, access.AsUser("erin"), p.ID); !refusedAs(err, refusal.RefusedConflict) {
		t.Errorf("confirmed over a change by hand: %v", err)
	}
	guideIs(t, pg, "changed meanwhile", "# By hand\n", "")
	proposalsWaiting(t, pg, 1)
}

// A proposal whose text the page has already (a stop after the page was
// written) is shown as such, whatever became of its proposer, and the yes
// writes nothing and takes it away.
func TestAGuidesProposalThePageHasAlready(t *testing.T) {
	t.Parallel()
	pg, dana := proposalPages(t, "# Guide\n")
	p := proposed(t, pg, dana, "", "A\n", false, EarlierNone)
	accesstest.Land(t, pg.Access, "erin", "Say A", map[string]string{proposalGuide + ".md": p.Text})
	pg.Settings().Users["dana"].Role = people.RoleEditor
	if w := proposalsWaiting(t, pg, 1)[0]; !refusedAs(w.Refused, refusal.RefusedUnchanged) {
		t.Errorf("shown as %v", w.Refused)
	}
	head := storetest.HeadSHA(t, pg.Store, "main")
	if already, err := confirmGuide(pg, access.AsUser("erin"), p.ID); err != nil || !already {
		t.Errorf("confirmed: already %v, %v", already, err)
	}
	guideIs(t, pg, "confirmed", p.Text, head)
	proposalsWaiting(t, pg, 0)
}

// Who proposes is asked by the operation itself, and only the wiki's guide
// is proposed.
func TestOnlyAnAdminsAssistantProposesTheGuide(t *testing.T) {
	t.Parallel()
	pg, dana := proposalPages(t, "# Guide\n")
	alice, reads := access.AsUser("alice"), dana
	alice.ByToken, reads.ReadOnly = true, true
	for _, c := range []struct {
		who  access.Asker
		slug string
	}{{alice, proposalGuide}, {reads, proposalGuide}, {access.AsUser("dana"), proposalGuide}, {dana, "main/plans"}} {
		if _, _, err := propose(t, pg, c.who, c.slug, "", "A\n", true); !refusedAs(err, refusal.RefusedReadOnly) {
			t.Errorf("%+v proposes %s: %v", c.who, c.slug, err)
		}
	}
	if _, err := os.Stat(pg.guideProposalsDir()); !os.IsNotExist(err) {
		t.Errorf("something was kept: %v", err)
	}
}

// An admin must be shown all of a proposal: at most 256 KB of text, before
// and after, and nothing that is no text.
func TestAGuidesProposalIsOfASizeToShow(t *testing.T) {
	t.Parallel()
	most := strings.Repeat("x", 256<<10)
	pg, dana := proposalPages(t, most)
	proposed(t, pg, dana, "", "# Short\n", true, EarlierNone)
	proposed(t, pg, dana, "", most[1:]+"y", true, EarlierReplaced)
	for name, c := range map[string]struct {
		text string
		kind refusal.Refusal
	}{"too long": {most + "x", refusal.RefusedTooLarge}, "no text": {"\xff\n", refusal.RefusedInvalid}} {
		if _, _, err := propose(t, pg, dana, proposalGuide, "", c.text, true); !refusedAs(err, c.kind) || c.kind == refusal.RefusedTooLarge && !strings.Contains(err.Error(), "256 KB") {
			t.Errorf("%s: %v", name, err)
		}
	}
	accesstest.Land(t, pg.Access, "erin", "Say too much", map[string]string{proposalGuide + ".md": most + "x"})
	if _, _, err := propose(t, pg, dana, proposalGuide, "", "# Short\n", true); !refusedAs(err, refusal.RefusedTooLarge) {
		t.Errorf("made from too long a page: %v", err)
	}
	proposalsWaiting(t, pg, 1)
}

// A proposal that is broken, cut off or another's is an error to who
// proposes next, is said beside the others, can't be confirmed, and is
// dismissed by its user and page; a folder that can't be listed is an
// error, never none.
func TestAGuidesProposalThatCantBeReadIsNotNone(t *testing.T) {
	t.Parallel()
	pg, dana := proposalPages(t, "# Guide\n")
	erin := dana
	erin.Name = "erin"
	p := proposed(t, pg, dana, "", "A\n", false, EarlierNone)
	file, err := pg.guideProposalPath("dana", proposalGuide)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(file); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("kept as %v, %v; want it its owner's alone", fi, err)
	}
	whole, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := propose(t, pg, erin, proposalGuide, "", "C\n", false); err != nil {
		t.Fatal(err)
	}
	admin := access.AsUser("erin")
	for name, text := range map[string]string{
		"empty": "", "cut": string(whole[:len(whole)/2]), "no fields": "{}", "another's": strings.Replace(string(whole), `"who":"dana"`, `"who":"alice"`, 1),
	} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		waiting, unread, err := pg.WaitingGuides(admin)
		if err != nil || len(waiting) != 1 || waiting[0].Who != "erin" || len(unread) != 1 || unread[0] != (UnreadGuideProposal{"dana", proposalGuide}) {
			t.Errorf("%s: %+v, unread %+v, %v", name, waiting, unread, err)
		}
		if _, err := confirmGuide(pg, admin, p.ID); !refusedAs(err, refusal.RefusedNotFound) {
			t.Errorf("%s: confirmed: %v", name, err)
		}
		if _, _, err := propose(t, pg, dana, proposalGuide, "", "B\n", true); !refusedAs(err, refusal.RefusedConflict) {
			t.Errorf("%s: proposed over it: %v", name, err)
		}
		if err := dismissGuide(pg, admin, "dana", proposalGuide, p.ID); !refusedAs(err, refusal.RefusedNotFound) {
			t.Errorf("%s: dismissed by an id it doesn't show: %v", name, err)
		}
		if err := dismissGuide(pg, admin, "dana", proposalGuide, ""); err != nil {
			t.Errorf("%s: dismissed: %v", name, err)
		}
		proposalsWaiting(t, pg, 1)
	}
	guideIs(t, pg, "dismissed", "# Guide\n", "")

	if err := os.WriteFile(filepath.Join(pg.guideProposalsDir(), "frank"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := pg.WaitingGuides(admin); err == nil {
		t.Error("a user's folder that can't be listed reads as none waiting")
	}
	if err := os.RemoveAll(pg.guideProposalsDir()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pg.guideProposalsDir(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := pg.WaitingGuides(admin); err == nil {
		t.Error("a folder that can't be listed reads as none waiting")
	}
	if _, err := confirmGuide(pg, admin, p.ID); err == nil {
		t.Error("confirmed from a folder that can't be listed")
	}
}

// As many of a user's proposals wait as may: one more is refused, those
// that wait stay, and one of them can still be built on; another user's
// don't count.
func TestOnlySoManyGuidesProposalsWait(t *testing.T) {
	t.Parallel()
	pg, dana := proposalPages(t, "# Guide\n")
	p := proposed(t, pg, dana, "", "A\n", false, EarlierNone)
	for i := range guideProposalsWaiting - 1 { // of folders' guides, which aren't proposed yet
		file, err := pg.guideProposalPath("dana", fmt.Sprintf("main/f%d/AGENTS", i))
		if err != nil {
			t.Fatal(err)
		}
		if err := errors.Join(os.MkdirAll(filepath.Dir(file), 0o700), os.WriteFile(file, nil, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := propose(t, pg, dana, "main/AGENTS", "", "# Top\n", true); !refusedAs(err, refusal.RefusedConflict) || !strings.Contains(err.Error(), "20 changes") {
		t.Errorf("one more than may wait: %v", err)
	}
	if left, err := pg.guideProposal("dana", proposalGuide); err != nil || left == nil || left.ID != p.ID {
		t.Errorf("what waited: %+v, %v", left, err)
	}
	if earlier, _, err := propose(t, pg, dana, proposalGuide, "", "B\n", false); err != nil || earlier != EarlierKept {
		t.Errorf("built on with as many as may: %v, %v", earlier, err)
	}
	erin := dana
	erin.Name = "erin"
	if _, _, err := propose(t, pg, erin, "main/AGENTS", "", "# Top\n", true); err != nil {
		t.Errorf("another user's: %v", err)
	}
}

// Of a user's proposals those count that somebody can answer: a closed
// space's, shown to nobody and there again with the space, stop no other.
func TestProposalsOfAClosedSpaceStopNoOther(t *testing.T) {
	t.Parallel()
	pg, alice := carriedPages(t)
	pg.Settings().Users["alice"].Role = people.RoleAdmin
	for i := range guideProposalsWaiting {
		if _, _, err := propose(t, pg, alice, fmt.Sprintf("dev/n%d/AGENTS", i), "", "x\n", true); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, _, err := propose(t, pg, alice, proposalGuide, "", "A\n", false); !refusedAs(err, refusal.RefusedConflict) {
		t.Errorf("one more than may wait: %v", err)
	}
	accesstest.WriteSpace(t, pg.Access, "dev", "title = The devs\nmembers = alice:owns, bob:writes\nended = closed\n")
	if _, _, err := propose(t, pg, alice, proposalGuide, "", "A\n", false); err != nil {
		t.Errorf("with the space closed: %v", err)
	}
	if w, unread, err := pg.WaitingGuides(access.AsUser("alice")); err != nil || len(unread) != 0 || len(w) != 1 || w[0].Page != proposalGuide {
		t.Errorf("waiting: %+v, %v, %v", w, unread, err)
	}
}

// Two guides whose names differ in case alone have one place for a user's
// proposal: the second is refused, by the first's name, and the first stays,
// also where the second would propose nothing new.
func TestAProposalIsntDroppedForAGuideOfTheNameInOtherCase(t *testing.T) {
	t.Parallel()
	pg, alice := carriedPages(t)
	for _, rel := range []string{"dev/Sub/AGENTS.md", "dev/sub/AGENTS.md"} {
		accesstest.ByHand(t, pg.Access, rel, new("# Sub\n"))
	}
	if _, _, err := propose(t, pg, alice, "dev/Sub/AGENTS", "", "A\n", false); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"B\n", ""} {
		_, _, err := propose(t, pg, alice, "dev/sub/AGENTS", "", text, false)
		if !refusedAs(err, refusal.RefusedConflict) || !strings.Contains(err.Error(), "a change of dev/Sub/AGENTS waits") {
			t.Errorf("proposing %q for the other: %v", text, err)
		}
	}
	waiting, _, err := pg.WaitingGuides(access.AsUser("alice"))
	if err != nil || len(waiting) != 1 || waiting[0].Page != "dev/Sub/AGENTS" || waiting[0].Text != "# Sub\nA\n" {
		t.Errorf("waiting: %+v, %v", waiting, err)
	}
}

// A proposal keeps its latest changes and how many came before them, one of
// a file without that number too.
func TestAProposalKeepsItsLatestChanges(t *testing.T) {
	t.Parallel()
	pg, dana := proposalPages(t, "# Guide\n")
	for i := range guideChangesKept {
		if _, _, err := propose(t, pg, dana, proposalGuide, fmt.Sprint("say ", i), "A\n", false); err != nil {
			t.Fatal(i, err)
		}
	}
	p := proposalsWaiting(t, pg, 1)[0]
	file, err := pg.guideProposalPath("dana", proposalGuide)
	if err != nil {
		t.Fatal(err)
	}
	if kept, err := os.ReadFile(file); err != nil || strings.Contains(string(kept), `"older"`) || p.Older != 0 || len(p.Changes) != guideChangesKept {
		t.Errorf("as many as are kept: %d and %d older, %v", len(p.Changes), p.Older, err)
	}
	for range 2 {
		p = proposed(t, pg, dana, "last", "B\n", false, EarlierKept)
	}
	if len(p.Changes) != guideChangesKept || p.Older != 2 || p.Changes[0].Summary != "say 2" || p.Changes[guideChangesKept-1].Summary != "last" {
		t.Errorf("%d changes from %q and %d older", len(p.Changes), p.Changes[0].Summary, p.Older)
	}
	if p = proposed(t, pg, dana, "whole", "# New\n", true, EarlierReplaced); len(p.Changes) != 1 || p.Older != 0 {
		t.Errorf("replaced whole: %d changes and %d older", len(p.Changes), p.Older)
	}
}

// A proposal is dismissed by the id shown, never one that took its place,
// and no name leads out of the proposals' folder; a deleted user's go with
// them, and no other's.
func TestAGuidesProposalIsDismissedOrDropped(t *testing.T) {
	t.Parallel()
	pg, dana := proposalPages(t, "# Guide\n")
	erin, admin := dana, access.AsUser("erin")
	erin.Name = "erin"
	first := proposed(t, pg, dana, "", "A\n", false, EarlierNone)
	p := proposed(t, pg, dana, "", "B\n", false, EarlierKept)
	for _, c := range [][3]string{{"dana", proposalGuide, first.ID}, {"dana", proposalGuide, ""}, {"dana", "main/AGENTS", p.ID}, {"dana", "main/plans", ""}, {"dana", "../erin/main/wiki-guide", ""},
		{"../guide-proposals/dana", proposalGuide, ""}, {"", proposalGuide, ""}, {"alice", proposalGuide, ""}} {
		if err := dismissGuide(pg, admin, c[0], c[1], c[2]); !refusedAs(err, refusal.RefusedNotFound) {
			t.Errorf("dismissing %q: %v", c, err)
		}
	}
	// Each page's is its own.
	if earlier, _, err := propose(t, pg, dana, "main/AGENTS", "", "# Top\n", true); err != nil || earlier != EarlierNone {
		t.Fatalf("for another page: %v, %v", earlier, err)
	}
	if list := proposalsWaiting(t, pg, 2); list[0].Page != "main/AGENTS" || list[1].ID != p.ID {
		t.Errorf("of two pages: %+v", list)
	}
	if err := dismissGuide(pg, admin, "dana", "main/Wiki-Guide", p.ID); err != nil {
		t.Error(err)
	}
	if left := proposalsWaiting(t, pg, 1)[0]; left.Page != "main/AGENTS" {
		t.Errorf("left: %+v", left)
	}
	guideIs(t, pg, "dismissed", "# Guide\n", "")

	for _, who := range []access.Asker{dana, erin} {
		if _, _, err := propose(t, pg, who, proposalGuide, "", "A\n", false); err != nil {
			t.Fatal(err)
		}
	}
	pg.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, had := range []bool{true, false} { // again: none is left
			if got, err := pg.DropUserProposals(ph, "dana"); err != nil || got != had {
				t.Errorf("dropped: %v, %v; want %v", got, err, had)
			}
		}
		if _, err := pg.DropUserProposals(ph, ".."); err == nil {
			t.Error("dropped the folder above")
		}
	})
	if left := proposalsWaiting(t, pg, 1)[0]; left.Who != "erin" {
		t.Errorf("left: %+v", left)
	}
	if _, err := os.Stat(filepath.Dir(pg.guideProposalsDir())); err != nil {
		t.Error(err)
	}
}
