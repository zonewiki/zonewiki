package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/pages"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// shareFilesWiki: shareWebWiki with files in dev's uploads, each its name as
// its text, and dev/clients/acme's pages showing some of them.
func shareFilesWiki(t *testing.T) (*wiki.Wiki, *Server) {
	t.Helper()
	wk, sv := shareWebWiki(t)
	wk.Store.Settings().External = []string{"https://pictures.example"} // no answer of a share's names it
	for _, name := range []string{"pic.png", "a & b's.png", "draw.svg", "page.html", "notes.txt", "code.js", "report.pdf", "film.mp4", "beside.png"} {
		wikitest.ByHand(t, wk, "dev/_assets/"+name, &name)
	}
	for rel, text := range map[string]string{
		"dev/clients/acme/index": "# Start\n\n![x](/uploads/dev/pic.png) ![x](/uploads/dev/never.png)\n\n![x](/uploads/dev/page.html)\n\n" +
			"![x](/uploads/dev/a%20&%20b's.png) [x](/uploads/dev/draw.svg) [x](/uploads/dev/notes.txt) [x](/uploads/dev/code.js) [x](/uploads/dev/report.pdf) [x](/uploads/dev/film.mp4)\n",
		"dev/clients/acme/next": "# Next\n\n![x](/uploads/dev/beside.png)\n",
	} {
		wikitest.ByHand(t, wk, rel+".md", &text)
	}
	return wk, sv
}

// shareFileGet asks for path below the wiki's top, and checks what each answer
// of a share's says and leaves out, whatever it is.
func shareFileGet(t *testing.T, sv *Server, method, path string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	w := gatesDo(t, sv.NewHandler(), method, "localhost:5080", path, header, nil)
	for name, want := range map[string]string{
		"Cache-Control": "no-store", "Referrer-Policy": "no-referrer", "X-Robots-Tag": "noindex, nofollow, noarchive",
		"X-Content-Type-Options": "nosniff", "Last-Modified": "", "Set-Cookie": "", "Location": "",
	} {
		if got := w.Header().Get(name); got != want {
			t.Errorf("%s %s, %d: %s is %q, want %q", method, path, w.Code, name, got, want)
		}
	}
	for name, values := range w.Header() {
		plaintest.ExpectNot(t, name+": "+strings.Join(values, " "), "dev", "alice", "clients", "acme", "/share/", "pictures.example")
	}
	return w
}

