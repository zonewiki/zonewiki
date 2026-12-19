package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
)

// spacesPastWrite puts text at rel in the wiki's folder, its folders made.
func spacesPastWrite(t *testing.T, cn *Content, rel, text string) string {
	t.Helper()
	p := filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))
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
func sharingChanges(cn *Content) string {
	var msgs []string
	for _, e := range must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{Sharing: true}, 100)) {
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
	storeOnDiskOnly(t, "the old layout's history (private/, groups/ moved to spaces/), which only a wiki upgraded on disk under git has")
	t.Parallel()
	cn := oldLayout(t)
	cn.Settings().NoshareTags = map[string]bool{"noshare": true}
	p := spacesPastWrite(t, cn, layouttest.Own("alice", "diary.md"), "---\ntags: [noshare]\n---\n# Diary\n\nfirst\nsecond\n")
	if err := cn.GitCommit("alice", "Tag spaces/~/alice/diary", p); err != nil {
		t.Fatal(err)
	}
	if all := sharingChanges(cn); strings.Contains(all, layouttest.Own("alice", "diary")) {
		t.Errorf("the #noshare page's commits in sharing mode: %q", all)
	}
	if strings.Contains(sharingChanges(cn), "private/alice/diary") != strings.Contains(aliceChanges(cn), "private/alice/diary") {
		t.Error("the #noshare tag of what private/alice/diary became judges its past in sharing mode")
	}

	cn = oldLayout(t)
	alice := access.AsUser("alice")
	cn.Settings().NoshareFolder = []string{"spaces/"}
	shownOut := cn.SeesPast(&shared.Req{User: alice}, "private/alice/old")
	if shown := cn.SeesPast(&shared.Req{User: alice, Sharing: true}, "private/alice/old"); shown != shownOut {
		t.Errorf("private/alice/old in sharing mode %v, out of it %v", shown, shownOut)
	}
	if strings.Contains(sharingChanges(cn), "private/alice/old") != strings.Contains(aliceChanges(cn), "private/alice/old") {
		t.Error("noshare's spaces/ judges private/alice/old's past in Changes")
	}
	cn.Settings().NoshareFolder = []string{"private/"}
	if shown := cn.SeesPast(&shared.Req{User: alice, Sharing: true}, "private/alice/old"); shown {
		t.Error("noshare's private/ leaves private/alice/old's past in sharing mode")
	}
}

// aliceChanges: the messages of Changes out of sharing mode, as alice
// reads them.
func aliceChanges(cn *Content) string {
	var msgs []string
	for _, e := range must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{}, 100)) {
		msgs = append(msgs, e.Msg)
	}
	return strings.Join(msgs, "|")
}
