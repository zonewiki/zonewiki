package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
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
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{Sharing: true}, 100)) {
		msgs = append(msgs, e.Msg)
	}
	return strings.Join(msgs, "|")
}

// spacesPastMoved: a content with git and the user alice whose pages
// main/old/diary (written twice) and main/old/gone (deleted) were kept in
// main/old/, then moved by one commit to main/new/.
func spacesPastMoved(t *testing.T) *Content {
	t.Helper()
	cn := testContent(t, nil)
	withUsers(t, cn, "alice")
	storetest.GitOn(t, cn.Store)
	at := func(rel string) string { return filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)) }
	commit := func(msg string, paths ...string) {
		t.Helper()
		if err := cn.GitCommit("alice", msg, paths...); err != nil {
			t.Fatal(err)
		}
	}
	commit("Create main/old/diary", spacesPastWrite(t, cn, "main/old/diary.md", "# Diary\n\nfirst\n"))
	commit("Update main/old/diary", spacesPastWrite(t, cn, "main/old/diary.md", "# Diary\n\nfirst\nsecond\n"))
	commit("Create main/old/gone", spacesPastWrite(t, cn, "main/old/gone.md", "# Gone\n\nher old words\n"))
	if err := os.Remove(at("main/old/gone.md")); err != nil {
		t.Fatal(err)
	}
	commit("Delete main/old/gone", at("main/old/gone.md"))
	if err := os.Rename(at("main/old"), at("main/new")); err != nil {
		t.Fatal(err)
	}
	commit("Move the folder", at("main/old/diary.md"), at("main/new/diary.md"))
	return cn
}

// In sharing mode the past is judged by its own path alone: a page now at
// main/new/diary tagged #noshare, or a folder noshare names there, hides
// nothing of main/old/…'s past (a past page, Changes) that out of sharing
// mode is read; noshare naming main/old/ hides it.
func TestSharingModeJudgesThePastByItsOwnPath(t *testing.T) {
	storeOnDiskOnly(t, "a folder moved on disk, committed with git")
	t.Parallel()
	cn := spacesPastMoved(t)
	cn.Settings().NoshareTags = map[string]bool{"noshare": true}
	p := spacesPastWrite(t, cn, "main/new/diary.md", "---\ntags: [noshare]\n---\n# Diary\n\nfirst\nsecond\n")
	if err := cn.GitCommit("alice", "Tag main/new/diary", p); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(aliceChanges(cn), "main/new/diary") {
		t.Fatalf("out of sharing mode Changes hasn't the tag's commit: %q", aliceChanges(cn))
	}
	if all := sharingChanges(cn); strings.Contains(all, "main/new/diary") {
		t.Errorf("the #noshare page's commits in sharing mode: %q", all)
	}
	if !strings.Contains(sharingChanges(cn), "Update main/old/diary") {
		t.Error("the #noshare tag of what main/old/diary became judges its past in sharing mode")
	}

	cn = spacesPastMoved(t)
	alice := access.AsUser("alice")
	cn.Settings().NoshareFolder = []string{"main/new/"}
	for _, sharing := range []bool{false, true} {
		if !cn.SeesPast(&shared.Req{User: alice, Sharing: sharing}, "main/old/gone") {
			t.Errorf("main/old/gone's past isn't seen, sharing mode %v", sharing)
		}
	}
	if !strings.Contains(sharingChanges(cn), "Create main/old/gone") {
		t.Error("noshare's main/new/ judges main/old/gone's past in Changes")
	}
	cn.Settings().NoshareFolder = []string{"main/old/"}
	if cn.SeesPast(&shared.Req{User: alice, Sharing: true}, "main/old/gone") {
		t.Error("noshare's main/old/ leaves main/old/gone's past in sharing mode")
	}
	if strings.Contains(sharingChanges(cn), "main/old/gone") {
		t.Error("noshare's main/old/ leaves main/old/gone in Changes in sharing mode")
	}
}

// aliceChanges: the messages of Changes out of sharing mode, as alice
// reads them.
func aliceChanges(cn *Content) string {
	var msgs []string
	for _, e := range plaintest.Must(cn.WikiChanges(access.AsUser("alice"), history.ChangesOf{}, 100)) {
		msgs = append(msgs, e.Msg)
	}
	return strings.Join(msgs, "|")
}
