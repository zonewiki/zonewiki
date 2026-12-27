package pages

import (
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
)

// noshareSwapTo: other settings than those in effect, which name these
// folders and tags as not for sharing; not in effect yet.
func noshareSwapTo(cn *Pages, folders []string, tags ...string) *people.Settings {
	s := *cn.Settings()
	s.NoshareFolder, s.NoshareTags = folders, map[string]bool{}
	for _, t := range tags {
		s.NoshareTags[t] = true
	}
	return &s
}

// A page the settings before hid by its folder and the new ones hide by
// its tag is hidden to a question that took the settings before the
// swap: it is judged by that one set, not by the new folders and the old
// tags, which both let it through.
func TestANoshareQuestionAcrossASwapIsJudgedByOneSet(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/y/p": "---\ntags: x\n---\n# P\n"})
	before, after := noshareSwapTo(cn, []string{"main/y/"}), noshareSwapTo(cn, nil, "x")
	cn.Current.Store(after) // the question took before, then the swap came
	if !cn.noshareIn(before, cn.PageStore(), "main/y/p") {
		t.Error("shown, though the settings before and after both hide it")
	}
	if !cn.IsNoshare("main/y/p") {
		t.Error("shown under the new settings")
	}
}

// An answer kept under settings since replaced is not given under the
// new ones, whichever way it changes, with nothing told to forget it.
func TestNoAnswerOfOldSettingsIsGivenUnderNewOnes(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "---\ntags: x\n---\n# A\n", "main/b": "---\ntags: y\n---\n# B\n"})
	cn.Current.Store(noshareSwapTo(cn, nil, "x"))
	if a, b := cn.IsNoshare("main/a"), cn.IsNoshare("main/b"); !a || b {
		t.Fatalf("under #x: a %v, b %v", a, b)
	}
	cn.Current.Store(noshareSwapTo(cn, nil, "y"))
	if a, b := cn.IsNoshare("main/a"), cn.IsNoshare("main/b"); a || !b {
		t.Errorf("under #y: a hidden %v, b hidden %v; want b alone", a, b)
	}
}

// A question under older settings than those in effect neither gets the
// answers kept under the new ones nor touches them.
func TestAQuestionUnderOlderSettingsLeavesTheKeptAnswersAlone(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "---\ntags: x\n---\n# A\n", "main/b": "---\ntags: x\n---\n# B\n"})
	before, after := noshareSwapTo(cn, nil, "x"), noshareSwapTo(cn, nil, "other")
	cn.Current.Store(after)
	if cn.IsNoshare("main/a") {
		t.Fatal("a hidden by a tag the settings don't name")
	}
	for _, slug := range []string{"main/a", "main/b"} {
		if !cn.noshareIn(before, cn.PageStore(), slug) {
			t.Errorf("%s for sharing under the settings before, which name its tag", slug)
		}
	}
	if e, kept := cn.NoshareCache["main/a"]; !kept || e.Hidden || len(cn.NoshareCache) != 1 {
		t.Errorf("kept under the new settings: %+v, want a alone, for sharing", cn.NoshareCache)
	}
}

// Settings swapped while a page is read, and back again before its answer
// is kept: the answers kept meanwhile are the other set's, and this one
// isn't put among them.
func TestAnAnswerIsNotKeptAmongAnotherSetsAnswers(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "---\ntags: x\n---\n# A\n", "main/b": "# B\n"})
	one, other := noshareSwapTo(cn, nil, "y"), noshareSwapTo(cn, nil, "x")
	cn.Current.Store(one)
	reads := metaStampSwapReads{Pages: cn.PageStore(), during: func() {
		cn.Current.Store(other)
		cn.IsNoshare("main/b")
		cn.Current.Store(one)
	}}
	if cn.noshareIn(one, reads, "main/a") {
		t.Fatal("a hidden by a tag its settings don't name")
	}
	cn.Current.Store(other)
	if !cn.IsNoshare("main/a") {
		t.Error("a's answer under the one set is given under the other, which names its tag")
	}
}

