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

// In sharing mode the past from before spaces/ (private/alice/…) is judged
// as the path it became too: a page now at spaces/~/alice/diary tagged
// #noshare hides its commits from before, and a folder noshare names in
// spaces/ hides what its old folder's history holds (Deleted Pages, a
// past page, Changes).
func TestSharingModeJudgesThePastAsWhatItBecame(t *testing.T) {
	t.Parallel()
	wk := wikitest.OldLayout(t)
	wk.Settings().NoshareTags = map[string]bool{"noshare": true}
	p := write(t, wk, "spaces/~/alice/diary.md", "---\ntags: [noshare]\n---\n# Diary\n\nfirst\nsecond\n")
	if err := wk.GitCommit("alice", "Tag spaces/~/alice/diary", p); err != nil {
		t.Fatal(err)
	}
	if all := sharingChanges(wk); strings.Contains(all, "spaces/~/alice/diary") || strings.Contains(all, "private/alice/diary") {
		t.Errorf("the #noshare page's commits, from before spaces/ too, in sharing mode: %q", all)
	}

	wk = wikitest.OldLayout(t)
	wk.Settings().NoshareFolder = []string{"spaces/"}
	rq := &wiki.Req{User: access.AsUser("alice"), Sharing: true}
	if shown, past := wk.SeesPast(rq, "private/alice/old"); shown {
		t.Errorf("private/alice/old shown in sharing mode (past %v)", past)
	}
	if all := sharingChanges(wk); strings.Contains(all, "private/alice/old") {
		t.Errorf("Changes in sharing mode: %q", all)
	}
	if shown, _ := wk.SeesPast(&wiki.Req{User: access.AsUser("alice")}, "private/alice/old"); !shown {
		t.Error("out of sharing mode alice doesn't read her own past")
	}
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