// A page's file comes with the type it has at its own address, sealed as
// there, and an HTML file never with its scripts.
func TestASharedPagesFilesAreServedAsUploads(t *testing.T) {
	t.Parallel()
	wk, sv := shareFilesWiki(t)
	page, _ := wikitest.ShareLink(t, wk, "dev/clients/acme/index", false)
	folder, _ := wikitest.ShareLink(t, wk, "dev/clients/acme", true)
	signedIn := gateSession(t, wk, "alice").String()
	for token, on := range map[string]string{page: "", folder: "?on=index"} {
		at := "/share/" + token + "/file/"
		body := shareWebGet(t, sv, token).Body.String()
		for _, says := range []string{`<img src="` + at + `pic.png` + on + `"`, `<iframe src="` + at + `page.html` + on + `"`, at + "a%20%26%20b%27s.png" + on + `"`, "(an image)"} {
			if !strings.Contains(body, says) {
				t.Errorf("%q isn't in %s", says, body)
			}
		}
		plaintest.ExpectNot(t, body, "never", "/uploads/", "/view/")
		for file, name := range map[string]string{
			"pic.png": "pic.png", "a%20&%20b's.png": "a & b's.png", "draw.svg": "draw.svg", "page.html": "page.html",
			"notes.txt": "notes.txt", "code.js": "code.js", "report.pdf": "report.pdf", "film.mp4": "film.mp4",
		} {
			for _, dest := range []string{"", "iframe", "image", "document"} {
				header := http.Header{}
				if dest != "" {
					header = partHeader(dest)
				}
				w := shareFileGet(t, sv, "GET", at+file+on, header)
				if w.Code != http.StatusOK || w.Body.String() != name {
					t.Fatalf("%s as %q: %d %s", file, dest, w.Code, w.Body)
				}
				header.Set("Cookie", signedIn)
				own := gatesDo(t, sv.NewHandler(), "GET", "localhost:5080", "/uploads/dev/"+file, header, nil)
				for _, h := range []string{"Content-Type", "Content-Disposition", "X-Frame-Options"} {
					if got, want := w.Header().Get(h), own.Header().Get(h); got != want || own.Code != http.StatusOK {
						t.Errorf("%s as %q: %s is %q, at its own address %q", file, dest, h, got, want)
					}
				}
				policy := w.Header().Get("Content-Security-Policy")
				if sealed := file == "page.html" && dest != "image" && dest != "document" || file == "draw.svg"; sealed != strings.HasPrefix(policy, "sandbox") ||
					!sealed && policy != shareCSP+"; frame-ancestors 'self'" {
					t.Errorf("%s as %q: its policy is %s", file, dest, policy)
				}
			}
		}
		// The Referer that lets it run them in the wiki's own view of an HTML file.
		w := shareFileGet(t, sv, "GET", at+"page.html"+on, http.Header{"Sec-Fetch-Dest": {"iframe"}, "Referer": {"http://localhost:5080/view" + at + "page.html"}})
		if policy := w.Header().Get("Content-Security-Policy"); !strings.HasPrefix(policy, "sandbox;") || strings.Contains(policy, "allow-scripts") {
			t.Errorf("an HTML file runs its scripts: %s", policy)
		}
	}
}

