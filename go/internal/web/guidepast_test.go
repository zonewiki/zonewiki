package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// guidePastHidden: what of guidePastWeb's main space its guide's readers
// outside it are never shown: a page's name, its text, a mixed commit's
// message.
var guidePastHidden = regexp.MustCompile(`(?i)plans|quince|as agreed|main/(p|f|gone|index)\b`)

// guidePastWeb: brokenPastWeb with bob alone in the main space, dana, an
// admin, outside it and alice too; its guide written alone, with the page
// main/plans, by hand with it, and alone again, main/AGENTS deleted,
// main/CLAUDE renamed from main/quince; the guide and main/plans left
// uncommitted. shas: each commit by its name.
func guidePastWeb(t *testing.T) (wk *wiki.Wiki, do func(user, method, target string, form url.Values) *httptest.ResponseRecorder, shas map[string]string) {
	t.Helper()
	wk, do = brokenPastWeb(t)
	file := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, place.MainSpaceFile)
	if err := os.WriteFile(file, []byte("members = bob:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "dana") // the file taken up
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	shas = map[string]string{}
	land := func(name, message string, texts map[string]*string) {
		t.Helper()
		wikitest.LandTexts(t, wk, "bob", message, texts)
		shas[name] = storetest.HeadSHA(t, wk.Store, "main")
	}
	one, two, three, secret := "# Guide\n\nfirst\n", "# Guide\n\nsecond\n", "# Guide\n\nthird\n", "# Quince\n\nmuch of the same text\nin both of them\n"
	land("alone", "Say it first", map[string]*string{"main/wiki-guide.md": &one})
	land("mixed", "Update main/plans as agreed", map[string]*string{"main/wiki-guide.md": &two, "main/plans.md": &secret})
	land("other", "Only quince", map[string]*string{"main/plans.md": &one, "main/quince.md": &secret})
	land("deleted", "Say the top's", map[string]*string{"main/AGENTS.md": &one})
	land("gone", "Delete the top's", map[string]*string{"main/AGENTS.md": nil})
	land("renamed", "Rename main/quince to main/CLAUDE", map[string]*string{"main/quince.md": nil, "main/CLAUDE.md": &secret})
	wikitest.WritePageNow(t, wk, "main/wiki-guide", "# Guide\n\nby hand\n")
	wikitest.WritePageNow(t, wk, "main/plans", "# Quince by hand\n")
	if r := storetest.GitIn(t, wk.Store, "main", "commit", "-q", "-a", "--author", "eve <eve@example.org>", "-m", "Agreed: plans and the quince"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	shas["hand"] = storetest.HeadSHA(t, wk.Store, "main")
	land("last", "Say it last", map[string]*string{"main/wiki-guide.md": &three})
	wikitest.WritePageNow(t, wk, "main/wiki-guide", three+"\nfourth\n")
	wikitest.WritePageNow(t, wk, "main/plans", "# Quince draft\n")
	return wk, do, shas
}

// An admin outside the main space reads the versions of the wiki's guide
// at every door to the past, a commit of the guide and of another page, by
// hand too, told for the guide alone, and nothing else of the main space;
// who else is outside it is shown none.
func TestAnAdminOutsideMainReadsTheGuidesPastAlone(t *testing.T) {
	t.Parallel()
	_, do, shas := guidePastWeb(t)
	for _, c := range []struct {
		who, target string
		says        []string
	}{
		{"dana", "/history/main/wiki-guide", []string{"Say it first", ">Edited<", "Say it last", shas["hand"]}},
		{"dana", "/revision/main/wiki-guide/" + shas["mixed"], []string{"second"}},
		{"dana", "/diff/main/wiki-guide/" + shas["mixed"], []string{"first", "second"}},
		{"dana", "/diff/main/wiki-guide/" + shas["hand"], []string{"second", "by hand"}},
		{"dana", "/changes", []string{"Say it first", "Update main/wiki-guide", "Say it last", shas["last"]}},
		{"dana", "/changes?under=main", []string{"Say it last"}},
		{"dana", "/uncommitted", []string{"wiki-guide"}},
		{"dana", "/api/uncommitted", []string{`"filepath":"main/wiki-guide.md"`}},
		{"dana", "/diff-uncommitted/main/wiki-guide", []string{"fourth"}},
		{"dana", "/page/_deleted", []string{"main/AGENTS"}},
		{"dana, sharing", "/history/main/wiki-guide", []string{"Say it last"}},
		{"dana, sharing", "/changes", []string{"Say it last"}},
		{"dana, sharing", "/uncommitted", []string{"wiki-guide"}},
	} {
		w := do(c.who, "GET", c.target, nil)
		for _, word := range c.says {
			if !strings.Contains(w.Body.String(), word) {
				t.Errorf("%s's %s, %d, doesn't say %q", c.who, c.target, w.Code, word)
			}
		}
		if found := guidePastHidden.FindString(w.Body.String()); found != "" {
			t.Errorf("%s's %s names %q", c.who, c.target, found)
		}
		got := do("alice", "GET", c.target, nil).Body.String()
		if strings.Contains(got, "wiki-guide/") || strings.Contains(got, "Say it") || strings.Contains(got, "main/AGENTS") || strings.Contains(got, "main/wiki-guide.md") || guidePastHidden.MatchString(got) {
			t.Errorf("alice, outside the main space and no admin, is shown the past at %s", c.target)
		}
	}
	for _, target := range []string{"/history/main/plans", "/history/main/quince", "/revision/main/plans/" + shas["mixed"], "/diff/main/plans/" + shas["other"], "/diff-uncommitted/main/plans",
		"/revision/main/CLAUDE/" + shas["other"]} {
		if w := do("dana", "GET", target, nil); w.Code != http.StatusNotFound {
			t.Errorf("dana's %s: %d", target, w.Code)
		}
	}
	// The guide's versions from when it had another name in the main space.
	if body := do("dana", "GET", "/history/main/CLAUDE", nil).Body.String(); !strings.Contains(body, shas["renamed"]) || strings.Contains(body, shas["other"]) || strings.Contains(body, "main/quince") {
		t.Errorf("dana's history of main/CLAUDE: the rename %v, the version before it %v", strings.Contains(body, shas["renamed"]), strings.Contains(body, shas["other"]))
	}
}

// In sharing mode a guide that is not for sharing has no past to show.
func TestTheGuidesPastOutsideMainGoesByNoshare(t *testing.T) {
	t.Parallel()
	wk, do, _ := guidePastWeb(t)
	wikitest.WritePageNow(t, wk, "main/wiki-guide", "---\ntags: noshare\n---\n# Guide\n\nfifth\n")
	for _, target := range []string{"/history/main/wiki-guide", "/diff-uncommitted/main/wiki-guide", "/changes", "/uncommitted"} {
		if got := do("dana", "GET", target, nil).Body.String(); !strings.Contains(got, "Say it") && !strings.Contains(got, "fifth") && !strings.Contains(got, "wiki-guide") {
			t.Errorf("dana's %s shows nothing of the guide", target)
		}
		got := do("dana, sharing", "GET", target, nil).Body.String()
		if strings.Contains(got, "Say it") || strings.Contains(got, "fifth") || strings.Contains(got, "main/wiki-guide.md") || guidePastHidden.MatchString(got) {
			t.Errorf("dana's %s in sharing mode shows the guide", target)
		}
	}
}

// What the guide's past gives an admin outside the main space to do: the
// news of it where they watch it, its versions restored, from a mixed
// commit too, a mixed change none to undo, and Commit all theirs alone.
func TestAnAdminOutsideMainTakesTheGuideBackAlone(t *testing.T) {
	t.Parallel()
	wk, do, shas := guidePastWeb(t)
	guide := func() string {
		text, err := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, "main", "wiki-guide.md"))
		if err != nil {
			t.Fatal(err)
		}
		return string(text)
	}
	undo := func(sha string) string {
		w := do("dana", "POST", "/changes/undo", url.Values{"sha": {sha + "@main"}})
		return strings.ReplaceAll(w.Header().Get("Location")+w.Body.String(), sha, "SHA")
	}
	if got, want := undo(shas["mixed"]), undo(strings.Repeat("0", 40)); got == "" || got != want || guidePastHidden.MatchString(got) {
		t.Errorf("undoing the mixed change: %q; one not there: %q", got, want)
	}
	before := storetest.HeadSHA(t, wk.Store, "main")
	w := do("dana", "POST", "/api/commit-all", nil)
	if r := storetest.GitIn(t, wk.Store, "main", "diff", "--name-only", before, "HEAD"); strings.TrimSpace(r.Stdout) != "wiki-guide.md" || guidePastHidden.MatchString(w.Body.String()) {
		t.Errorf("Commit all, %d %s, committed %q", w.Code, w.Body, r.Stdout)
	}
	if w := do("dana", "POST", "/restore/main/wiki-guide/"+shas["mixed"], nil); guide() != "# Guide\n\nsecond\n" {
		t.Errorf("restored from the mixed change: %d %s, the guide %q", w.Code, w.Body, guide())
	}
	if plans, err := os.ReadFile(filepath.Join(wk.Store.Cfg.Data, "main", "plans.md")); err != nil || string(plans) != "# Quince draft\n" {
		t.Errorf("main/plans after it: %q, %v", plans, err)
	}
	do("dana", "POST", "/watch", url.Values{"page": {"main/wiki-guide"}, "on": {"1"}})
	text, more := "# Guide\n\nfifth\n", "# Quince, more\n"
	wikitest.LandTexts(t, wk, "bob", "More of main/plans", map[string]*string{"main/wiki-guide.md": &text, "main/plans.md": &more})
	sha := storetest.HeadSHA(t, wk.Store, "main")
	for _, target := range []string{"/updates", "/changes?watched=1"} {
		if body := do("dana", "GET", target, nil).Body.String(); !strings.Contains(body, "main/wiki-guide/"+sha[:7]) || guidePastHidden.MatchString(body) {
			t.Errorf("dana's %s: the guide's change %v, %q", target, strings.Contains(body, sha[:7]), guidePastHidden.FindString(body))
		}
	}
}

