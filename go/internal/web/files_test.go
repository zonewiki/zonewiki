package web

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonefiles"
	"zonewiki/internal/content"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// builtInOnly: the test serves the binary's own copies of the browser code
// and the docs, as a binary with no public/ beside it does.
func builtInOnly(t *testing.T) {
	t.Helper()
	oldPublic, oldDocs := content.PublicDir, content.DocsDir
	content.PublicDir, content.DocsDir = "", ""
	t.Cleanup(func() { content.PublicDir, content.DocsDir = oldPublic, oldDocs })
}

// fetch: GET path from srv as a browser on localhost would, with headers
// (name, value, …); the response and its body.
func fetch(t *testing.T, srv *httptest.Server, path string, headers ...string) (*http.Response, []byte) {
	t.Helper()
	req, _ := http.NewRequest("GET", srv.URL+path, nil)
	req.Host = "localhost:5000" // the Host check's
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	// The transport would ask for gzip itself and unpack it out of sight.
	resp, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, body
}

// Without a public/ folder, Zonewiki serves the binary's copy as it serves the
// folder: each file with its type and time (so a browser asks again only
// when it changed), the vendored scripts and styles gzipped and kept a day,
// nothing that isn't a file in it.
func TestServesTheBuiltInBrowserCode(t *testing.T) {
	wk := wikitest.New(t, nil)
	builtInOnly(t)
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()

	// Each file as the folder serves it: the same type, headers and bytes.
	folder, _ := filepath.Abs(filepath.Join("..", "..", "..", "public"))
	fromFolder := func(path string, headers ...string) (*http.Response, []byte) {
		content.PublicDir = folder
		defer func() { content.PublicDir = "" }()
		return fetch(t, srv, path, headers...)
	}
	for path, typ := range map[string]string{
		"/public/style.css":     "text/css",
		"/public/zonewiki.js":   "text/javascript",
		"/public/favicon.svg":   "image/svg+xml",
		"/public/icon-192.png":  "image/png",
		"/public/manifest.json": "application/json",
		"/public/vendor/source-serif/source-serif-4-latin.woff2": "font/woff2",
		"/public/vendor/mermaid/mermaid.min.js":                  "text/javascript",
		"/public/vendor/katex/LICENSE":                           "text/plain",
	} {
		for _, enc := range []string{"", "gzip"} {
			resp, body := fetch(t, srv, path, "Accept-Encoding", enc)
			disk, diskBody := fromFolder(path, "Accept-Encoding", enc)
			if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), typ) || !bytes.Equal(body, diskBody) {
				t.Errorf("%s (%s): %d %q, %d bytes, from the folder %d", path, enc, resp.StatusCode, resp.Header.Get("Content-Type"), len(body), len(diskBody))
			}
			for _, h := range []string{"Content-Type", "Content-Encoding", "Cache-Control", "Vary", "Content-Length", "Accept-Ranges"} {
				if resp.Header.Get(h) != disk.Header.Get(h) {
					t.Errorf("%s (%s): %s %q, from the folder %q", path, enc, h, resp.Header.Get(h), disk.Header.Get(h))
				}
			}
		}
		resp, _ := fetch(t, srv, path)
		modified := resp.Header.Get("Last-Modified")
		if modified == "" {
			t.Errorf("%s: no Last-Modified", path)
		}
		if resp, _ := fetch(t, srv, path, "If-Modified-Since", modified); resp.StatusCode != http.StatusNotModified {
			t.Errorf("%s again: %d, not 304", path, resp.StatusCode)
		}
	}
	if resp, _ := fetch(t, srv, "/public/style.css"); resp.Header.Get("Cache-Control") != "" {
		t.Errorf("style.css kept without asking: %q", resp.Header.Get("Cache-Control"))
	}

	// A vendored library's style, gzipped for a browser that takes it.
	const katex = "/public/vendor/katex/katex.min.css"
	want, _ := os.ReadFile(filepath.Join("..", "..", "..", filepath.FromSlash(katex)))
	resp, body := fetch(t, srv, katex, "Accept-Encoding", "gzip, br")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "gzip" ||
		resp.Header.Get("Content-Type") != "text/css; charset=utf-8" ||
		resp.Header.Get("Cache-Control") != "public, max-age=86400" || resp.Header.Get("Vary") != "Accept-Encoding" {
		t.Fatalf("gzipped: %d %v", resp.StatusCode, resp.Header)
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := io.ReadAll(zr); !bytes.Equal(got, want) || len(body) >= len(want) {
		t.Errorf("gzipped: %d bytes unpacked to %d, want %d", len(body), len(got), len(want))
	}
	if resp, _ := fetch(t, srv, katex, "If-Modified-Since", resp.Header.Get("Last-Modified"), "Accept-Encoding", "gzip"); resp.StatusCode != http.StatusNotModified {
		t.Errorf("gzipped again: %d, not 304", resp.StatusCode)
	}
	resp, body = fetch(t, srv, katex, "Accept-Encoding", "gzip;q=0")
	if resp.Header.Get("Content-Encoding") != "" || !bytes.Equal(body, want) {
		t.Errorf("gzip;q=0: %q, %d bytes", resp.Header.Get("Content-Encoding"), len(body))
	}

	// What isn't a file of public/: none of it, no folder listed.
	for _, path := range []string{"/public/nope.css", "/public/vendor/", "/public/vendor/katex", "/public/js/",
		"/public/vendor/nope.js"} {
		if resp, body := fetch(t, srv, path, "Accept-Encoding", "gzip"); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d %.80q", path, resp.StatusCode, body)
		}
	}
	// Nor anything beside it in the binary (zonefiles.FS holds the docs
	// and the licenses too): a name that would climb out is refused before
	// it is looked up.
	for _, name := range []string{"../LICENSE", "vendor/../../README.md", "../docs/spec/security.md", "./style.css",
		"js//page.js", "", "style.css\x00", "vendor/katex/../katex/katex.min.css"} {
		for _, gzip := range []string{"", "gzip"} {
			r := httptest.NewRequest("GET", "/public/x", nil)
			r.SetPathValue("path", name)
			r.Header.Set("Accept-Encoding", gzip)
			w := httptest.NewRecorder()
			servePublic(w, r)
			if w.Code != http.StatusNotFound {
				t.Errorf("%q (%s): %d", name, gzip, w.Code)
			}
		}
	}
}

