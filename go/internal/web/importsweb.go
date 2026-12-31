// Import pages in the browser (Importing pages in docs/spec/editor.md):
// the form (GET /import), the zip uploaded with it (POST /import) and its
// report, Import (POST /import/apply, ImportOp) and Cancel (POST
// /import/cancel). What waits in .zone/imports/<id>/ and how it is
// unpacked and converted is imports.go's, the work after an upload
// importjobs.go's, whose progress GET /import/progress says.

package web

import (
	"errors"
	"html/template"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"

	"zonewiki/internal/access"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

func (sv *Server) importRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /import", sv.importForm) // and ?id=, an upload's report, or its progress
	mux.HandleFunc("GET /import/progress", sv.importProgress)
	mux.HandleFunc("POST /import", sv.importUpload) // writes no page: only into .zone/imports/
	mux.HandleFunc("POST /import/apply", sv.writesPages(sv.importApply))
	mux.HandleFunc("POST /import/cancel", sv.importCancel)
}

// importView: /import (import.html): the form, an upload's report, or how
// far the work on it is.
type importView struct {
	view
	formSpaces            // the form's Space
	Unchosen       bool   // the Space picked before can't be offered or isn't known: none is chosen (choose_space)
	Folder         string // the folder typed
	Error          string
	MaxUpload      string // upload-max, for the form's hint
	MaxUploadBytes int64  // upload-max, for the check in the browser (js/importform.js)
	TooLarge       string // what that check says
	Report         *importReport
	Working        string // the id of an upload being unpacked and checked, in place of the form
	BreadcrumbHTML template.HTML
}

// importReport: what an upload would import, before anything is written.
type importReport struct {
	ID, Folder, Name string
	Kind             string // what kind of folder it is ("an Obsidian vault"), "" for markdown notes
	Pages, Files     int
	Sections         []importSection
	Shares           *sharesView // the open share links that will show what lands in Folder; nil for none
	HomeShares       *sharesView // those that show the place's home page, which gets the import's line; nil for none
}

// importSection: one kind of the report's lines, rendered (they are
// markdown, names in code spans).
type importSection struct {
	Title string
	HTML  template.HTML
}

// showImport renders /import: v's form (its spaces formSpacesAt's) or
// report, its error with status.
func (sv *Server) showImport(w http.ResponseWriter, rq *shared.Req, status int, v *importView) {
	max := sv.wk.Store.Settings().UploadLimit()
	v.MaxUpload, v.MaxUploadBytes = store.FormatSize(max), max
	v.TooLarge = zipTooLarge(max).Error()
	v.BreadcrumbHTML = sv.breadcrumb(rq, []access.Crumb{{Label: "Import pages", Href: ""}}, "/import", false, "Import pages", "")
	sv.page(w, rq, status, "import.html", "Import pages", shell{}, v)
}

// importFailed: the form again, with what refused the upload or the
// import, and the Space picked chosen, or none: never another; to the form's
// script (uploadAsks), {"error": why}.
func (sv *Server) importFailed(w http.ResponseWriter, r *http.Request, v *importView, err error) {
	pe, ok := refusal.RefusalOf(err)
	if !ok {
		writeFailed(w, r, err)
		return
	}
	if uploadAsks(r) {
		writeJSON(w, refusalStatus(pe.Kind), map[string]string{"error": pe.Text()})
		return
	}
	v.Error = pe.Text()
	spaces, offered := sv.formSpacesAt(r, v.For)
	v.formSpaces, v.Unchosen = spaces, v.Unchosen || !offered
	sv.showImport(w, sv.newReq(r), refusalStatus(pe.Kind), v)
}

// importForm: GET /import, the form (Import pages in the search list);
// with id, the report of the user's waiting import, where the upload
// leads, or while it is worked on how far that is (another's, or one gone, 404 as Import's). A Space the address names
// that the form can't offer is refused, never the form with another.
func (sv *Server) importForm(w http.ResponseWriter, r *http.Request) {
	sv.wk.SweepImports()
	user := userOf(r)
	if sv.wk.Access.ChangesNothing(user) {
		http.Error(w, sv.wk.Access.WriteRefused(user, wiki.Place{}).String(), http.StatusForbidden)
		return
	}
	q := r.URL.Query()
	if q.Has("id") {
		// The work first: ended meanwhile, its import waits.
		if work, ok := sv.wk.ImportWork(user, q.Get("id")); ok {
			if work.Err != nil {
				sv.importFailed(w, r, &importView{Unchosen: true}, work.Err)
				return
			}
			sv.showImport(w, sv.newReq(r), http.StatusOK, &importView{Working: q.Get("id")})
			return
		}
		wi, ok := sv.wk.UserImport(user, q.Get("id"))
		if !ok {
			// Another's says the same: nothing of it.
			http.Error(w, wiki.MsgImportGone.With().String(), http.StatusNotFound)
			return
		}
		sv.showImport(w, sv.newReq(r), http.StatusOK, &importView{Report: sv.reportOf(sv.newReq(r), wi)})
		return
	}
	who, err := sv.wk.ImportSpace(user, q.Get("for"), q.Get("private"))
	if err != nil {
		spaceNotOffered(w, r, err)
		return
	}
	spaces, offered := sv.formSpacesAt(r, who)
	if who != "" && !offered {
		partUnread(w, r, errSpaceWent, "")
		return
	}
	sv.showImport(w, sv.newReq(r), http.StatusOK, &importView{formSpaces: spaces})
}

