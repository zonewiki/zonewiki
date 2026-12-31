// Uploads in the browser: the files of _assets/ (a private page's, a
// group's, a task's) served to who sees them, inline only as passive
// media, and saved (POST /api/upload, an assistant's with its ticket too);
// where they are kept and how they are written is uploads.go's.

package web

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/mcp"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
)

// Uploads are shown inline only when the browser treats them as passive
// media. Anything else (JS, …) would run with Zonewiki's origin, and so
// could read and rewrite the wiki, so it is served as a download; HTML is
// shown in a frame alone, sealed (htmlPolicy). SVG stays
// inline for <img> tags but gets a sandbox CSP, which disables its scripts
// when the file is opened directly.
const svgCSP = "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'"

// htmlCSP: what an uploaded HTML file in its own view may do: run its own
// scripts, in an origin of its own (sandbox without allow-same-origin, so
// neither the page around it nor the session is in reach), and load nothing,
// from Zonewiki either: its styles, pictures and data are in the file. That
// a frame goes nowhere else is the frame-src of the page around it (pageCSP,
// viewCSP), so it is never answered to a file opened by itself. WebRTC gets
// past it (HTML files in docs/spec/security.md).
const htmlCSP = "sandbox allow-scripts; default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval'; " +
	"style-src 'unsafe-inline'; img-src data: blob:; media-src data: blob:; font-src data:; base-uri 'none'; form-action 'none'"

// htmlPolicy: the policy the uploaded HTML file r asks for is shown with,
// by what the browser says it is for (Sec-Fetch-Dest): for the frame in its
// own view (its Referer, which a page can leave out but not make up)
// htmlCSP; for any other frame, whose page's writer may have styles and the
// reader's names around it, the same without scripts, and so where nothing
// is said (plain http:// but on localhost, an older browser), as it may be
// opened by itself. show false: a download, for anything else.
func htmlPolicy(r *http.Request) (csp string, show bool) {
	switch r.Header.Get("Sec-Fetch-Dest") {
	case "iframe":
		from, err := url.Parse(r.Header.Get("Referer"))
		if err == nil && from.Host == r.Host && from.Path == viewPrefix+r.URL.Path {
			return htmlCSP, true
		}
	case "":
	default:
		return "", false
	}
	return strings.Replace(htmlCSP, " allow-scripts", "", 1), true
}

// serveUpload: the upload a route of uploads names to who asks
// (Shared.UploadFor, in
// any form: /uploads/<space>/<file> and the older /_assets/…,
// /spaces/<space>/_assets/…, /_tasks/files/<id>/_assets/…), to who sees
// its place: the main space's to who is in it, a user's (a private
// space's too) to that user, a made space's to its members, a task's to
// who sees the task. 404 for anyone else, as for a file that isn't there,
// and for an address that is no place's (of no user, no space's name, a
// private space its user doesn't have, a made space's subfolder). In
// sharing mode one not for sharing is shown as a part of a page alone
// (opensByItself).
func (sv *Server) serveUpload(w http.ResponseWriter, r *http.Request) {
	p, file, ok := sv.wk.Shared.UploadFor(userOf(r), r.URL.Path)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if !sv.refuseUpload(w, r, p, file, opensByItself(r)) {
		sv.serveUploadFile(w, r, p, file)
	}
}

// refuseUpload answers a request for file in the uploads of p that isn't
// to be served: 404 to who doesn't see p and for a name that is no file of
// its (UploadPath), "Hidden file" in sharing mode for one not for sharing,
// where it is opened by itself (alone). Both are one question
// (Pages.ShownFileTo, as Changes asks: ShownAt),
// asked before the file is looked for, so that whether one of a folder not
// for sharing is there isn't told. False: go ahead.
func (sv *Server) refuseUpload(w http.ResponseWriter, r *http.Request, p wiki.Place, file string, alone bool) bool {
	rel, ok := sv.wk.Shared.UploadPath(p, file)
	if !ok {
		http.NotFound(w, r)
		return true
	}
	rq := sv.newReq(r)
	switch seen, hidden := sv.wk.Pages.ShownFileTo(rq.User, rq.Sharing && alone, rel, func() bool { return sv.wk.Access.Sees(p, rq.User) }); {
	case !seen:
		http.NotFound(w, r)
	case hidden:
		sv.hiddenFileView(w, rq)
	default:
		return false
	}
	return true
}