// Where the main space's history can't be read, the lists of the past are
// refused to an admin who reads its guide's, as to its members, never
// shorter without a word; who reads none of it is told nothing. A folder in
// it that can't be opened isn't told to the admin, whom it gives nothing.
func TestAMainSpaceUnreadRefusesTheGuidesReaders(t *testing.T) {
	t.Parallel()
	wk, do, _ := guidePastWeb(t)
	main := filepath.Join(wk.Store.Cfg.Data, "main")
	wikitest.WritePageNow(t, wk, "main/shut/a", "# A\n")
	shut := filepath.Join(main, "shut")
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	const more = "be opened"
	for who, told := range map[string]bool{"bob": true, "dana": false} {
		if w := do(who, "GET", "/uncommitted", nil); w.Code != http.StatusOK || strings.Contains(w.Body.String(), more) != told {
			t.Errorf("%s's /uncommitted beside a folder that is shut, %d: told of it %v, want %v", who, w.Code, !told, told)
		}
	}
	objects := filepath.Join(main, ".git", "objects")
	if err := os.Rename(objects, objects+"-away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(objects, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/changes", "/page/_deleted", "/uncommitted"} {
		for who, code := range map[string]int{"bob": http.StatusInternalServerError, "dana": http.StatusInternalServerError, "alice": http.StatusOK} {
			if w := do(who, "GET", target, nil); w.Code != code || guidePastHidden.MatchString(w.Body.String()) && who != "bob" {
				t.Errorf("%s's %s: %d, want %d", who, target, w.Code, code)
			}
		}
	}
}