// importUpload: POST /import, the zip and where its pages go: taken into a
// waiting folder of its own, then unpacked and converted in the background
// (StartImport). The form's script (uploadAsks) is answered at once,
// {"progress": the address that says how far it is (importProgress)}; a form
// posted without it is answered when that is done, with a 303 to the report
// (GET /import?id=), which import.json keeps, so a reload sends nothing
// again and converts nothing again. Whatever refuses it (a folder that is
// there or not the user's, a zip too big or not a zip of notes, a wiki
// without room) answers the form again with why, its folder removed first;
// the zip is deleted as soon as it is unpacked, before the report.
func (sv *Server) importUpload(w http.ResponseWriter, r *http.Request) {
	sv.wk.SweepImports()
	user := userOf(r)
	if sv.wk.Access.ChangesNothing(user) {
		http.Error(w, sv.wk.Access.WriteRefused(user, wiki.Place{}).String(), http.StatusForbidden)
		return
	}
	v := &importView{Unchosen: true} // until its Space is read (importChosen)
	if big, _ := r.Context().Value(importTooBigKey{}).(bool); big {
		// Its length said so before it was read (the server's handler).
		sv.importFailed(w, r, v, zipTooLarge(sv.wk.Store.Settings().UploadLimit()))
		return
	}
	mr, err := r.MultipartReader()
	if err != nil {
		badRequestPage(w)
		return
	}
	id, err := wiki.NewImportID()
	if err != nil {
		serverError(w, r, err)
		return
	}
	wi := wiki.WaitingImport{User: user.Name, ID: id}
	if err := os.MkdirAll(wi.Dir(sv.wk), 0o700); err != nil {
		serverError(w, r, err)
		return
	}
	kept := false
	defer func() {
		if !kept {
			_ = os.RemoveAll(wi.Dir(sv.wk))
		}
	}()
	zip := filepath.Join(wi.Dir(sv.wk), "upload.zip")
	zipName, size, fields, err := sv.readImportForm(mr, zip)
	if err != nil {
		if errors.Is(err, errImportTooBig) {
			sv.importFailed(w, r, v, zipTooLarge(sv.wk.Store.Settings().UploadLimit()))
			return
		}
		badRequestPage(w)
		return
	}
	if err := sv.importChosen(user, v, fields, zipName, size); err != nil {
		sv.importFailed(w, r, v, err)
		return
	}
	opts, err := sv.importOptions(user, v, &wi, zipName)
	if err != nil {
		sv.importFailed(w, r, v, err)
		return
	}
	kept = true // the job's from here on
	job := sv.wk.StartImport(user, wiki.ImportUpload{Waiting: wi, Options: opts, Zip: zip, Size: size,
		Name: strings.TrimSuffix(pagefiles.BaseName(zipName), filepath.Ext(zipName))})
	if uploadAsks(r) {
		writeJSON(w, http.StatusOK, map[string]string{"progress": "/import/progress?id=" + id})
		return
	}
	if err := job.Wait(); err != nil {
		sv.importFailed(w, r, v, err)
		return
	}
	http.Redirect(w, r, "/import?id="+id, http.StatusSeeOther)
}

// importProgress: GET /import/progress?id=, how far the work on the user's
// upload is, for js/importform.js: {"step", "done", "total", "unit"} while it
// runs, {"report": its address} once it waits for Import, {"error": why} with
// the refusal's status where it was refused; 404 for one that is neither
// (another's, cancelled, past its hour).
func (sv *Server) importProgress(w http.ResponseWriter, r *http.Request) {
	user, id := userOf(r), r.URL.Query().Get("id")
	said := func(status int, why string) { writeJSON(w, status, map[string]string{"error": why}) }
	if work, ok := sv.wk.ImportWork(user, id); ok {
		pe, refused := refusal.RefusalOf(work.Err)
		switch {
		case refused:
			said(refusalStatus(pe.Kind), pe.Text())
		case work.Err != nil: // logged as it ended
			said(http.StatusInternalServerError, wiki.MsgImportWorkFailed.With().String())
		default:
			writeJSON(w, http.StatusOK, map[string]any{"step": work.Step, "done": work.Done, "total": work.Total, "unit": work.Unit})
		}
		return
	}
	if _, ok := sv.wk.UserImport(user, id); ok {
		writeJSON(w, http.StatusOK, map[string]string{"report": "/import?id=" + id})
		return
	}
	said(http.StatusNotFound, wiki.MsgImportGone.With().String())
}