// Every page asked under one set is kept, not the last alone: the answers
// go when the settings do, not at each question.
func TestTheAnswersOfOneSetAreAllKept(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "---\ntags: x\n---\n# A\n", "main/b": "# B\n"})
	cn.Current.Store(noshareSwapTo(cn, nil, "x"))
	cn.IsNoshare("main/a")
	cn.IsNoshare("main/b")
	if a, b := cn.NoshareCache["main/a"], cn.NoshareCache["main/b"]; len(cn.NoshareCache) != 2 || !a.Hidden || b.Hidden {
		t.Errorf("kept %+v, want a hidden and b for sharing", cn.NoshareCache)
	}
}

// noshareSwapPair: two sets that both hide main/p from bob in sharing
// mode, each its own way: under in he is in the main space, whose folder
// is not for sharing; under out his account is disabled, and every page
// is for sharing.
func noshareSwapPair(cn *Pages) (in, out *people.Settings) {
	in, out = noshareSwapTo(cn, []string{"main/"}), noshareSwapTo(cn, nil)
	in.Users = map[string]*people.User{"bob": {Name: "bob", Role: people.RoleEditor}}
	out.Users = map[string]*people.User{"bob": {Name: "bob", Role: people.RoleEditor, Disabled: true}}
	return in, out
}

// Whether a page is shown is one question of one set, at the doors that
// list pages (HiddenPage) and that read the history (ShownAt): asked
// under one set while the other is in effect, a page both hide is hidden,
// never seen by the one and for sharing by the other.
func TestADoorAsksWhoSeesAndNoshareOfOneSet(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/p": "# P\n"})
	in, out := noshareSwapPair(cn)
	for name, c := range map[string]struct{ under, now *people.Settings }{"asked before the swap": {in, out}, "asked under the new set": {out, in}} {
		cn.Current.Store(c.now)
		bob := access.AsUser("bob")
		bob.Under = c.under
		if !cn.HiddenPage(&shared.Req{User: bob, Sharing: true}, "main/p") {
			t.Errorf("%s: HiddenPage shows p", name)
		}
		if cn.ShownAt(cn.PastSeer(bob), true)("", "main/p.md") {
			t.Errorf("%s: ShownAt shows p", name)
		}
	}
}

// Settings swapped inside the question, between its set taken and who
// sees the page asked (whose place is read of the settings in effect): it
// is asked again, whole, of the new ones.
func TestAPageIsAskedAgainWhenTheSettingsAreSwappedMeanwhile(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/p": "# P\n"})
	in, out := noshareSwapPair(cn)
	bob := access.AsUser("bob")
	for name, c := range map[string]struct {
		from, to *people.Settings
		seen     bool
	}{"in": {out, in, true}, "out": {in, out, false}} {
		cn.Current.Store(c.from)
		seen, hidden := cn.ShownTo(bob, true, "main/p", func() bool {
			cn.Current.Store(c.to)
			return cn.CanSee(bob, "main/p")
		})
		if seen != c.seen || seen && !hidden {
			t.Errorf("swapped %s: seen %v, hidden %v; want seen %v, and then hidden", name, seen, hidden, c.seen)
		}
	}
}

// oneSetSwapsAfter: shown, which puts the settings to in effect once, after
// it first answered for one of rels: a swap between two files of a commit.
// swapped tells that it did.
func oneSetSwapsAfter(cn *Pages, to *people.Settings, shown func(sha, path string) bool, rels ...string) (swaps func(sha, path string) bool, swapped *bool) {
	swapped = new(bool)
	return func(sha, path string) bool {
		seen := shown(sha, path)
		if !*swapped && slices.Contains(rels, path) {
			*swapped = true
			cn.Current.Store(to)
		}
		return seen
	}, swapped
}

