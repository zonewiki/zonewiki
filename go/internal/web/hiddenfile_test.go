package web

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// hiddenFileWiki: partWiki with dev's folder not for sharing, a file in it
// and one in the main space.
func hiddenFileWiki(t *testing.T) (*wiki.Wiki, http.Handler) {
	t.Helper()
	wk, _ := partWiki(t)
	for _, folder := range []string{layouttest.Space("dev"), layouttest.Main} {
		for _, name := range []string{"quince.png", "quince.html"} {
			text := "bytes of " + folder
			wikitest.ByHand(t, wk, layouttest.Uploads(folder, name), &text)
		}
	}
	wk.Store.Settings().NoshareFolder = []string{"dev/"}
	return wk, web(wk).NewHandler()
}

// hiddenFileAsk: the GET (or what method says) of path by who, in sharing mode or not.
func hiddenFileAsk(t *testing.T, wk *wiki.Wiki, h http.Handler, who, method, path, sharing string, header http.Header) (code int, body string, head http.Header) {
	t.Helper()
	hd := http.Header{"Cookie": {gateSession(t, wk, who).String() + "; " + sharingCookie + "=" + sharing}}
	for k, v := range header {
		hd[k] = v
	}
	w := gatesDo(t, h, method, "localhost:5080", path, hd, nil)
	return w.Code, w.Body.String(), w.Header()
}

const (
	hiddenFilePageAccept    = "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	hiddenFilePictureAccept = "image/avif,image/webp,image/*,*/*;q=0.8"
)

// In sharing mode a file of a folder not for sharing is shown as a part of
// a page alone: opened by itself, at each of its addresses, it answers
// "Hidden file", without its name, and no 2xx, which a Download link would
// save under that name. Any word a browser may say that isn't known to be
// a page's part hides it. Out of sharing mode, and for a file of another
// folder, nothing changes.
func TestAFileNotForSharingIsHiddenWhenOpened(t *testing.T) {
	t.Parallel()
	wk, h := hiddenFileWiki(t)
	dest := func(d string) http.Header { return http.Header{"Sec-Fetch-Dest": {d}} }
	accept := func(a string) http.Header { return http.Header{"Accept": {a}} }
	type ask struct {
		name   string
		header http.Header
		hides  bool
	}
	asks := []ask{
		{"a page opened", dest("document"), true},
		{"a word of later", dest("someday"), true},
		{"a style", dest("style"), true},
		{"nothing said", nil, true},
		{"an empty Accept", accept(""), true},
		{"a page's Accept", accept(hiddenFilePageAccept), true},
		{"a page's Accept in capitals", accept("TEXT/HTML"), true},
		{"a picture's Accept", accept(hiddenFilePictureAccept), false},
		{"any Accept", accept("*/*"), false},
		{"document, with a picture's Accept", http.Header{"Sec-Fetch-Dest": {"document"}, "Accept": {hiddenFilePictureAccept}}, true},
	}
	for _, part := range strings.Fields("image audio video track iframe frame embed object empty") {
		asks = append(asks, ask{part, dest(part), false})
	}
	// the file is asked for as it was: neither a range nor "not changed" gets past
	const never = "Fri, 01 Jan 2100 00:00:00 GMT"
	asks = append(asks,
		ask{"a range", http.Header{"Sec-Fetch-Dest": {"document"}, "Range": {"bytes=0-3"}}, true},
		ask{"if changed", http.Header{"Sec-Fetch-Dest": {"document"}, "If-Modified-Since": {never}}, true})
	for _, path := range []string{"/uploads/dev/quince.png", "/spaces/dev/_assets/quince.png", "/uploads/dev/quince.html", "/uploads/main/quince.png"} {
		for _, a := range asks {
			for _, method := range []string{"GET", "HEAD"} {
				plain, was, wasHead := hiddenFileAsk(t, wk, h, "alice", method, path, "0", a.header)
				code, body, head := hiddenFileAsk(t, wk, h, "alice", method, path, "1", a.header)
				if plain >= 400 {
					t.Fatalf("%s %s as %s, not sharing: %d", method, path, a.name, plain)
				}
				if !a.hides || strings.Contains(path, "main") {
					if code != plain || body != was || !maps.EqualFunc(head, wasHead, slices.Equal[[]string]) {
						t.Errorf("%s %s as %s: %d %.60q in sharing mode, else %d %.60q", method, path, a.name, code, body, plain, was)
					}
					continue
				}
				hiddenFileSaid(t, method+" "+path+" as "+a.name, method, code, body, head)
			}
		}
	}
}

// hiddenFileSaid: the answer is "Hidden file", kept by no cache, and names no file.
func hiddenFileSaid(t *testing.T, asked, method string, code int, body string, head http.Header) {
	t.Helper()
	if code != http.StatusForbidden || head.Get("Cache-Control") != "no-store" || head.Get("Content-Disposition") != "" ||
		method == "GET" && !strings.Contains(body, "<h1>Hidden file</h1>") {
		t.Errorf("%s: %d %v %.80q; want Hidden file", asked, code, head, body)
	}
	if csp := head.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self';") || !strings.Contains(csp, "frame-ancestors 'none'") || head.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("%s: without a page's security headers: %v", asked, head)
	}
	if strings.Contains(body, "quince") || strings.Contains(body, "bytes of") {
		t.Errorf("%s: the answer names the file or has its bytes", asked)
	}
}