// A file is served exactly where the page a stranger gets has its address: not
// one that the text names and the page doesn't show, and each one it shows, by
// that very address.
func TestASharedFileIsServedWhereThePageShowsIt(t *testing.T) {
	t.Parallel()
	wk, sv := shareFilesWiki(t)
	longer := "pic.png.png"
	wikitest.ByHand(t, wk, "dev/_assets/"+longer, &longer)
	token, _ := wikitest.ShareLink(t, wk, "dev/clients/plan", false)
	at := "/share/" + token + "/file/"
	given := regexp.MustCompile(regexp.QuoteMeta(at) + `[A-Za-z0-9_.~%-]+`)
	const u = "/uploads/dev/pic.png"
	for _, c := range []struct {
		text  string
		shown bool
	}{
		{"![x](U)", true},
		{"[x](U)", true},
		{"![x](<U> 'a title')", true},
		{"![x](../_assets/pic.png)", true},
		{"![x](http://localhost:5080U)", true},
		{"![x](U?v=1#p)", true},
		{"[![x](U)](https://e.example)", true},
		{"# On ![x](U)", true},
		{"- [ ] ![x](U)", true},
		{"<img src='U'>", true},
		{"<a href=U>k</a>", true},
		{"<video poster='U' src='/uploads/dev/film.mp4'></video>", true},
		{"<audio src='U'></audio>", true},
		{`<img alt=" src=" src="U">`, true}, // a value that reads as the start of another attribute
		{"<pre><img src='U'></pre>", true},
		{"<code>![x](U)</code>", true}, // drawn: a tag makes no code of Markdown
		{"<img src='/uploads/dev/film.mp4' srcset='U 2x, /uploads/dev/film.mp4 3x'>", true},
		{"<svg><image href='U'/></svg>", true},
		{"<svg><image xlink:href='U'/></svg>", true},
		{"![x](U) and `![x](U)`", true},
		{"![x][r]\n\n[r]: U", true},
		{"[^1]\n\n[^1]: ![x](U)", true},
		{"| a |\n|---|\n| ![x](U) |", true},
		{"![x](U) ![x](U.png)", true},
		{"<img src='/uploads/dev/film.mp4' srcset='/uploads/dev/film.mp4 2x,U 3x'>", true},

		{"![x](U.png)", false},                 // its name is the start of the one shown
		{"<embed src='U'> ![x](U.png)", false}, // … and it was given an address, left out at the end
		{"T\n\n    ![x](U)", false},
		{"[r]: U", false},
		{"[^1]: ![x](U)", false},
		{"| a |\n|---|\n| b | ![x](U) |", false},
		{"<?php ![x](U) ?>", false},
		{"<![CDATA[ ![x](U) ]]>", false},
		{"<!X ![x](U)>", false},
		{"<!DOCTYPE <img src='U'>>", false},
		{`\[x](U)`, false},
		{"<pre>\n![x](U)\n</pre>", false},
		{"<div style='background:url(U)'>z</div>", false}, // a style's files are no links
		{"<style>a{background:url(U)}</style>", false},
		{"<img src='/x' src='U'>", false},
		{"<img srcset='U 2x'>", false},
		{"<img src='/uploads/dev/film.mp4' srcset='U 2x, https://e.example/x.png 3x'>", false},
		{"<embed src='U'>", false},
		{"<object data='U'></object>", false},
		{"<svg><use xlink:href='U'/></svg>", false},
		{"<svg><use href='U'/></svg>", false},
		{"<math href='U'>1</math>", false},
		{"<div title='U'>z</div>", false},
		{"[x](https://e.example 'U')", false},
		{"<embed src='U'> <div style='background:url(U)'>z</div>", false}, // nor where the embed made it one of the page's files
		{"<embed src='U'> <style>a{background:url(U)}</style>", false},
	} {
		named := strings.ReplaceAll(c.text, "U", u)
		texts := map[string]string{"text": "# P\n\n" + named + "\n"}
		if !strings.Contains(named, "\n") {
			texts["sources"] = "---\nsources:\n  - '" + strings.ReplaceAll(named, "'", "''") + "'\n---\n# P\n"
		}
		for where, text := range texts {
			wikitest.ByHand(t, wk, "dev/clients/plan.md", &text)
			body, shown := shareWebGet(t, sv, token).Body.String(), false
			for _, addr := range given.FindAllString(body, -1) {
				name := strings.TrimPrefix(addr, at)
				shown = shown || name == "pic.png"
				if w := shareFileGet(t, sv, "GET", addr, nil); w.Code != http.StatusOK || w.Body.String() != name {
					t.Errorf("%s in %s: the page shows %s: %d", named, where, name, w.Code)
				}
			}
			if shown != c.shown {
				t.Errorf("%s in %s: shown %v: %s", named, where, shown, body)
			}
			if w := shareFileGet(t, sv, "GET", at+"pic.png", nil); (w.Code == http.StatusOK) != c.shown {
				t.Errorf("%s in %s: %d, shown %v", named, where, w.Code, c.shown)
			}
		}
	}
	// Given an address that the last gate drops, and that address as words: who
	// wrote the page knows it.
	for _, words := range []string{"A", "`A`", "## A", "![A](/uploads/dev/film.mp4)", "<b title='A'>b</b>", "```\n<img src=\"A\">\n```", " src=\"A\"", `<b title=" src=">A</b> <b title="z">q</b>`} {
		text := "# P\n\n<embed src='" + u + "'>\n\n" + strings.ReplaceAll(words, "A", at+"pic.png") + "\n"
		wikitest.ByHand(t, wk, "dev/clients/plan.md", &text)
		if body := shareWebGet(t, sv, token).Body.String(); !strings.Contains(body, at+"pic.png") && words == "A" {
			t.Errorf("%s: its address isn't in the page, the test asks nothing: %s", words, body)
		}
		if w := shareFileGet(t, sv, "GET", at+"pic.png", nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: a file whose address is only words: %d", words, w.Code)
		}
	}
	// … or as a part of another site's address, which opens that site.
	for _, link := range []string{"https://e.example/?A", "https://e.exampleA", "https://e.example/#A", "mailto:a@e.example?body=A"} {
		link = strings.ReplaceAll(link, "A", at+"pic.png")
		text := "# P\n\n<a href='" + link + "'>w</a> <embed src='" + u + "'>\n"
		wikitest.ByHand(t, wk, "dev/clients/plan.md", &text)
		if w := shareFileGet(t, sv, "GET", at+"pic.png", nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: a file whose address is only within another: %d", link, w.Code)
		}
		if body := shareWebGet(t, sv, token).Body.String(); strings.HasPrefix(link, "https://e.example/?") && !strings.Contains(body, link) {
			t.Errorf("%s isn't in the page, the test asks nothing: %s", link, body)
		}
	}
	// Shown when it was opened, and only named by the time it is sent.
	for _, c := range []struct {
		before, after string
		status        int
	}{
		{"![x](U)\n", "![x](U)\n\nMore.\n", http.StatusOK},
		{"![x](U)\n", "T\n\n    ![x](U)\n", http.StatusNotFound},
		{"---\nsources:\n  - '[x](U)'\n---\n# P\n", "---\nsources:\n  - '`U`'\n---\n# P\n", http.StatusNotFound},
	} {
		before, after := strings.ReplaceAll(c.before, "U", u), strings.ReplaceAll(c.after, "U", u)
		wikitest.ByHand(t, wk, "dev/clients/plan.md", &before)
		r, w := httptest.NewRequest("GET", at+"pic.png", nil), httptest.NewRecorder()
		r.SetPathValue("token", token)
		r.SetPathValue("name", "pic.png")
		sv.byShare(func(o *pages.OpenedShare, asked shareAsked) (shareAnswer, error) {
			answer, err := sv.shareFile(o, asked)
			if err != nil {
				t.Errorf("not opened: %v", err)
			}
			wikitest.ByHand(t, wk, "dev/clients/plan.md", &after)
			return answer, err
		})(w, r)
		if w.Code != c.status {
			t.Errorf("the page by then %q: %d, want %d", after, w.Code, c.status)
		}
	}
}

