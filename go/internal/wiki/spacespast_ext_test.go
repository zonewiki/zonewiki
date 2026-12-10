package wiki_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// write puts text at rel in the wiki's folder, its folders made.
func write(t *testing.T, wk *wiki.Wiki, rel, text string) string {
	t.Helper()
	p := filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
	return p
}

// sharingChanges: the messages of Changes in sharing mode, as alice reads
// them.
func sharingChanges(wk *wiki.Wiki) string {
	var msgs []string
	for _, e := range wikitest.Must(wk.WikiChanges(access.AsUser("alice"), wiki.ChangesOf{Sharing: true}, 100)) {
		msgs = append(msgs, e.Msg)
	}
	return strings.Join(msgs, "|")
}

// In sharing mode the past is judged by its own path alone: what git holds
// in private/ and groups/ is read as any main-space path, so a page now at
// spaces/~/alice/diary tagged #noshare, or a folder noshare names in
// spaces/, hides nothing of private/alice/…'s past (Deleted Pages, a past
// page, Changes) that out of sharing mode is read; noshare naming
// private/ hides it.
func TestSharingModeJudgesThePastByItsOwnPath(t *testing.T) {
	t.Parallel()
	wk := wikitest.OldLayout(t)
	wk.Settings().NoshareTags = map[string]bool{"noshare": true}
	p := write(t, wk, "spaces/~/alice/diary.md", "---\ntags: [noshare]\n---\n# Diary\n\nfirst\nsecond\n")
	if err := wk.GitCommit("alice", "Tag spaces/~/alice/diary", p); err != nil {
		t.Fatal(err)
	}
	if all := sharingChanges(wk); strings.Contains(all, "spaces/~/alice/diary") {
		t.Errorf("the #noshare page's commits in sharing mode: %q", all)
	}
	if strings.Contains(sharingChanges(wk), "private/alice/diary") != strings.Contains(aliceChanges(wk), "private/alice/diary") {
		t.Error("the #noshare tag of what private/alice/diary became judges its past in sharing mode")
	}

	wk = wikitest.OldLayout(t)
	alice := access.AsUser("alice")
	wk.Settings().NoshareFolder = []string{"spaces/"}
	shownOut, _ := wk.SeesPast(&wiki.Req{User: alice}, "private/alice/old")
	if shown, _ := wk.SeesPast(&wiki.Req{User: alice, Sharing: true}, "private/alice/old"); shown != shownOut {
		t.Errorf("private/alice/old in sharing mode %v, out of it %v", shown, shownOut)
	}
	if strings.Contains(sharingChanges(wk), "private/alice/old") != strings.Contains(aliceChanges(wk), "private/alice/old") {
		t.Error("noshare's spaces/ judges private/alice/old's past in Changes")
	}
	wk.Settings().NoshareFolder = []string{"private/"}
	if shown, _ := wk.SeesPast(&wiki.Req{User: alice, Sharing: true}, "private/alice/old"); shown {
		t.Error("noshare's private/ leaves private/alice/old's past in sharing mode")
	}
}

// aliceChanges: the messages of Changes out of sharing mode, as alice
// reads them.
func aliceChanges(wk *wiki.Wiki) string {
	var msgs []string
	for _, e := range wikitest.Must(wk.WikiChanges(access.AsUser("alice"), wiki.ChangesOf{}, 100)) {
		msgs = append(msgs, e.Msg)
	}
	return strings.Join(msgs, "|")
}

// What the history holds in spaces/ is read with A–Z folded alone, as the
// name check (GroupNameTaken, :(icase) in git) finds it: a spelling it
// can't find (ſpaces/kit/, spaces/Kit/ with a Kelvin sign) is no one's in
// the history, so a new group of the name reads none of an old one's
// past; likewise a user's folder.
func TestTheHistoryInSpacesFoldsAsTheNameCheck(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	wikitest.WithGroups(t, wk, nil, "alice:kit", "bob")
	rels := []string{"ſpaces/kit/x.md", "spaces/Kit/y.md", "ſpaces/~bob/z.md"}
	for _, rel := range rels {
		p := write(t, wk, rel, "# Old secret\n")
		if err := wk.GitCommit("alice", "Create", p); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(filepath.Join(wk.Cfg.Data, strings.SplitN(rel, "/", 2)[0])); err != nil {
			t.Fatal(err)
		}
		_ = wk.GitCommit("alice", "Delete", p)
	}
	wikitest.WithGroups(t, wk, nil, "alice", "bob:kit")
	for _, rel := range rels {
		for _, who := range []string{"alice", "bob"} {
			if wk.CanSeeInHistory(access.AsUser(who), rel) {
				t.Errorf("%s reads the history at %s", who, rel)
			}
		}
	}
	if !wk.CanSeeInHistory(access.AsUser("bob"), "spaces/kit/w.md") || !wk.CanSeeInHistory(access.AsUser("bob"), "Spaces/Kit/w.md") {
		t.Error("an ASCII spelling of the group's folder isn't the group's")
	}
}