// inlineTypes: the media types an upload is shown inline as, what a page's
// <img>, <audio>, <video> and <iframe> show (pictures, sound, film, PDF,
// text). Any other is a download, whatever the host's mime table calls it:
// an odd type there (image/svg+xml-compressed for .svgz, image/x-xbitmap …)
// is no picture a browser shows, but may be a document it reads its own way.
var inlineTypes = func() map[string]bool {
	inlineTypes := map[string]bool{}
	for _, t := range strings.Fields(`image/png image/jpeg image/gif image/webp image/avif image/svg+xml
		image/bmp image/vnd.microsoft.icon image/x-icon image/tiff image/heic
		audio/mpeg audio/mp4 audio/ogg audio/opus audio/wav audio/x-wav audio/flac audio/aac audio/webm
		video/mp4 video/webm video/ogg video/quicktime video/x-matroska
		application/pdf text/plain`) {
		inlineTypes[t] = true
	}
	return inlineTypes
}()

// openUpload: filename in the uploads of p, opened through the store
// (OpenUpload: no other file, no link on the way or at its place). ok
// false: answered, 404 for a name that is none there, and for one the store
// couldn't open, whose error goes to the log (an unreadable folder, a
// link): never served unjudged.
func (sv *Server) openUpload(w http.ResponseWriter, r *http.Request, p wiki.Place, filename string) (fs.File, bool) {
	f, err := sv.wk.Shared.OpenUpload(p, filename)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			oplog.Logf("the upload %s can't be served: %v", filename, err)
		}
		http.NotFound(w, r)
		return nil, false
	}
	return f, true
}

// serveUploadFile: filename in the uploads of p (openUpload), inline only
// as one of inlineTypes, or as an HTML file in a frame (htmlPolicy).
func (sv *Server) serveUploadFile(w http.ResponseWriter, r *http.Request, p wiki.Place, filename string) {
	f, ok := sv.openUpload(w, r, p, filename)
	if !ok {
		return
	}
	disposition := uploadHead(w.Header(), r, filename)
	// Its time (Last-Modified) would let a browser keep it and show it
	// again without asking: to who signs in next on that browser, or after
	// its user left the space. Asked for again each time, who sees it is
	// asked again too (a 304 only to them).
	cache := "private, no-cache"
	if mdtext.IsHTMLFile(filename) {
		cache = "no-store" // one address, two answers: the download kept is never the frame's
	}
	w.Header().Set("Cache-Control", cache)
	keptAt := ""
	if p.ATasks() {
		rel, _ := sv.wk.Shared.UploadPath(p, filename)
		keptAt = "/" + rel // never "": the address by the task's id is another file to another reader
	}
	serveOpened(w, r, f, filename, disposition, keptAt)
}

// uploadHead: how the upload filename is served to r, in h: its type, its
// policy where it has one of its own, and that a page may frame it; whether
// it is kept is the caller's to say. disposition: serveOpened's.
func uploadHead(h http.Header, r *http.Request, filename string) (disposition string) {
	mimeType := pagefiles.MediaType(filename)
	csp, inline := "", inlineTypes[mimeType]
	switch {
	case mdtext.IsHTMLFile(filename):
		mimeType = "text/html; charset=utf-8"
		csp, inline = htmlPolicy(r)
	case mimeType == "image/svg+xml":
		csp = svgCSP
	case mimeType == "text/plain":
		mimeType += "; charset=utf-8"
	}
	if !inline {
		// A download keeps its name but not its type: an uploaded .js served
		// as text/javascript would run from <script src=…> (a download
		// doesn't stop that), and script-src 'self' trusts Zonewiki's own origin.
		mimeType, disposition = "application/octet-stream", "attachment"
	}
	h.Set("Content-Type", mimeType)
	if csp != "" {
		h.Set("Content-Security-Policy", csp)
	}
	frameableBySelf(h) // a page may show it in an <iframe>
	return disposition
}

