package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/wiki/wikitest"
)

// An uploaded HTML file is a document in a frame alone, or asked for as
// nothing in particular, without scripts; as anything else it is a
// download. Its address has several answers, so none is kept.
func TestAnHTMLUploadIsShownInAFrameAlone(t *testing.T) {
	t.Parallel()
	wk, _ := partWiki(t)
	text := "<h1>Sales</h1><script>draw()</script>"
	for _, name := range []string{"report.html", "OLD.HTM"} {
		wikitest.ByHand(t, wk, layouttest.Uploads(layouttest.Main, name), &text)
	}
	h, cookie := web(wk).NewHandler(), gateSession(t, wk, "alice").String()
	const sealed = "default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval'; style-src 'unsafe-inline'; " +
		"img-src data: blob:; media-src data: blob:; font-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'self'"
	for _, path := range []string{"/uploads/main/report.html", "/_assets/report.html", "/uploads/main/OLD.HTM"} {
		for _, dest := range append([]string{"", "document", "empty"}, partDests...) {
			header := http.Header{"Cookie": {cookie}}
			if dest != "" {
				header["Sec-Fetch-Dest"] = []string{dest}
			}
			got := gatesDo(t, h, "GET", "localhost:5080", path, header, nil)
			kind, disposition, csp := got.Header().Get("Content-Type"), got.Header().Get("Content-Disposition"), got.Header().Get("Content-Security-Policy")
			switch dest {
			case "iframe", "":
				if kind != "text/html; charset=utf-8" || disposition != "" || csp != "sandbox; "+sealed {
					t.Errorf("%s as %q: %s, %q, policy %s", path, dest, kind, disposition, csp)
				}
			default:
				if kind != "application/octet-stream" || !strings.HasPrefix(disposition, "attachment") {
					t.Errorf("%s as %q: %s, %q; want a download", path, dest, kind, disposition)
				}
			}
			if got.Code != http.StatusOK || got.Body.String() != text || got.Header().Get("Cache-Control") != "no-store" ||
				got.Header().Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("%s as %q: %d, %v", path, dest, got.Code, got.Header())
			}
		}
	}
}

// The view of an HTML upload answers who gets the upload, and says no more
// than its 404 to anyone else, of any other file and of none. Its policy
// lets it frame Zonewiki's own files alone, the external-content setting's
// hosts not among them, and nothing frame it.
func TestTheViewOfAnHTMLUploadIsForWhoGetsTheUpload(t *testing.T) {
	t.Parallel()
	wk, ask := partWiki(t)
	text := "<h1>Sales</h1>"
	const ofTask = "/uploads/_tasks/" + taskCopyID
	for _, folder := range []string{layouttest.Space("dev"), layouttest.Own("alice")} {
		tasks := `[{"id":"` + taskCopyID + `","title":"T","created_at":"2026-01-01T00:00:00Z"}]`
		wikitest.ByHand(t, wk, layouttest.TasksFile(folder), &tasks)
		wikitest.ByHand(t, wk, layouttest.TaskUpload(folder, taskCopyID, "a report.html"), &text)
	}
	for _, folder := range []string{layouttest.Main, layouttest.Space("dev"), layouttest.Own("alice")} {
		for _, name := range []string{"a report.html", "note.txt"} {
			wikitest.ByHand(t, wk, layouttest.Uploads(folder, name), &text)
		}
	}
	for path, forBob := range map[string]bool{"/uploads/main/a%20report.html": true, "/uploads/dev/a%20report.html": true, "/uploads/~alice/a%20report.html": false,
		ofTask + "@dev/a%20report.html": true, ofTask + "@~/alice/home/a%20report.html": false} {
		code, body := ask("alice", "GET", "/view"+path, nil, nil)
		wikitest.ExpectIn(t, body, `<iframe src="`+path+`" title="a report.html" width="100%" sandbox="allow-scripts" referrerpolicy="same-origin">`)
		if code != http.StatusOK || strings.Contains(body, "<script") {
			t.Errorf("%s: %d %.200q", path, code, body)
		}
		if code, _ := ask("bob", "GET", "/view"+path, nil, nil); (code == http.StatusOK) != forBob || !forBob && code != http.StatusNotFound {
			t.Errorf("bob: %s: %d", path, code)
		}
	}
	_, none := ask("bob", "GET", "/view/uploads/~alice/a%20report.html", nil, nil)
	for _, path := range []string{ofTask + "@main/a%20report.html", "/uploads/main/note.txt", "/uploads/main/none.html", "/uploads/none/a%20report.html", "/page/main/index", "/"} {
		if code, body := ask("alice", "GET", "/view"+path, nil, nil); code != http.StatusNotFound || body != none {
			t.Errorf("%s: %d %.80q", path, code, body)
		}
	}
	wk.Store.Settings().External = []string{"*"}
	got := gatesDo(t, web(wk).NewHandler(), "GET", "localhost:5080", "/view/uploads/main/a%20report.html", http.Header{"Cookie": {gateSession(t, wk, "alice").String()}}, nil)
	if csp := got.Header().Get("Content-Security-Policy"); csp != "default-src 'none'; style-src 'self'; font-src 'self'; img-src 'self'; frame-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'" {
		t.Errorf("the view's policy: %s", csp)
	}
}