// A folder on disk wins over the binary's copy, for the browser code and
// for the docs: a checkout serves what it has as it is edited.
func TestAFolderWinsOverTheBuiltInCopy(t *testing.T) {
	wk := wikitest.New(t, nil)
	gateOpen(t, wk)
	builtInOnly(t)
	dir := t.TempDir()
	public := filepath.Join(dir, "public")
	os.MkdirAll(filepath.Join(public, "vendor"), 0o777)
	os.WriteFile(filepath.Join(public, "style.css"), []byte("body{}"), 0o666)
	os.WriteFile(filepath.Join(public, "vendor", "x.js"), []byte("let x = 1;"), 0o666)
	content.PublicDir = public
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	if resp, body := fetch(t, srv, "/public/style.css"); resp.StatusCode != 200 || string(body) != "body{}" {
		t.Errorf("style.css: %d %q", resp.StatusCode, body)
	}
	if resp, _ := fetch(t, srv, "/public/zonewiki.js"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("zonewiki.js from the binary though the folder has none: %d", resp.StatusCode)
	}
	resp, body := fetch(t, srv, "/public/vendor/x.js", "Accept-Encoding", "gzip")
	if zr, err := gzip.NewReader(bytes.NewReader(body)); err != nil || resp.Header.Get("Content-Encoding") != "gzip" {
		t.Errorf("x.js: %v %v", err, resp.Header)
	} else if got, _ := io.ReadAll(zr); string(got) != "let x = 1;" {
		t.Errorf("x.js: %q", got)
	}

	// The docs beside the folder (a checkout's) are Help's, not the binary's.
	if wiki.DocsRoot() != zonefiles.FS {
		t.Error("public/ without docs beside it: not the binary's docs")
	}
	os.MkdirAll(filepath.Join(dir, "docs", "spec"), 0o777)
	os.MkdirAll(filepath.Join(dir, "docs", "manual"), 0o777)
	os.WriteFile(filepath.Join(dir, "docs", "manual", "README.md"), []byte("# Our own manual\n"), 0o666)
	if resp, body := fetch(t, srv, "/help"); resp.StatusCode != 200 || !strings.Contains(string(body), "Our own manual") {
		t.Errorf("/help: %d, not the folder's manual", resp.StatusCode)
	}
	// --docs names the folder; one without the docs has none (Help says so).
	content.PublicDir, content.DocsDir = "", dir
	if pages := wiki.ManualPages(); len(pages) != 1 || pages[0].Path != "docs/manual/README.md" {
		t.Errorf("--docs: %v", pages)
	}
	content.DocsDir = filepath.Join(dir, "nowhere")
	if wiki.DocsRoot() != nil || len(wiki.ManualPages()) != 0 {
		t.Error("--docs naming a folder without the docs: docs found")
	}
}

