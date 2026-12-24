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
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/mcp"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
)

// Uploads are shown inline only when the browser treats them as passive
// media. Anything else (HTML, JS, …) would run with Zonewiki's origin, and so
// could read and rewrite the wiki, so it is served as a download. SVG stays
// inline for <img> tags but gets a sandbox CSP, which disables its scripts
// when the file is opened directly.
const svgCSP = "sandbox; default-src 'none'; img-src data:; style-src 'unsafe-inline'"

// serveUpload: the upload a route of uploads names (Access.UploadAt, in
// any form: /uploads/<space>/<file> and the older /_assets/…,
// /spaces/<space>/_assets/…, /_tasks/files/<id>/_assets/…), to who sees
// its place: the main space's to who is in it, a user's (a private
// space's too) to that user, a made space's to its members, a task's to
// who sees the task. 404 for anyone else, as for a file that isn't there,
// and for an address that is no place's (of no user, no space's name, a
// private space its user doesn't have, a made space's subfolder).
func (sv *Server) serveUpload(w http.ResponseWriter, r *http.Request) {
	p, file, ok := sv.wk.Access.UploadAt(r.URL.Path)
	if !ok || !sv.wk.Access.Sees(p, userOf(r)) {
		http.NotFound(w, r)
		return
	}
	sv.serveUploadFile(w, r, p, file)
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

// serveUploadFile: filename in the uploads of p, opened through the store
// (OpenUpload: no other file, no link on the way or at its place), inline
// only as one of inlineTypes. 404 for a name that is none there, and for
// one the store couldn't open, whose error goes to the log (an unreadable
// folder, a link): never served unjudged.
func (sv *Server) serveUploadFile(w http.ResponseWriter, r *http.Request, p wiki.Place, filename string) {
	f, err := sv.wk.Shared.OpenUpload(p, filename)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			oplog.Logf("the upload %s can't be served: %v", filename, err)
		}
		http.NotFound(w, r)
		return
	}
	mimeType := pagefiles.MediaType(filename)
	inline := inlineTypes[mimeType]
	disposition := ""
	if inline {
		if mimeType == "text/plain" {
			mimeType += "; charset=utf-8"
		}
		w.Header().Set("Content-Type", mimeType)
	} else {
		// A download keeps its name but not its type: an uploaded .js served
		// as text/javascript would run from <script src=…> (a download
		// doesn't stop that), and script-src 'self' trusts Zonewiki's own origin.
		w.Header().Set("Content-Type", "application/octet-stream")
		disposition = "attachment"
	}
	if mimeType == "image/svg+xml" {
		w.Header().Set("Content-Security-Policy", svgCSP)
	}
	frameableBySelf(w.Header()) // a page may show it in an <iframe>
	// Its time (Last-Modified) would let a browser keep it and show it
	// again without asking: to who signs in next on that browser, or after
	// its user left the space. Asked for again each time, who sees it is
	// asked again too (a 304 only to them).
	w.Header().Set("Cache-Control", "private, no-cache")
	serveOpened(w, r, f, filename, disposition)
}

// uploadForm: r with its form read (ParseMultipartForm). A bearer token,
// or what an upload ticket was handed out under (ticketAsker), is asked again
// then, as the file may have come slowly (mcpEndpoint): one replaced or a
// connection revoked meanwhile is refused. ok false: answered.
func (sv *Server) uploadForm(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		if tooLarge(err) {
			tooLargeError(w, sv.wk.Store.Settings().UploadLimit())
			return r, false
		}
		http.Error(w, "Bad Request", http.StatusBadRequest)
		return r, false
	}
	if !byToken(r) {
		return r, true
	}
	user, via, _, ok := sv.mcpAuthorized(r)
	if ticket, ticketed := ticketOf(r); ticketed {
		via = ticket.Via
		user, ok = sv.ticketAsker(sv.wk.Store.Settings(), ticket)
	}
	if !ok {
		tokenRefused(w, r)
		return r, false
	}
	return withAsker(r, user, via), true
}