// Its scripts run in the frame of its own view alone: a frame that comes
// from anywhere else, or doesn't say, gets the file without them.
func TestAnHTMLUploadsScriptsRunInItsViewAlone(t *testing.T) {
	t.Parallel()
	wk, _ := partWiki(t)
	text := "<h1>Sales</h1>"
	wikitest.ByHand(t, wk, layouttest.Uploads(layouttest.Main, "a report.html"), &text)
	h, cookie := web(wk).NewHandler(), gateSession(t, wk, "alice").String()
	const at, view = "/uploads/main/a%20report.html", "http://localhost:5080/view/uploads/main/a%20report.html"
	for _, c := range []struct {
		dest, referer string
		runs          bool
	}{
		{"iframe", view, true},
		{"iframe", "", false},
		{"iframe", "http://localhost:5080/page/main/report", false},
		{"iframe", "http://localhost:5080/page/main/x?" + view, false},
		{"iframe", "http://localhost:5080/view/uploads/main/other.html", false},
		{"iframe", "http://localhost:5080" + at, false},
		{"iframe", "http://elsewhere.example/view" + at, false},
		{"iframe", "http://[", false},
		{"", view, false},
	} {
		header := http.Header{"Cookie": {cookie}, "Referer": {c.referer}}
		if c.dest != "" {
			header["Sec-Fetch-Dest"] = []string{c.dest}
		}
		csp := gatesDo(t, h, "GET", "localhost:5080", at, header, nil).Header().Get("Content-Security-Policy")
		if !strings.HasPrefix(csp, "sandbox") || strings.HasPrefix(csp, "sandbox allow-scripts;") != c.runs {
			t.Errorf("%q from %s: %s", c.dest, c.referer, csp)
		}
	}
}

// Of a page's texts the view alone frames an HTML upload; the search's
// preview and the editor's have a link to it. Its view is opened at the
// address a visitor reaches, whichever form the page wrote.
func TestAPagesViewAloneFramesItsHTMLUpload(t *testing.T) {
	t.Parallel()
	wk, ask := partWiki(t)
	text, page := "<h1>Sales</h1>", "# Report\n\n![Sales by month|1920](_assets/report.html)\n\n![old](/_assets/report.html)\n"
	wikitest.ByHand(t, wk, layouttest.Uploads(layouttest.Main, "report.html"), &text)
	wikitest.ByHand(t, wk, layouttest.Main+"/report.md", &page)
	_, view := ask("alice", "GET", "/page/main/report", nil, nil)
	wikitest.ExpectIn(t, view, `<figure class="html-file" data-width="1920">`, `<iframe src="/uploads/main/report.html" title="Sales by month"`, `<a href="/view/uploads/main/report.html" title="By itself, its scripts running">Open</a>`)
	plaintest.ExpectNot(t, view, `"/view/_assets/`)
	_, preview := ask("alice", "GET", "/api/page-preview/main/report", nil, nil)
	wikitest.ExpectIn(t, preview, "Sales by month")
	plaintest.ExpectNot(t, preview, "<iframe", "<img")
	r := httptest.NewRequest("POST", "http://localhost:5080/api/preview?page=main/report", strings.NewReader(page))
	r.Header.Set("Origin", "http://localhost:5080")
	r.Header.Set("Cookie", gateSession(t, wk, "alice").String())
	w := httptest.NewRecorder()
	web(wk).NewHandler().ServeHTTP(w, r)
	preview = w.Body.String()
	wikitest.ExpectIn(t, preview, "Sales by month")
	plaintest.ExpectNot(t, preview, "<iframe", "<img")
}
