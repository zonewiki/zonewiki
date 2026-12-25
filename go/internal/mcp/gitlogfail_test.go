package mcp

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// A history git can't give is a tool error that says so, in words
// without git's: not "No history", "not a version" or "No changes".
func TestAHistoryGitCantGiveIsSaid(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing")
	wk := wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	wikitest.WritePage(t, wk, "main/p.md")
	storetest.Commit(t, wk.Store, "", "Add p", filepath.Join(wk.Store.Cfg.Data, "main", "p.md"))
	sha := wikitest.HeadSHA(t, wk, "main")
	tl := toolsFor(wk)
	arg := func(kv ...string) jsonobj.Obj {
		o := jsonobj.Obj{}
		for i := 0; i+1 < len(kv); i += 2 {
			o[kv[i]], _ = json.Marshal(kv[i+1])
		}
		return o
	}
	wikitest.FailingGit(t, "")
	for name, call := range map[string]func() (string, error){
		"history": func() (string, error) { return tl.history(arg("slug", "main/p"), "", access.AsUser("")) },
		"changes": func() (string, error) { return tl.history(arg(), "", access.AsUser("")) },
		"restore_page": func() (string, error) {
			return writeHeld(tl, (*Tools).restorePage, arg("slug", "main/p", "version", sha), "", access.AsUser(""))
		},
	} {
		got, err := call()
		var te *toolError
		if !errors.As(err, &te) || !strings.Contains(err.Error(), "can't be read right now") || strings.Contains(err.Error(), "purpose") {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
}

// A version whose diff alone git can't give (its log is read) is a tool
// error too, not a version with "(no changes)".
func TestAVersionsDiffGitCantGiveIsSaid(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commands failing")
	wk := wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	text := "# P\n\none\n"
	wikitest.LandTexts(t, wk, "", "Add p", map[string]*string{"main/p.md": &text})
	tl, args := toolsFor(wk), storeReadsArgs("slug", "main/p", "version", wikitest.HeadSHA(t, wk, "main"))
	if got, err := tl.history(args, "", access.AsUser("")); err != nil || !strings.Contains(got, "+one") {
		t.Fatalf("before: %q, %v", got, err)
	}
	wikitest.FailingGit(t, "show")
	got, err := tl.history(args, "", access.AsUser(""))
	var te *toolError
	if !errors.As(err, &te) || !strings.Contains(err.Error(), "can't be read right now") || strings.Contains(err.Error(), "purpose") {
		t.Errorf("%q, %v; want told that the history can't be read", got, err)
	}
}

// A wiki that keeps no history says so to the assistant in no store's
// words: the history tools refuse with "keeps no history", never naming
// git (a store without git keeps one too), nor do grep_wiki's note and
// the instructions, which say no write can be undone; a delete names no
// git.
func TestNoHistoryIsSaidWithoutGit(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/p": "# P\n"})
	storetest.GitOn(t, wk.Store)
	wk.Store.Cfg.Caps.History = false
	tl := toolsFor(wk)
	arg := func(kv ...string) jsonobj.Obj {
		o := jsonobj.Obj{}
		for i := 0; i+1 < len(kv); i += 2 {
			o[kv[i]], _ = json.Marshal(kv[i+1])
		}
		return o
	}
	for name, call := range map[string]func() (string, error){
		"history": func() (string, error) { return tl.history(arg("slug", "main/p"), "", access.AsUser("")) },
		"restore_page": func() (string, error) {
			return writeHeld(tl, (*Tools).restorePage, arg("slug", "main/p", "version", "abc1234"), "", access.AsUser(""))
		},
	} {
		got, err := call()
		var te *toolError
		if !errors.As(err, &te) || !strings.Contains(err.Error(), "keeps no history") || strings.Contains(strings.ToLower(err.Error()), "git") {
			t.Errorf("%s: %q, %v", name, got, err)
		}
	}
	got, err := tl.grepWiki(arg("pattern", "P"), "", access.AsUser(""))
	if err != nil || !strings.Contains(got, "matched as a Go regexp (RE2)") || strings.Contains(strings.ToLower(got), "git") {
		t.Errorf("grep_wiki: %q, %v", got, err)
	}
	if got := tl.instructionsWithGuide(access.AsUser("")); !strings.Contains(got, mcpNoHistorySentence) || strings.Contains(got, mcpUndoSentence) || strings.Contains(got, "git commit") {
		t.Errorf("the instructions without a history: %q", got)
	}
	wk.Store.Cfg.Caps.History = true
	if got := tl.instructionsWithGuide(access.AsUser("")); !strings.Contains(got, mcpUndoSentence) {
		t.Errorf("the instructions with a history: %q", got)
	}
	if got, err := writeHeld(tl, (*Tools).deletePageTool, arg("slug", "main/p"), "", access.AsUser("")); err != nil || strings.Contains(strings.ToLower(got), "git") {
		t.Errorf("delete_page: %q, %v", got, err)
	}
}
