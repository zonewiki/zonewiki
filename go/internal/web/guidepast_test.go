package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/news"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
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
// main/CLAUDE renamed from main/quince; the guide, main/plans and two files
// named as guides but for their .md left uncommitted, and the page
// main/AGENTS.md, whose file is main/AGENTS.md.md. shas: each commit by its name.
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
	wikitest.WritePageNow(t, wk, "main/AGENTS.md", "# Quince in AGENTS.md.md\n")
	for _, name := range []string{"CLAUDE", "wiki-guide"} {
		if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", name), []byte("quince\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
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
		w = do("alice", "GET", c.target, nil)
		got := w.Body.String()
		if door := strings.Split(c.target, "/")[1]; slices.Contains([]string{"history", "revision", "diff", "diff-uncommitted"}, door) && w.Code != http.StatusNotFound {
			t.Errorf("alice's %s: %d, want 404", c.target, w.Code)
		}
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
	// The page main/AGENTS.md, in the file main/AGENTS.md.md, is the main
	// space's: bob's to open and to save, now and its past, no one's outside.
	for _, target := range []string{"/page/main/AGENTS.md.md", "/edit/main/AGENTS.md", "/history/main/AGENTS.md", "/diff-uncommitted/main/AGENTS.md"} {
		for who, want := range map[string]int{"dana": http.StatusNotFound, "alice": http.StatusNotFound, "bob": http.StatusOK} {
			if w := do(who, "GET", target, nil); w.Code != want || strings.Contains(w.Body.String(), "Quince in") != (want == http.StatusOK) {
				t.Errorf("%s's %s: %d, want %d", who, target, w.Code, want)
			}
		}
	}
	for _, who := range []string{"dana", "alice", "bob"} {
		if w := do(who, "POST", "/api/save/main/AGENTS.md", url.Values{"content": {"# Quince of " + who + "\n"}}); (w.Code == http.StatusOK) != (who == "bob") {
			t.Errorf("%s's save of main/AGENTS.md: %d %s", who, w.Code, w.Body)
		}
	}
	// A file named as the guide but for its .md is the main space's: bob's to see.
	for who, sees := range map[string]bool{"bob": true, "dana": false} {
		if body := do(who, "GET", "/api/uncommitted", nil).Body.String(); strings.Contains(body, `"main/CLAUDE"`) != sees || strings.Contains(body, `"filepath":"main/wiki-guide"`) != sees {
			t.Errorf("%s's uncommitted files, want main/CLAUDE and main/wiki-guide there %v: %s", who, sees, body)
		}
		if body := do(who, "GET", "/uncommitted", nil).Body.String(); strings.Contains(body, "main/CLAUDE") != sees {
			t.Errorf("%s's /uncommitted names main/CLAUDE: %v, want %v", who, !sees, sees)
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
	if w := brokenPastJSON(t, wk, "dana", "/api/commit-file", `{"filepath":"main/CLAUDE"}`); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "File is not uncommitted") {
		t.Errorf("Commit of main/CLAUDE, a file: %d %s", w.Code, w.Body)
	}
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
	if body := do("dana", "GET", "/changes?watched=1", nil).Body.String(); !strings.Contains(body, "main/wiki-guide/"+sha[:7]) || guidePastHidden.MatchString(body) {
		t.Errorf("dana's watched changes: the guide's change %v, %q", strings.Contains(body, sha[:7]), guidePastHidden.FindString(body))
	}
	// On Updates it is the guide's own news, not a watched page's.
	if rows, _ := wk.News.GuideShown(&shared.Req{User: access.AsUser("dana")}); !slices.ContainsFunc(rows, func(r news.GuideRow) bool {
		return r.Space == "" && slices.ContainsFunc(r.Pages, func(p news.ShownWatched) bool {
			return p.By == "bob" && strings.HasPrefix(p.DiffHref, "/diff/main/wiki-guide/"+sha[:7])
		})
	}) {
		t.Errorf("the news of the guide to dana: %+v", rows)
	}
	// Who reads none of its past is told there that it changed, as Connect
	// an assistant tells it, not by whom, nor what.
	for target, says := range map[string][2]string{
		"/updates":   {"changed by <strong>bob</strong>", `<span class="updates-row-what">changed</span>`},
		"/assistant": {" by bob.</p>", "It was changed on "},
	} {
		if body := do("dana", "GET", target, nil).Body.String(); !strings.Contains(body, says[0]) {
			t.Errorf("dana's %s doesn't say %q", target, says[0])
		}
		if body := do("alice", "GET", target, nil).Body.String(); !strings.Contains(body, says[1]) || strings.Contains(body, says[0]) || strings.Contains(body, "/diff/") {
			t.Errorf("alice's %s doesn't say %q, or says who changed the guide, or what", target, says[1])
		}
	}
	// A mention on it names who wrote it to who reads its past alone.
	text = "# Guide\n\nAsk @alice and @dana.\n"
	wikitest.LandTexts(t, wk, "bob", "Update main/wiki-guide", map[string]*string{"main/wiki-guide.md": &text})
	for user, said := range map[string]string{"dana": "<strong>bob</strong> mentioned you", "alice": "You were mentioned"} {
		if body := do(user, "GET", "/updates", nil).Body.String(); !strings.Contains(body, said) || user == "alice" && strings.Contains(body, "<strong>bob</strong>") {
			t.Errorf("Updates of %s doesn't say %q, or names bob", user, said)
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
	// While dev, a space dana isn't in, can't be listed, a guide that was
	// deleted once and is there again is still no deleted page.
	dev := filepath.Join(wk.Store.Cfg.Data, "dev")
	t.Cleanup(func() { _ = os.Chmod(dev, 0o755) })
	if err := os.Chmod(dev, 0); err != nil {
		t.Fatal(err)
	}
	text, file := "# Again\n", filepath.Join(main, "wiki-guide.md")
	wikitest.LandTexts(t, wk, "bob", "Delete", map[string]*string{"main/wiki-guide.md": nil})
	deleted := func() (int, bool, bool) {
		w := do("dana", "GET", "/page/_deleted", nil)
		list := strings.Replace(w.Body.String(), `<a href="/page/main/wiki-guide" role="menuitem"`, "", 1) // but the user menu's line
		return w.Code, strings.Contains(list, "main/wiki-guide"), strings.Contains(w.Body.String(), "main/AGENTS")
	}
	if code, guide, top := deleted(); code != http.StatusOK || !guide || !top {
		t.Errorf("dana's Deleted Pages, the guide deleted: %d, it %v, main/AGENTS %v", code, guide, top)
	}
	wikitest.LandTexts(t, wk, "bob", "Write it again", map[string]*string{"main/wiki-guide.md": &text})
	if code, guide, top := deleted(); code != http.StatusOK || guide || !top {
		t.Errorf("dana's Deleted Pages, the guide there again: %d, it %v, main/AGENTS %v", code, guide, top)
	}
	// Nor is the list shown where whether it is there can't be told.
	if err := errors.Join(os.Rename(file, file+"-away"), os.Mkdir(file, 0o755)); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := deleted(); code != http.StatusInternalServerError {
		t.Errorf("dana's Deleted Pages, the guide not to be looked at: %d, want 500", code)
	}
	if err := errors.Join(os.Remove(file), os.Rename(file+"-away", file), os.Chmod(dev, 0o755)); err != nil {
		t.Fatal(err)
	}
	wikitest.WritePageNow(t, wk, "~/dana/home/mine", "# Mine\n")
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
	// Commit all is refused too, and commits nothing; a file of her own is hers to commit.
	if w := do("dana", "POST", "/api/commit-all", nil); w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), `"committed":0`) {
		t.Errorf("dana's Commit all: %d %s", w.Code, w.Body)
	}
	if w := brokenPastJSON(t, wk, "dana", "/api/commit-file", `{"filepath":"~/dana/home/mine.md"}`); w.Code != http.StatusOK {
		t.Errorf("dana's commit of her own page: %d %s", w.Code, w.Body)
	}
}

// A wiki in which nothing of the main space's is kept (on git no store made)
// has none of its guide's past to tell, and no list is refused for it.
func TestTheGuidesPastWithoutAMainStoreOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"dev/index": "# D\n"})
	file := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, place.MainSpaceFile)
	if err := os.WriteFile(file, []byte("members = bob:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wikitest.WithGroups(t, wk, nil, "bob:dev", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	storetest.GitOn(t, wk.Store, "dev")
	storetest.Unmade(t, wk.Store, "main")
	h, cookie := web(wk).NewHandler(), gateSession(t, wk, "dana")
	for _, target := range []string{"/changes", "/page/_deleted", "/uncommitted"} {
		if w := gatesDo(t, h, "GET", "localhost:5000", target, http.Header{"Cookie": {cookie.String()}}, nil); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "main/") {
			t.Errorf("dana's %s without a main store: %d %.300s", target, w.Code, w.Body)
		}
	}
}