// uploadAsks: POST /import sent by the form's script (js/importform.js,
// Accept: application/json), which shows the answer itself: the progress to
// ask for, or the refusal in the form, the Space and folder kept.
func uploadAsks(r *http.Request) bool {
	return r.Method == http.MethodPost && r.URL.Path == "/import" && r.Header.Get("Accept") == "application/json"
}

// errImportTooBig: the zip is over upload-max.
var errImportTooBig = errors.New("the zip is too big")

// importTooBigKey marks a POST /import whose Content-Length is over its cap:
// the server's handler lets it through unread, for importUpload to answer
// with the form and why, as it does a zip found too big as it is read.
type importTooBigKey struct{}

// zipTooLarge: the refusal of a zip over max (upload-max).
func zipTooLarge(max int64) error {
	return refusal.RefuseAs(refusal.RefusedTooLarge, wiki.MsgImportZipTooLarge, store.FormatSize(max))
}

// importOptions: the folder the upload goes into, put in wi (ImportFolder:
// a typed name that slugs to nothing is refused, quoting it), and the
// import's options there (ImportOptions, which judges the folder).
func (sv *Server) importOptions(user access.Asker, v *importView, wi *wiki.WaitingImport, zipName string) (mdimport.Options, error) {
	folder, err := sv.wk.ImportFolder(user, v.For, v.Folder, zipName)
	if err != nil {
		return mdimport.Options{}, err
	}
	wi.Folder = folder
	return sv.wk.Pages.ImportOptions(user, folder)
}

// importChosen: the upload's Space and folder into v, and its refusal: a
// Space the user can't choose (ImportSpace), none chosen, or no zip. The form
// names the main space by its folder: a Space sent empty is choose_space's, by
// what heeds no required, and none sent (a client's, the form's without the
// Space) the main space.
func (sv *Server) importChosen(user access.Asker, v *importView, fields map[string]string, zipName string, size int64) error {
	v.Folder = fields["folder"]
	who, sent := fields["for"]
	if sent && who == "" && fields["private"] != "1" {
		return refusal.Refuse(wiki.MsgImportChooseSpace) // v still Unchosen
	}
	if who == place.MainFolder() {
		who = ""
	}
	var err error
	v.For, err = sv.wk.ImportSpace(user, who, fields["private"])
	v.Unchosen = err != nil
	if err == nil && (zipName == "" || size == 0) {
		err = refusal.Refuse(wiki.MsgImportChooseZip)
	}
	return err
}

// readImportForm reads POST /import's form as it comes: the zip (field
// file) into the file zip, at most upload-max of it, and the other
// fields (folder, for, private), a few KB each; returns the zip's name
// as the browser gave it and its size.
//
//zone:complex 16
func (sv *Server) readImportForm(mr *multipart.Reader, zip string) (name string, size int64, fields map[string]string, err error) {
	fields = map[string]string{}
	max := sv.wk.Store.Settings().UploadLimit()
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return name, size, fields, nil
		}
		if err != nil {
			if tooLarge(err) {
				err = errImportTooBig
			}
			return "", 0, nil, err
		}
		switch field := part.FormName(); field {
		case "file":
			if name != "" {
				return "", 0, nil, errors.New("two files")
			}
			name = part.FileName()
			f, err := os.OpenFile(zip, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
			if err != nil {
				return "", 0, nil, err
			}
			size, err = io.Copy(f, io.LimitReader(part, max+1))
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if tooLarge(err) || err == nil && size > max {
				err = errImportTooBig
			}
			if err != nil {
				return "", 0, nil, err
			}
		case "folder", "for", "private":
			b, err := io.ReadAll(io.LimitReader(part, 4<<10))
			if err != nil {
				if tooLarge(err) {
					err = errImportTooBig
				}
				return "", 0, nil, err
			}
			fields[field] = string(b)
		}
		part.Close()
	}
}

