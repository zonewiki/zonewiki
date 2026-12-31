package web

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

const hiddenUncommittedTask = "d0000000-0000-4000-8000-00000000000d"

// hiddenUncommittedFiles: files not for sharing, no page of them: of dev two
// uploads, one of them markdown, a task's file and one put there by hand;
// and a .md file put by hand at a name no page may have, that of a folder
// not for sharing (as a page of that name isn't either). The last three, in
// main, by the noshare tag in their text alone (one beside pear.pdf, which
// its tag doesn't hide).
var hiddenUncommittedFiles = []string{
	layouttest.Uploads(layouttest.Space("dev"), "quince.pdf"),
	layouttest.Uploads(layouttest.Space("dev"), "quincenotes.md"),
	layouttest.TaskUpload(layouttest.Space("dev"), hiddenUncommittedTask, "quincetask.pdf"),
	layouttest.Space("dev", "quincehand.csv"),
	"main/quince:2026.md",
	layouttest.Uploads(layouttest.Main, "quincetagged.md"),
	"main/tagged:quince.md",
	layouttest.Uploads(layouttest.Main, "pear.pdf.md"),
}

// hiddenUncommittedWiki: dev's folder and main/quince:2026/ are not for sharing, and
// hiddenUncommittedFiles aren't committed, nor dev's task and its list, a
// page and an upload of main and a page of dev; ask asks as alice, in sharing mode ("1") or not.
func hiddenUncommittedWiki(t *testing.T) (wk *wiki.Wiki, ask func(method, path, sharing string) (int, string)) {
	t.Helper()
	wikitest.OnDiskOnly(t, "files left uncommitted on disk")
	wk, _ = partWiki(t)
	storetest.GitOn(t, wk.Store)
	wk.Store.Settings().NoshareFolder = []string{"dev/", "main/quince:2026/"}
	texts := map[string]string{
		"main/pear.md": "# Pear\n", layouttest.Uploads(layouttest.Main, "pear.pdf"): "pear", layouttest.Space("dev", "quincepage.md"): "# Q\n",
		layouttest.TasksFile("dev"): `[{"id":"` + hiddenUncommittedTask + `","title":"Prune","list":"general","created_by":"alice"}]`,
		layouttest.ListsFile("dev"): `{"lists":[{"name":"general"}]}`,
	}
	for _, rel := range hiddenUncommittedFiles {
		texts[rel] = "---\ntags: noshare\n---\ntext"
	}
	for rel, text := range texts {
		p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := web(wk).NewHandler()
	return wk, func(method, path, sharing string) (int, string) {
		t.Helper()
		w := gatesDo(t, h, method, "localhost:5080", path, http.Header{"Cookie": {gateSession(t, wk, "alice").String() + "; " + sharingCookie + "=" + sharing}, "Origin": {"http://localhost:5080"}}, nil)
		return w.Code, w.Body.String()
	}
}

// In sharing mode the uncommitted files not for sharing are a number, in
// the list and in Commit All's question; Commit All commits them all the
// same, but no page not for sharing, and neither its answer nor Changes
// after it names one.
func TestUncommittedFilesNotForSharingAreANumber(t *testing.T) {
	t.Parallel()
	_, ask := hiddenUncommittedWiki(t)
	for _, name := range append([]string{"quincepage"}, hiddenUncommittedFiles...) {
		if _, body := ask("GET", "/uncommitted", "0"); !strings.Contains(body, name) || strings.Contains(body, "not for sharing") || strings.Contains(body, "data-not-shared") {
			t.Errorf("without sharing mode the list doesn't name %s, or counts it", name)
		}
	}
	_, list := ask("GET", "/uncommitted", "1")
	if !strings.Contains(list, "10 files not for sharing") || !strings.Contains(list, `data-not-shared="10"`) || !strings.Contains(list, "main/_assets/pear.pdf") || strings.Contains(list, "pear.pdf.md") {
		t.Errorf("the list in sharing mode: %s", list)
	}
	_, badge := ask("GET", "/api/uncommitted", "1")
	code, answer := ask("POST", "/api/commit-all", "1")
	if code != http.StatusOK || !strings.Contains(answer, `"committed":12`) || !strings.Contains(answer, "main/pear.md") {
		t.Errorf("Commit All: %d %s", code, answer)
	}
	_, changes := ask("GET", "/changes", "1")
	for _, listed := range []string{"main/pear", "main/_assets/pear.pdf", layouttest.TasksFile("dev")} { // noshare hides no task
		if !strings.Contains(changes, listed) {
			t.Errorf("Changes in sharing mode doesn't list the commit of %s", listed)
		}
	}
	for door, body := range map[string]string{"/uncommitted": list, "/api/uncommitted": badge, "/api/commit-all": answer, "/changes": changes} {
		if strings.Contains(body, "quince") {
			t.Errorf("%s in sharing mode names a file not for sharing", door)
		}
	}
	if _, after := ask("GET", "/uncommitted", "1"); !strings.Contains(after, "No uncommitted changes") || strings.Contains(after, "commit-all-btn") {
		t.Errorf("after Commit All the list in sharing mode has something left")
	}
	_, open := ask("GET", "/changes", "0")
	for _, rel := range hiddenUncommittedFiles {
		if !strings.Contains(open, rel) {
			t.Errorf("Changes without sharing mode doesn't name %s", rel)
		}
	}
	if _, left := ask("GET", "/api/uncommitted", "0"); !strings.Contains(left, "quincepage") || strings.Contains(left, "quince.pdf") || strings.Contains(left, "quincenotes") {
		t.Errorf("left uncommitted: %s; want the page not for sharing alone", left)
	}
}

// A folder git can't open is said under the list, never read as "no
// uncommitted changes": to who sees its space alone, and by no name.
func TestTheUncommittedListSaysAFolderItCantOpen(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a folder of the disk")
	wk, do := brokenPastWeb(t)
	shut := filepath.Join(wk.Store.Cfg.Data, "dev", "shutfolder")
	if err := os.Mkdir(shut, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shut, "new.md"), []byte("# New\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	modetest.Unreadable(t, shut)
	for user, told := range map[string]bool{"bob": true, "alice": false} {
		w := do(user, "GET", "/uncommitted", nil)
		body := w.Body.String()
		if w.Code != 200 || strings.Contains(body, "couldn’t be opened") != told || strings.Contains(body, "No uncommitted changes") == told || strings.Contains(body, "shutfolder") {
			t.Errorf("%s: %d, want it told %v: %s", user, w.Code, told, body)
		}
		if w := brokenPastJSON(t, wk, user, "/api/commit-file", `{"filepath":"dev/shutfolder/new.md"}`); (w.Code == 500) != told || w.Code == 200 {
			t.Errorf("%s's commit of a file in it: %d %s", user, w.Code, w.Body)
		}
	}
}

// Where nothing but files not for sharing is uncommitted, the list says so
// and has its button; to who may commit none of them it has none.
func TestOnlyFilesNotForSharingUncommitted(t *testing.T) {
	t.Parallel()
	wk, ask := hiddenUncommittedWiki(t)
	if code, body := ask("POST", "/api/commit-all", "0"); code != http.StatusOK {
		t.Fatal(code, body)
	}
	p := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(hiddenUncommittedFiles[0]))
	if err := os.WriteFile(p, []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, list := ask("GET", "/uncommitted", "1")
	if !strings.Contains(list, "1 file not for sharing") || !strings.Contains(list, `data-not-shared="1"`) || strings.Contains(list, "No uncommitted changes") {
		t.Errorf("the list: %s", list)
	}
	wk.Store.Settings().Users["alice"].Role = "viewer"
	if _, list = ask("GET", "/uncommitted", "1"); !strings.Contains(list, "1 file not for sharing") || strings.Contains(list, "commit-all-btn") {
		t.Errorf("a viewer's list: %s", list)
	}
}

// A file not for sharing that can't be committed is not named in Commit
// All's answer, and holds up none of those the list names. Those committed
// before it are counted, one not for sharing too.
func TestCommitAllFailingNamesNoFileNotForSharing(t *testing.T) {
	t.Parallel()
	wk, ask := hiddenUncommittedWiki(t)
	wk.Store.Settings().NoshareFolder = []string{"dev/", "main/quince:2026/", "~/alice/"}
	text := "text"
	wikitest.ByHand(t, wk, layouttest.Uploads("~/alice/home", "quincehers.pdf"), &text)
	lock := filepath.Join(wk.Store.Cfg.Data, "~", "alice", "home", ".git", "index.lock")
	if err := os.WriteFile(lock, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	code, body := ask("POST", "/api/commit-all", "1")
	if code != http.StatusInternalServerError || !strings.Contains(body, "A file not for sharing couldn't be committed (see Zonewiki's log)") ||
		strings.Contains(body, "quince") || strings.Contains(body, "alice") || !strings.Contains(body, `"committed":12`) {
		t.Errorf("Commit All, her space's repository locked: %d %s", code, body)
	}
}