// A page's log tells no commit's message when the settings are swapped
// between two of its files, each set hiding the other one (asked here by
// what is for sharing, which a set changes most plainly), nor in sharing
// mode when the page itself is hidden by the set put in effect after the
// door asked for it.
func TestAPagesLogIsWorkedOutOfOneSet(t *testing.T) {
	t.Parallel()
	const message = "Secret merger plan"
	cn := importOpContent(t)
	accesstest.Land(t, cn.Access, "alice", message, map[string]string{"main/p.md": "# P\n", "main/a/q.md": "# Q\n", "main/b/r.md": "# R\n"})
	path := cn.PagePathKey("main/p")
	hidesQ, hidesR := []string{"main/a/"}, []string{"main/b/"}
	for name, c := range map[string]struct {
		from, to []string
		told     bool
	}{
		"q hidden, then r": {hidesQ, hidesR, false}, "r hidden, then q": {hidesR, hidesQ, false},
		"nothing hidden": {nil, nil, true},
	} {
		cn.Current.Store(noshareSwapTo(cn, c.from))
		past := cn.PastSeer(access.AsUser("alice"))
		shown, swapped := oneSetSwapsAfter(cn, noshareSwapTo(cn, c.to), cn.ShownAt(past, true), "main/a/q.md", "main/b/r.md")
		log, err := cn.pageLogShown(past, true, path, shown)
		if err != nil || len(log) != 1 || !*swapped {
			t.Fatalf("%s: %d versions, swapped %v, %v", name, len(log), *swapped, err)
		}
		if told := strings.Contains(log[0].Msg, message); told != c.told {
			t.Errorf("%s: told %q", name, log[0].Msg)
		}
	}
	cn.Current.Store(noshareSwapTo(cn, []string{"main/p/"}))
	if log, err := cn.PageLog(access.AsUser("alice"), true, path); err != nil || len(log) != 0 {
		t.Errorf("the log of a page not for sharing: %+v, %v", log, err)
	}
}

// Whether a user sees all of a commit they undo is asked of one set: a
// commit in two spaces, one of them no one's under each set, is no commit
// they see, whenever the settings are swapped.
func TestACommitToUndoIsSeenUnderOneSet(t *testing.T) {
	t.Parallel()
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("pw")+"\ngroups = dev, ops\n")
	all, alice := cn.Settings(), access.AsUser("alice")
	without := func(space string) *people.Settings { // its deletion for good is certain
		return all.WithSpaceBook(all.Spaces().WithGoing(map[place.Place]string{cn.PlaceOf(space + "/x"): "1"}))
	}
	again := *all
	changes := []history.FileChange{{Path: "dev/q.md", Kind: 'M'}, {Path: "ops/r.md", Kind: 'M'}}
	for name, c := range map[string]struct {
		from, to *people.Settings
		seen     bool
	}{"ops, then dev no one's": {without("ops"), without("dev"), false}, "both alice's": {all, &again, true}} {
		cn.Current.Store(c.from)
		sees, swapped := oneSetSwapsAfter(cn, c.to, func(_, rel string) bool { return cn.CanSeePath(alice, rel) }, "dev/q.md")
		if _, seen := cn.undoSeen(alice, "", changes, func(rel string) bool { return sees("", rel) }); seen != c.seen || !*swapped {
			t.Errorf("%s: seen %v, swapped %v; want seen %v", name, seen, *swapped, c.seen)
		}
	}
}

// What a round thrown away found of a commit to undo is not kept: a file
// seen in its past alone under the set before, and as it is under the one
// put in effect meanwhile, is not gone, or the undo would be refused.
func TestAFileSeenAgainAfterASwapIsNotGone(t *testing.T) {
	t.Parallel()
	cn, _ := configContent(t, "[user alice]\npassword = "+people.HashPassword("pw")+"\ngroups = dev\n")
	alice, before, again := access.AsUser("alice"), cn.Settings(), *cn.Settings()
	sees := func(string) bool {
		now := cn.Settings() != before
		cn.Current.Store(&again)
		return now
	}
	if gone, seen := cn.undoSeen(alice, "", []history.FileChange{{Path: "dev/q.md", Kind: 'M'}}, sees); gone || !seen {
		t.Errorf("gone %v, seen %v; want seen, not gone", gone, seen)
	}
}