// Without a docs folder, Help, its screenshots and zone_help are the
// binary's copies of the manual and the spec, every page of them.
func TestTheBuiltInDocs(t *testing.T) {
	wk := wikitest.New(t, nil)
	gateOpen(t, wk)
	builtInOnly(t)
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	onDisk, _ := filepath.Glob(filepath.Join("..", "..", "..", "docs", "manual", "*.md"))
	if pages := wiki.ManualPages(); len(pages) != len(onDisk) || len(pages) < 10 {
		t.Errorf("%d pages of the manual, %d on disk", len(pages), len(onDisk))
	}
	specOnDisk, _ := filepath.Glob(filepath.Join("..", "..", "..", "docs", "spec", "*.md"))
	if spec := specDocs(); len(spec) != len(specOnDisk) {
		t.Errorf("%d spec files, %d on disk", len(spec), len(specOnDisk))
	}
	for path, want := range map[string]string{"/help": "Zonewiki&#39;s manual", "/help/tasks": "<h1", "/help/spec/deployment": "Deployment"} {
		if resp, body := fetch(t, srv, path); resp.StatusCode != 200 || !strings.Contains(string(body), want) {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	want, _ := os.ReadFile(filepath.Join("..", "..", "..", "docs", "screenshots", "page.png"))
	resp, body := fetch(t, srv, "/help/screenshots/page.png")
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || !bytes.Equal(body, want) {
		t.Errorf("screenshot: %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	for _, path := range []string{"/help/screenshots/make_screenshots.py", "/help/screenshots/nope.png"} {
		if resp, _ := fetch(t, srv, path); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d", path, resp.StatusCode)
		}
	}
	if hits := wk.ManualFind("quick-add a task with a deadline", 3); len(hits) == 0 || hits[0].Topic != "manual/tasks" {
		t.Errorf("zone_help's search: %v", hits)
	}
	topics := map[string]bool{}
	for _, d := range wiki.ManualTopics() {
		topics[d.Name] = true
	}
	if !topics["readme"] || !topics["manual/self-hosting"] || !topics["deployment"] || topics["testing"] {
		t.Errorf("zone_help's topics: %v", topics)
	}
}

// A vendored bundle kept only packed (name.gz, to keep the binary small)
// goes as stored to a browser that takes gzip, and unpacked to one that
// doesn't, with HEAD and ranges as for any file; a broken one is no 200,
// and the packed copy isn't served by its own name.
func TestServesAPackedVendorBundle(t *testing.T) {
	wk := wikitest.New(t, nil)
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "vendor", "lib"), 0o777)
	plain := []byte(strings.Repeat("console.log('packed');\n", 100))
	var packed bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&packed, gzip.BestCompression)
	zw.Write(plain)
	zw.Close()
	os.WriteFile(filepath.Join(dir, "vendor", "lib", "x.js.gz"), packed.Bytes(), 0o666)
	os.WriteFile(filepath.Join(dir, "vendor", "lib", "bad.js.gz"), packed.Bytes()[:packed.Len()/2], 0o666)
	oldPublic := content.PublicDir
	content.PublicDir = dir
	t.Cleanup(func() { content.PublicDir = oldPublic })

	const path = "/public/vendor/lib/x.js"
	resp, body := fetch(t, srv, path, "Accept-Encoding", "gzip")
	if resp.StatusCode != 200 || !bytes.Equal(body, packed.Bytes()) || resp.Header.Get("Content-Encoding") != "gzip" ||
		resp.Header.Get("Content-Type") != "text/javascript; charset=utf-8" || resp.Header.Get("Vary") != "Accept-Encoding" ||
		resp.Header.Get("Cache-Control") != "public, max-age=86400" {
		t.Errorf("gzip: %d, %d bytes, %v", resp.StatusCode, len(body), resp.Header)
	}
	resp, body = fetch(t, srv, path)
	if resp.StatusCode != 200 || !bytes.Equal(body, plain) || resp.Header.Get("Content-Encoding") != "" ||
		resp.Header.Get("Content-Type") != "text/javascript; charset=utf-8" || resp.Header.Get("Vary") != "Accept-Encoding" {
		t.Errorf("plain: %d, %d bytes, %v", resp.StatusCode, len(body), resp.Header)
	}
	if resp, body := fetch(t, srv, path, "Range", "bytes=0-6"); resp.StatusCode != http.StatusPartialContent || string(body) != "console" {
		t.Errorf("range: %d %q", resp.StatusCode, body)
	}
	if resp, _ := fetch(t, srv, path, "If-Modified-Since", resp.Header.Get("Last-Modified")); resp.StatusCode != http.StatusNotModified {
		t.Errorf("again: %d, not 304", resp.StatusCode)
	}
	req, _ := http.NewRequest("HEAD", srv.URL+path, nil)
	req.Host = "localhost:5000"
	head, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	head.Body.Close()
	if head.StatusCode != 200 || head.ContentLength != int64(len(plain)) {
		t.Errorf("HEAD: %d, %d bytes", head.StatusCode, head.ContentLength)
	}
	// Nor kept a day: the next request may find it mended.
	if resp, body := fetch(t, srv, "/public/vendor/lib/bad.js"); resp.StatusCode == 200 || resp.Header.Get("Cache-Control") != "" {
		t.Errorf("broken: %d, %d bytes, Cache-Control %q", resp.StatusCode, len(body), resp.Header.Get("Cache-Control"))
	}
	for _, p := range []string{path + ".gz", "/public/vendor/lib/nope.js", "/public/vendor/lib/x.css"} {
		if resp, _ := fetch(t, srv, p, "Accept-Encoding", "gzip"); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d, not 404", p, resp.StatusCode)
		}
	}
}