// uploadForm: r with its form read (ParseMultipartForm). A bearer token or
// an upload ticket is asked again then (askedAgain), as the file may have
// come slowly (mcpEndpoint), under the settings file as it is now: a token
// replaced on the host is in it alone until a request looks, and no lock is
// held here (callMCPTool). ok false: answered.
func (sv *Server) uploadForm(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		if tooLarge(err) {
			tooLargeError(w, sv.wk.Store.Settings().UploadLimit())
			return r, false
		}
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return r, false
	}
	sv.wk.Spaces.ReloadSettings()
	r, ok := sv.askedAgain(r)
	if !ok {
		tokenRefused(w, r)
	}
	return r, ok
}

// apiUpload answers POST /api/upload: a file kept for a page or a task, its
// address answered.
func (sv *Server) apiUpload(w http.ResponseWriter, r *http.Request) {
	r, ok := sv.uploadForm(w, r)
	if !ok {
		return
	}
	f, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return
	}
	defer f.Close()
	fileType := header.Header.Get("Content-Type")
	originalName := pagefiles.BaseName(header.Filename)
	if originalName == "" {
		originalName = "upload" + pagefiles.UploadExt(fileType)
	}
	page, task, requested, unique := r.FormValue("page"), r.FormValue("task"), strings.TrimSpace(r.FormValue("filename")), r.FormValue("unique") == "1"
	newTask := r.FormValue("new") == "1" // task isn't made yet: its dialog's id
	// With an upload ticket, what is uploaded and where is the ticket's:
	// it was given for that file alone (mcpfiles.go). The place is asked
	// again here, for the asker as they are now.
	ticket, ticketed := ticketOf(r)
	if ticketed {
		page, task, requested, unique, newTask = ticket.Page, ticket.Task, ticket.Name, false, false
	}
	// The client may ask for a name (after the conflict dialog). Looked at
	// before the place is asked: a file refused claims no new task's id
	// (TaskUploadPlace).
	filename := originalName
	if requested != "" {
		filename = pagefiles.BaseName(requested)
	}
	if filename = pagefiles.UploadName(filename); filename == "" && !unique {
		http.Error(w, "Bad Request", http.StatusBadRequest) // "..", ".git" and friends: not an asset name
		return
	}
	owner, ok := sv.uploadOwner(w, r, page, task, newTask)
	if !ok {
		return
	}
	// unique=1: a random file name (clipboard screenshots).
	if unique {
		filename = randomUploadName(originalName, fileType)
		if !sv.saveUpload(w, r, filename, func(ph shared.PagesHeld, r *http.Request, via commitwords.Subject) error {
			return sv.wk.Pages.StoreUpload(ph, userOf(r), owner, filename, f, via, shared.UploadSeen{})
		}) {
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"url": pagefiles.PageUploadURLIn(owner, page, filename)})
		return
	}
	save, ok := sv.uploadSaver(w, r, f, owner, &filename)
	if !ok {
		return
	}
	if !sv.saveUpload(w, r, filename, save) {
		return
	}
	// The link: relative from page's file where the file is kept with
	// page (PageUploadURL), which the editors insert as it is; a task's
	// file (owner a task's place) by its address.
	answer := map[string]string{"url": pagefiles.PageUploadURLIn(owner, page, filename)}
	if ticketed {
		// The assistant links it next: the markdown, as upload_file answers.
		answer["markdown"] = mcp.UploadMarkdown(owner, page, filename)
	}
	writeJSON(w, http.StatusOK, answer)
}

// uploadOwner: the place whose uploads a file for page, or for the task of
// the id task where one is given (newTask: its dialog's, not made yet), goes
// to, where r's user writes. ok false: answered, 404 where the page's place
// isn't theirs or the task isn't there for them, 409 where the id alone
// doesn't tell which task is meant, 403 where they don't write.
func (sv *Server) uploadOwner(w http.ResponseWriter, r *http.Request, page, task string, newTask bool) (owner wiki.Place, ok bool) {
	owner, ours := sv.wk.Shared.UploadPlace(userOf(r), page)
	if task != "" {
		var err error
		if owner, err = sv.wk.Shared.TaskUploadPlace(userOf(r), task, newTask); err != nil {
			pe, _ := refusal.RefusalOf(err)
			http.Error(w, pe.Text(), refusalStatus(pe.Kind))
			return owner, false
		}
	} else if !ours {
		http.Error(w, sv.tools().NotYours(strings.Trim(page, "/"), userOf(r)), http.StatusNotFound)
		return owner, false
	}
	if !sv.wk.Access.Writes(owner, userOf(r)) {
		http.Error(w, sv.wk.Access.WriteRefused(userOf(r), owner).String(), http.StatusForbidden)
		return owner, false
	}
	return owner, true
}