// Parts of a file, its headers alone and "not changed" are answered, only
// while the link is good.
func TestASharedFileInParts(t *testing.T) {
	t.Parallel()
	wk, sv := shareFilesWiki(t)
	token, id := wikitest.ShareLink(t, wk, "dev/clients/acme/index", false)
	at := "/share/" + token + "/file/film.mp4"
	whole := shareFileGet(t, sv, "GET", at, nil)
	kept := http.Header{"If-None-Match": {whole.Header().Get("ETag")}}
	// Who has the link and the file can't work its ETag out from a guessed time,
	// which would say when the file was put there.
	own, err := os.Open(filepath.Join(wk.Store.Cfg.Data, "dev/_assets/film.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	guessed := httptest.NewRecorder()
	serveOpened(guessed, httptest.NewRequest("GET", at, nil), own, "film.mp4", "", at)
	if got := whole.Header().Get("ETag"); got == "" || got == guessed.Header().Get("ETag") {
		t.Errorf("its ETag %q tells its time", got)
	}
	for _, c := range []struct {
		method string
		header http.Header
		status int
		body   string
	}{
		{"GET", http.Header{"Range": {"bytes=0-3"}}, http.StatusPartialContent, "film"},
		{"GET", http.Header{"Range": {"bytes=900-"}}, http.StatusRequestedRangeNotSatisfiable, "invalid range: failed to overlap\n"},
		{"HEAD", nil, http.StatusOK, ""},
		{"GET", kept, http.StatusNotModified, ""},
	} {
		if w := shareFileGet(t, sv, c.method, at, c.header); w.Code != c.status || w.Body.String() != c.body {
			t.Errorf("%s %v: %d %q, want %d %q", c.method, c.header, w.Code, w.Body, c.status, c.body)
		}
	}
	wikitest.EndShare(t, wk, id)
	if w := shareFileGet(t, sv, "GET", at, kept); w.Code != http.StatusNotFound {
		t.Errorf("not changed, of an ended link: %d", w.Code)
	}
}

// Every file a link doesn't show answers as a link that shows nothing, byte
// for byte and header for header, whatever the reason.
func TestEveryFileNotSharedAnswersAlike(t *testing.T) {
	t.Parallel()
	wk, sv := shareFilesWiki(t)
	token, _ := wikitest.ShareLink(t, wk, "dev/clients/acme/index", false)
	folder, _ := wikitest.ShareLink(t, wk, "dev/clients/acme", true)
	ended, id := wikitest.ShareLink(t, wk, "dev/clients/acme/index", false)
	wikitest.EndShare(t, wk, id)
	wikitest.ByHand(t, wk, "dev/_assets/report.pdf", nil)
	text := "![x](/uploads/dev/pic.png)\n"
	wikitest.ByHand(t, wk, "dev/moving.md", &text)
	moving, _ := wikitest.ShareLink(t, wk, "dev/moving", false)
	if w := shareFileGet(t, sv, "GET", "/share/"+moving+"/file/pic.png", nil); w.Code != http.StatusOK {
		t.Fatalf("a file of a link about to move: %d", w.Code)
	}
	wikitest.LiftShare(t, wk, "dev/moving")
	signedIn := partHeader("image")
	signedIn.Set("Cookie", gateSession(t, wk, "alice").String())
	if w := shareFileGet(t, sv, "GET", "/share/"+folder+"/file/beside.png?on=next", nil); w.Code != http.StatusOK || w.Body.String() != "beside.png" {
		t.Fatalf("another page's file: %d %s", w.Code, w.Body)
	}
	dead := shareWebGet(t, sv, "x")
	for _, path := range []string{
		token + "/file/beside.png", token + "/file/never.png", token + "/file/report.pdf", token + "/file/pic.png?on=index", token + "/file/clients%2fpic.png",
		folder + "/file/beside.png", folder + "/file/beside.png?on=index", folder + "/file/pic.png?on=next", folder + "/file/pic.png?on=never", folder + "/file/pic.png?on=../plan",
		ended + "/file/pic.png", moving + "/file/pic.png", "x/file/pic.png", strings.Repeat("a", shareTokenMax+1) + "/file/pic.png",
	} {
		for _, header := range []http.Header{nil, partHeader("image"), partHeader("iframe"), signedIn} {
			w := shareFileGet(t, sv, "GET", "/share/"+path, header)
			if w.Code != http.StatusNotFound || w.Body.String() != dead.Body.String() || len(w.Header()) != len(dead.Header()) {
				t.Errorf("%s: %d %v %s", path, w.Code, w.Header(), w.Body)
			}
			for name := range dead.Header() {
				if got, want := w.Header().Get(name), dead.Header().Get(name); got != want {
					t.Errorf("%s: %s is %q, want %q", path, name, got, want)
				}
			}
		}
	}
}

// shareFileReader: a reader so slow that all of a link's turns are taken by
// others before the first byte reaches it.
type shareFileReader struct {
	*httptest.ResponseRecorder
	begins func()
}

func (w shareFileReader) Write(b []byte) (int, error) {
	w.begins()
	return w.ResponseRecorder.Write(b)
}

func TestASharedFileOnItsWayHoldsNoTurn(t *testing.T) {
	t.Parallel()
	wk, sv := shareFilesWiki(t)
	token, _ := wikitest.ShareLink(t, wk, "dev/clients/acme/index", false)
	began := false
	w := shareFileReader{httptest.NewRecorder(), func() {
		began = true
		for range shareSlotsAll / 2 {
			free, ok := sv.shareFileSlots.Take(token)
			if !ok {
				t.Fatal("the file being sent holds a turn")
			}
			defer free()
		}
	}}
	r := httptest.NewRequest("GET", "/share/"+token+"/file/film.mp4", nil)
	r.Host = "localhost:5080"
	sv.NewHandler().ServeHTTP(w, r)
	if !began || w.Code != http.StatusOK || w.Body.String() != "film.mp4" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
