// The view of an uploaded HTML file by itself (GET /view/uploads/…): a page
// of Zonewiki's that holds the file's frame, as large as the window, for a
// second screen or a wall. The file is never opened by itself: only a page
// around it keeps its frame from going elsewhere (htmlCSP).

package web

import (
	"bytes"
	"net/http"
	"net/url"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// viewPrefix: before an upload's address, its view's.
const viewPrefix = "/view"

// viewCSP: what the view loads: Zonewiki's styles, fonts and icon, and the file's
// frame, from Zonewiki alone, whatever the external-content setting names; no
// script.
const viewCSP = "default-src 'none'; style-src 'self'; font-src 'self'; img-src 'self'; frame-src 'self'; base-uri 'none'; form-action 'none'"

// fileView: what the view's template shows (partials/file_view.html).
type fileView struct {
	Name, Src, AppName           string
	Theme, LightMedia, DarkMedia string
}

// fileViewHref: render.Env.FileView: the view of the HTML file at an
// upload's address, by the address alone: whether the file is there, and
// who may have it, is asked as it is opened. The main space's older form
// (/_assets/…) gets the view a visitor reaches.
func fileViewHref(href string) (string, bool) {
	u, err := url.Parse(href)
	if err != nil || u.IsAbs() || u.Host != "" {
		return "", false
	}
	at, ok := place.ParseUploadPath(u.Path)
	if !ok || !mdtext.IsHTMLFile(at.File) {
		return "", false
	}
	if at.Main {
		return viewPrefix + mdtext.PathURL("uploads", "main", at.File), true
	}
	return viewPrefix + u.EscapedPath(), true
}

// viewFile answers GET /view/<an upload's address>: who gets the upload
// (serveUpload) gets its view, anyone else, and any file but an HTML one,
// the same 404. It is a window of its own however it is asked for, so
// sharing mode hides one not for sharing always.
func (sv *Server) viewFile(w http.ResponseWriter, r *http.Request) {
	at := strings.TrimPrefix(r.URL.Path, viewPrefix)
	p, file, ok := sv.wk.Shared.UploadFor(userOf(r), at)
	if !ok || !mdtext.IsHTMLFile(file) {
		http.NotFound(w, r)
		return
	}
	if sv.refuseUpload(w, r, p, file, true) {
		return
	}
	f, ok := sv.openUpload(w, r, p, file)
	if !ok {
		return
	}
	_ = f.Close()
	v := fileView{Name: file, Src: (&url.URL{Path: at}).EscapedPath(), AppName: store.AppName, Theme: chosenTheme(sv.newReq(r))}
	v.LightMedia, v.DarkMedia = themeMedia(v.Theme)
	var out bytes.Buffer
	if err := templates.ExecuteTemplate(&out, "file_view", v); err != nil {
		oplog.Logf("the view of %s: %v", file, err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Content-Security-Policy", viewCSP)
	_, _ = out.WriteTo(w)
}