// apiUpload answers POST /api/upload: a file kept for a page or a task, its
// address answered; none from an editor opened for another user
// (otherUsersCall), refused before the form is read.
func (sv *Server) apiUpload(w http.ResponseWriter, r *http.Request) {
	if why := otherUsersCall(r); why != "" {
		http.Error(w, "Not saved: "+why, http.StatusForbidden)
		return
	}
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
	owner, ours := sv.wk.Shared.UploadPlace(userOf(r), page)
	// task: the file is for a task (its id; the dialog's, for a new one).
	if id := task; id != "" {
		var ok bool
		if owner, ok = sv.wk.Shared.TaskUploadPlace(userOf(r), id, newTask); !ok {
			http.Error(w, "No such task", http.StatusNotFound)
			return
		}
	} else if !ours {
		page = strings.Trim(page, "/")
		said := sv.tools().NotYours(page, userOf(r))
		if sharingOn(r) { // no space of the user's is named on a shared screen
			said = sv.wk.Pages.NotYoursFolder(page).String()
		}
		http.Error(w, said, http.StatusNotFound)
		return
	}
	if !sv.wk.Access.Writes(owner, userOf(r)) {
		http.Error(w, uploadReadOnlySaid(r, sv.wk.Access.WriteRefused(userOf(r), owner).String()), http.StatusForbidden)
		return
	}
	// unique=1: a random file name (clipboard screenshots).
	if unique {
		ext := strings.ToLower(pagefiles.Suffix(originalName))
		if ext == "" {
			ext = pagefiles.UploadExt(fileType)
		}
		raw := make([]byte, 16)
		_, _ = rand.Read(raw)
		filename = hex.EncodeToString(raw) + ext
		if !sv.saveUpload(w, r, filename, func(ph shared.PagesHeld, via string) error {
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

// uploadReadOnlySaid: said, why the asker writes nothing where an upload
// goes (WriteRefused), without it on a shared screen, as it may say the
// space's name or title.
func uploadReadOnlySaid(r *http.Request, said string) string {
	if sharingOn(r) {
		return "You can't add a file there."
	}
	return said
}

// uploadSaver: how apiUpload stores the file f at *filename in owner's
// uploads. An assistant with its token has no dialog to answer: its file
// gets a free name (set in *filename once stored), and never replaces one
// (mcpfiles.go, StoreFreeUpload). A person's goes over the file this
// request's look saw, or where none was: one put there since (the look is
// outside the page lock) asks "replace?" again (saveUpload). The overwrite=1
// request after the dialog looks again; it carries nothing the dialog saw. ok false:
// answered (the question, or why it can't be asked).
func (sv *Server) uploadSaver(w http.ResponseWriter, r *http.Request, f multipart.File, owner wiki.Place, filename *string) (save func(ph shared.PagesHeld, via string) error, ok bool) {
	if byToken(r) {
		return func(ph shared.PagesHeld, via string) (err error) {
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
	return func(ph shared.PagesHeld, via string) error {
		return sv.wk.Pages.StoreUpload(ph, userOf(r), owner, *filename, f, via, seen)
	}, true
}

// saveUpload: store (StoreUpload or StoreFreeUpload, handed the page
// lock's value and via) for the route, which answers what went wrong: a
// file put at filename since the "replace?" question was asked
// (UploadedMeanwhile) as the question again (409, the conflict the page's
// dialog answers). An assistant's upload with its token is marked as an
// assistant's, as upload_file's is (mcpMark). Under the page lock, as
// upload_file is and as the end of a space is (spaceEndRoute): an upload
// into a space being ended lands before the end, or is refused after it
// (StoreUpload asks Writes). Of the store's refusals that one alone names
// a space (uploadReadOnlySaid).
func (sv *Server) saveUpload(w http.ResponseWriter, r *http.Request, filename string, store func(ph shared.PagesHeld, via string) error) bool {
	via := ""
	if byToken(r) {
		via = " " + history.AssistantMark + history.CommitTrailers(viaOf(r), "")
	}
	var err error
	sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = store(ph, via) })
	if pages.UploadedMeanwhile(err) {
		writeJSON(w, http.StatusConflict, map[string]any{"conflict": true, "filename": filename})
		return false
	}
	if pe, ok := refusal.RefusalOf(err); ok {
		said := pe.Text()
		if pe.Kind == refusal.RefusedReadOnly {
			said = uploadReadOnlySaid(r, said)
		}
		http.Error(w, said, refusalStatus(pe.Kind))
		return false
	}
	if err != nil {
		oplog.Logf("saving upload %s: %v", filename, err)
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return false
	}
	return true
}