// randomUploadName: a name no other file has, with the ending of the
// file's own name, else its type's (UploadExt).
func randomUploadName(originalName, fileType string) string {
	ext := strings.ToLower(pagefiles.Suffix(originalName))
	if ext == "" {
		ext = pagefiles.UploadExt(fileType)
	}
	raw := make([]byte, 16)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw) + ext
}

// uploadSaver: how apiUpload stores the file f at *filename in owner's
// uploads. An assistant with its token has no dialog to answer: its file
// gets a free name (set in *filename once stored), and never replaces one
// (mcpfiles.go, StoreFreeUpload). A person's goes over the file this
// request's look saw, or where none was: one put there since (the look is
// outside the page lock) asks "replace?" again (saveUpload). The overwrite=1
// request after the dialog looks again; it carries nothing the dialog saw. ok false:
// answered (the question, or why it can't be asked).
func (sv *Server) uploadSaver(w http.ResponseWriter, r *http.Request, f multipart.File, owner wiki.Place, filename *string) (save func(ph shared.PagesHeld, r *http.Request, via commitwords.Subject) error, ok bool) {
	if byToken(r) {
		return func(ph shared.PagesHeld, r *http.Request, via commitwords.Subject) (err error) {
			*filename, err = sv.wk.Pages.StoreFreeUpload(ph, userOf(r), owner, *filename, f, via)
			return err
		}, true
	}
	// The "replace?" question: what is at the name, as the store has it,
	// and what the write over it rests on. Where it can't say, SeeUpload's
	// refusal is StoreUpload's (a name no upload can have; a link there or
	// what can't be looked at, "can't be written now", logged), answered
	// as saveUpload answers it: nothing written, never "not taken".
	seen, taken, err := sv.wk.Pages.SeeUpload(owner, *filename)
	if pe, ok := refusal.RefusalOf(err); ok {
		http.Error(w, pe.Text(), refusalStatus(pe.Kind))
		return nil, false
	} else if err != nil {
		oplog.Logf("an upload to %s can't be written: %v", *filename, err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return nil, false
	}
	if taken && r.FormValue("overwrite") != "1" {
		writeJSON(w, http.StatusConflict, map[string]any{"conflict": true, "filename": *filename})
		return nil, false
	}
	return func(ph shared.PagesHeld, r *http.Request, via commitwords.Subject) error {
		return sv.wk.Pages.StoreUpload(ph, userOf(r), owner, *filename, f, via, seen)
	}, true
}

// saveUpload: store (StoreUpload or StoreFreeUpload, handed the page lock's
// value, r as asked again under the lock (askedAgain) and via) for the route,
// which answers what went wrong: a file put at filename since the "replace?"
// question was asked (UploadedMeanwhile) as the question again (409, the
// conflict the page's dialog answers). An assistant's upload with its token
// is marked as an assistant's, as upload_file's is (mcpMark). Under the page
// lock, as upload_file is and as the end of a space is (spaceEndRoute): an
// upload into a space being ended lands before the end, or is refused after
// it (StoreUpload asks Writes). One whose token or connection went while it
// waited stores nothing.
func (sv *Server) saveUpload(w http.ResponseWriter, r *http.Request, filename string, store func(ph shared.PagesHeld, r *http.Request, via commitwords.Subject) error) bool {
	var via commitwords.Subject
	if byToken(r) {
		via = history.AssistantSuffix(viaOf(r), "")
	}
	var err error
	stillIn := false
	sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		var now *http.Request
		if now, stillIn = sv.askedAgain(r); stillIn {
			err = store(ph, now, via)
		}
	})
	if !stillIn { // answered with the lock let go: the client may read slowly
		tokenRefused(w, r)
		return false
	}
	if pages.UploadedMeanwhile(err) {
		writeJSON(w, http.StatusConflict, map[string]any{"conflict": true, "filename": filename})
		return false
	}
	if pe, ok := refusal.RefusalOf(err); ok {
		http.Error(w, pe.Text(), refusalStatus(pe.Kind))
		return false
	}
	if err != nil {
		oplog.Logf("saving upload %s: %v", filename, err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return false
	}
	return true
}