// The view of an HTML file is a window of its own, whatever it is asked as.
func TestTheViewOfAFileNotForSharingIsHidden(t *testing.T) {
	t.Parallel()
	wk, h := hiddenFileWiki(t)
	for _, d := range []string{"document", "empty", ""} {
		header := http.Header{}
		if d != "" {
			header["Sec-Fetch-Dest"] = []string{d}
		}
		for _, path := range []string{"/view/uploads/dev/quince.html", "/view/spaces/dev/_assets/quince.html"} {
			if code, body, _ := hiddenFileAsk(t, wk, h, "alice", "GET", path, "0", header); code != 200 || !strings.Contains(body, "quince.html") {
				t.Errorf("%s as %q, not sharing: %d", path, d, code)
			}
			code, body, head := hiddenFileAsk(t, wk, h, "alice", "GET", path, "1", header)
			hiddenFileSaid(t, path, "GET", code, body, head)
		}
		if code, _, _ := hiddenFileAsk(t, wk, h, "alice", "GET", "/view/uploads/main/quince.html", "1", header); code != 200 {
			t.Errorf("the main space's view as %q: %d", d, code)
		}
	}
}

// Sharing mode tells no one more of a file: who doesn't see its space, a
// name no upload has and a file of an ended space are 404 as without it;
// and to who sees the space a file that isn't there answers as one that is.
func TestAHiddenFileTellsNothingOfWhatIsThere(t *testing.T) {
	t.Parallel()
	wk, h := hiddenFileWiki(t)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev", "carol:")
	wk.Store.Settings().NoshareFolder = []string{"dev/", "fir/"}
	gitDoorSpaceFile(t, wk, "fir", "title = Fir\nmembers = alice:owns\nended = yes\n")
	text := "bytes of fir"
	wikitest.ByHand(t, wk, layouttest.Uploads(layouttest.Space("fir"), "quince.png"), &text)
	opened := http.Header{"Sec-Fetch-Dest": {"document"}}
	for _, c := range []struct{ who, path string }{
		{"carol", "/uploads/dev/quince.png"},
		{"carol", "/view/uploads/dev/quince.html"},
		{"alice", "/uploads/dev/.quince"},
		{"alice", "/uploads/fir/quince.png"},
		{"alice", "/view/uploads/fir/quince.html"},
	} {
		code, was, _ := hiddenFileAsk(t, wk, h, c.who, "GET", c.path, "0", opened)
		now, body, _ := hiddenFileAsk(t, wk, h, c.who, "GET", c.path, "1", opened)
		if code != 404 || now != 404 || body != was {
			t.Errorf("%s at %s: %d, in sharing mode %d %.80q; want one 404", c.who, c.path, code, now, body)
		}
	}
	_, there, _ := hiddenFileAsk(t, wk, h, "alice", "GET", "/uploads/dev/quince.png", "1", opened)
	code, gone, head := hiddenFileAsk(t, wk, h, "alice", "GET", "/uploads/dev/other.png", "1", opened)
	hiddenFileSaid(t, "a file that isn't there", "GET", code, gone, head)
	if gone != there {
		t.Error("a hidden file that isn't there answers otherwise than one that is")
	}
}

// An uploaded .md file with a noshare tag in its text is hidden when opened
// by itself, wherever it is; one without is not, nor another file beside it
// (quince.pdf of quince.pdf.md), and one that isn't there is 404 as ever.
func TestAnUploadWithANoshareTagIsHiddenWhenOpened(t *testing.T) {
	t.Parallel()
	wk, h := hiddenFileWiki(t)
	for name, text := range map[string]string{"quince.md": "---\ntags: noshare\n---\nbytes of main", "pear.md": "# Pear\n",
		"quince2.MD": "---\ntags: noshare\n---\nbytes of main", "pear.txt": "Pear\n", "pear.txt.md": "---\ntags: noshare\n---\nbytes of main"} {
		wikitest.ByHand(t, wk, layouttest.Uploads(layouttest.Main, name), &text)
	}
	opened := http.Header{"Sec-Fetch-Dest": {"document"}}
	for path, want := range map[string]int{"/uploads/main/quince.md": 200, "/uploads/main/quince2.MD": 200, "/uploads/main/pear.md": 200, "/uploads/main/pear.txt": 200, "/uploads/main/gone.md": 404} {
		if code, _, _ := hiddenFileAsk(t, wk, h, "alice", "GET", path, "0", opened); code != want {
			t.Errorf("%s, not sharing: %d, want %d", path, code, want)
		}
		code, body, head := hiddenFileAsk(t, wk, h, "alice", "GET", path, "1", opened)
		if strings.Contains(path, "quince") {
			hiddenFileSaid(t, path, "GET", code, body, head)
		} else if code != want {
			t.Errorf("%s in sharing mode: %d, want %d", path, code, want)
		}
	}
}