// reportOf: the report of what wi imports, as its conversion kept it
// (KeepReport).
func (sv *Server) reportOf(rq *shared.Req, wi wiki.WaitingImport) *importReport {
	rep := &importReport{ID: wi.ID, Folder: wi.Folder, Name: wi.Name, Pages: wi.Pages, Files: wi.Files,
		Shares: sv.sharesOf(rq, wi.Folder+"/index")} // the page Import always makes there
	if up, ok := sv.wk.Shared.UploadPlace(rq.User, wi.Folder+"/index"); ok { // as Import asks for the home page
		rep.HomeShares = sv.sharesOf(rq, up.Home())
	}
	if wi.Report.Source != mdimport.Markdown {
		rep.Kind = wi.Report.Source.Phrase()
	}
	for _, sec := range []struct {
		title string
		lines []string
	}{
		{"Renamed", wi.Report.Renamed},
		{"Links with several targets", wi.Report.Ambiguous},
		{"Links to nothing", wi.Report.Missing},
		{"Lost on the way", wi.Report.Lost},
		{"Left out", wi.Report.LeftOut},
	} {
		if len(sec.lines) == 0 {
			continue
		}
		var b strings.Builder
		for _, l := range sec.lines {
			b.WriteString("- " + l + "\n")
		}
		// No page's text: no Rel, its relative links stay as written; its
		// links resolve in the space it imports into.
		rep.Sections = append(rep.Sections, importSection{Title: sec.title, HTML: htmlOf(sv.renderMd(rq, b.String(), RenderOpts{Folder: wi.Folder}))})
	}
	return rep
}

// importApply: POST /import/apply, Import on the report: the user's
// waiting import (id) written into its folder (ImportOp, one commit),
// converted again so a file's name is free now; the folder's index
// opens. The waiting folder goes once the commit is made; one that
// failed is left, for Import again. Another's, or one past its hour,
// answers 404.
func (sv *Server) importApply(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	id := r.PostFormValue("id")
	sv.wk.SweepImports()
	user := userOf(r)
	sv.wk.ImportsMu.Lock()
	wi, ok := sv.wk.UserImport(user, id)
	if ok && sv.wk.ImportsMu.Busy[id] {
		ok = false
	}
	if ok {
		if sv.wk.ImportsMu.Busy == nil {
			sv.wk.ImportsMu.Busy = map[string]bool{}
		}
		sv.wk.ImportsMu.Busy[id] = true
	}
	sv.wk.ImportsMu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	defer func() {
		sv.wk.ImportsMu.Lock()
		delete(sv.wk.ImportsMu.Busy, id)
		sv.wk.ImportsMu.Unlock()
	}()
	v := &importView{Unchosen: true, Folder: wi.Folder}
	opts, err := sv.wk.Pages.ImportOptions(user, wi.Folder)
	if err != nil {
		sv.importFailed(w, r, v, err)
		return
	}
	plan, err := sv.wk.ConvertImport(wi, opts)
	if err != nil {
		sv.importFailed(w, r, v, err)
		return
	}
	if _, err := sv.wk.Pages.ImportOp(ph, user, wi.Folder, plan, os.DirFS(wi.Notes(sv.wk)), wi.Name, ""); err != nil {
		if pe, ok := refusal.RefusalOf(err); ok {
			wi.KeepReport(plan)
			v.Report, v.Error = sv.reportOf(sv.newReq(r), wi), pe.Text()
			sv.showImport(w, sv.newReq(r), refusalStatus(pe.Kind), v)
			return
		}
		writeFailed(w, r, err)
		return
	}
	_ = os.RemoveAll(wi.Dir(sv.wk))
	http.Redirect(w, r, mdtext.PathURL("page", plan.Index.Slug), http.StatusSeeOther)
}

// importCancel: POST /import/cancel, Cancel on the report: the user's
// waiting import removed at once, or the work on it stopped; back to the
// form.
func (sv *Server) importCancel(w http.ResponseWriter, r *http.Request) {
	id := r.PostFormValue("id")
	sv.wk.SweepImports()
	if sv.wk.CancelImportWork(userOf(r), id) {
		http.Redirect(w, r, "/import", http.StatusSeeOther)
		return
	}
	sv.wk.ImportsMu.Lock()
	wi, ok := sv.wk.UserImport(userOf(r), id)
	if ok && !sv.wk.ImportsMu.Busy[id] {
		_ = os.RemoveAll(wi.Dir(sv.wk))
	}
	busy := sv.wk.ImportsMu.Busy[id]
	sv.wk.ImportsMu.Unlock()
	switch {
	case !ok:
		http.NotFound(w, r)
	case busy:
		http.Error(w, "It is being imported now", http.StatusConflict)
	default:
		http.Redirect(w, r, "/import", http.StatusSeeOther)
	}
}