// A packed bundle (in a checkout's public/, which anyone could have put
// there) is read and unpacked only up to 32 MB: a bigger one, or one that
// unpacks bigger, is no 200 rather than all of it in memory.
func TestAPackedBundleHasACap(t *testing.T) {
	wk := wikitest.New(t, nil)
	srv := httptest.NewServer(web(wk).NewHandler())
	defer srv.Close()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "vendor", "lib"), 0o777)
	big := make([]byte, 33<<20)
	var bomb bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&bomb, gzip.BestCompression)
	zw.Write(big)
	zw.Close()
	os.WriteFile(filepath.Join(dir, "vendor", "lib", "bomb.js.gz"), bomb.Bytes(), 0o666)
	os.WriteFile(filepath.Join(dir, "vendor", "lib", "big.js.gz"), big, 0o666)
	oldPublic := content.PublicDir
	content.PublicDir = dir
	t.Cleanup(func() { content.PublicDir = oldPublic })

	if resp, body := fetch(t, srv, "/public/vendor/lib/bomb.js"); resp.StatusCode == 200 {
		t.Errorf("unpacks to 33 MB: 200, %d bytes", len(body))
	}
	if resp, body := fetch(t, srv, "/public/vendor/lib/big.js", "Accept-Encoding", "gzip"); resp.StatusCode == 200 {
		t.Errorf("33 MB packed: 200, %d bytes", len(body))
	}
}
