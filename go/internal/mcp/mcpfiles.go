// Files for assistants: the uploads in _assets/ (uploads.go), read and
// added over MCP (read_file, upload_file) and, for a file too big to pass
// through a tool call or one on the assistant's disk, over HTTP: with an
// upload ticket from upload_file, or with the MCP token in place of a
// session (POST /api/upload, GET /_assets/…: mcpfilesweb.go).

package mcp

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/wiki"
)

// What passes through a tool call: the whole file is in the assistant's
// context, as text or base64, so the tools take and give small files only.
// A bigger one goes over HTTP (fileRoutesHint).
const (
	toolUploadMax = 1 << 20   // upload_file
	toolImageMax  = 4 << 20   // read_file: an image, as the model sees it
	toolTextMax   = 200 << 10 // read_file: a text file; more is cut off
)

// fileRoutesHint: how an assistant with a shell fetches a file of any size.
func fileRoutesHint(base string) string {
	return "With a shell, a file of any size comes over HTTP with your MCP token: " +
		"`curl -H 'Authorization: Bearer <token>' -o NAME " + base + "<url>`."
}

// noTaskWithID: upload_file's answer for a task its user doesn't see, also
// one moved out of their sight or deleted while the upload waited.
const noTaskWithID = "No task with this id"

// ticketHint: how an assistant with a shell sends a file of any size.
const ticketHint = "With a shell, call upload_file with the filename (and page) alone: " +
	"the answer is a curl command that sends the file from disk."

// uploadFileTool: a file into the uploads, from its text or its bytes as
// base64; the answer is the markdown that links it. As the browser's upload
// (apiUpload), but it asks nobody: a taken name gets a number.
func (tl *Tools) uploadFileTool(ph shared.PagesHeld, args jsonobj.Obj, base string, user asker.Asker) (string, error) {
	name, err := strArg(args, "filename", true)
	if err != nil {
		return "", err
	}
	if name = pagefiles.UploadName(name); name == "" {
		return "", ToolErr("filename must be a file's name, e.g. 'report.pdf'")
	}
	data, given, err := tl.uploadGiven(args)
	if err != nil {
		return "", err
	}
	mark, err := mcpMark(args)
	if err != nil {
		return "", err
	}
	page, err := strArg(args, "page", false)
	if err != nil {
		return "", err
	}
	owner, ours := tl.wk.Shared.UploadPlace(user, page)
	// page names a task by its id: the file is the task's.
	task, isTask, err := tl.uploadTaskRef(user, page)
	if err != nil {
		return "", err
	} else if isTask {
		var ok bool
		if owner, ok = tl.wk.Shared.TaskUploadPlace(user, task, false); !ok {
			return "", ToolErr(noTaskWithID)
		}
	} else if !ours {
		return "", ToolErr("Nothing uploaded: " + tl.NotYours(strings.Trim(page, "/"), user))
	}
	if !given {
		// No content: the file is on the assistant's disk, which sends it
		// itself, with a ticket for this one upload: none for a place user
		// doesn't write in, which the upload would refuse.
		if err := tl.wk.Shared.MayUpload(user, owner); err != nil {
			return "", err
		}
		via, _ := jsonobj.As[string](args[ViaArg])
		ticket := tl.wk.Shared.NewUploadTicket(shared.UploadTicket{User: user, Handed: tl.By, Via: via, Name: name, Page: page, Task: task})
		return "Nothing uploaded yet. Send the file from a shell within " + store.Itoa(int(shared.TicketLifetime.Minutes())) + " minutes, PATH being where it is on disk:\n" +
			"curl -H 'Authorization: Bearer " + ticket + "' -F file=@PATH " + base + "/api/upload\n" +
			"This works once, for this file alone (at most " + store.FormatSize(tl.wk.Store.Settings().UploadLimit()) + "): it is saved as " + name +
			" (a taken name gets a number; " + tl.wk.Access.WhoOpens(owner, user) + "), and the answer has the markdown that links it. " +
			"Without a shell, call again with the file as text or content_base64 (at most " + store.FormatSize(toolUploadMax) + ").", nil
	}
	name, err = tl.wk.Pages.StoreFreeUpload(ph, user, owner, name, bytes.NewReader(data), mark)
	if err != nil {
		return "", uploadToolErr(err)
	}
	return "Uploaded " + name + " (" + store.FormatSize(int64(len(data))) + "; " + tl.wk.Access.WhoOpens(owner, user) + "). " +
		"It shows on a page or in a task once linked there, as markdown:\n" + UploadMarkdown(owner, page, name) + unversionedOf(tl.wk.Shared.GitIgnored(pagefiles.UploadRel(owner, name))).note(), nil
}

// uploadToolErr: err, StoreFreeUpload's, as upload_file answers it: its
// refusal of a task its user doesn't see (any more) in the words
// upload_file has for one (noTaskWithID), any other as it is.
func uploadToolErr(err error) error {
	if pe, ok := refusal.RefusalOf(err); ok && pe.Kind == refusal.RefusedNotFound {
		return ToolErr(noTaskWithID)
	}
	return err
}

// uploadGiven: the file's bytes as upload_file's text or content_base64 has
// them (uploadData); given false where the call has neither.
func (tl *Tools) uploadGiven(args jsonobj.Obj) (data []byte, given bool, err error) {
	text, err := strArg(args, "text", false)
	if err != nil {
		return nil, false, err
	}
	encoded, err := strArg(args, "content_base64", false)
	if err != nil {
		return nil, false, err
	}
	isText, isBase64 := args.Has("text"), args.Has("content_base64")
	switch {
	case isText && isBase64:
		return nil, false, ToolErr("Give the file as text (a text file) or as content_base64 (any file), not both")
	case !isText && !isBase64:
		return nil, false, nil
	}
	data, err = tl.uploadData(isBase64, text, encoded)
	return data, true, err
}

// uploadData: the bytes upload_file was given, as text or as base64;
// refused where they aren't base64, are none, or too many for a call.
func (tl *Tools) uploadData(isBase64 bool, text, encoded string) ([]byte, error) {
	data := []byte(text)
	if isBase64 {
		clean := strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, encoded)
		var err error
		if data, err = base64.StdEncoding.DecodeString(clean); err != nil {
			if data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(clean, "=")); err != nil {
				return nil, ToolErr("content_base64 isn't base64")
			}
		}
	}
	if len(data) == 0 {
		return nil, ToolErr("The file is empty")
	}
	if limit := min(int64(toolUploadMax), tl.wk.Store.Settings().UploadLimit()); int64(len(data)) > limit {
		return nil, ToolErr("Too large to pass in a tool call: at most " + store.FormatSize(limit) + ". " + ticketHint)
	}
	return data, nil
}

// UploadMarkdown: the markdown that links the upload name of owner:
// an image and an HTML file shown, any other file linked; written for page's
// text, where the link is relative from page's file when owner keeps
// page's uploads (PageUploadURLIn), else the file's address (a task's file: page is its
// id, which no page's link is written for; no page).
func UploadMarkdown(owner wiki.Place, page, name string) string {
	link := "[" + name + "](" + pagefiles.PageUploadURLIn(owner, page, name) + ")"
	if strings.HasPrefix(pagefiles.MediaType(name), "image/") || mdtext.IsHTMLFile(name) {
		link = "!" + link
	}
	return link
}

// shortTaskRefRE: what upload_file's page takes for a task's id short of
// the whole one: the 8-character short id the tools show, or more of it.
var shortTaskRefRE = regexp.MustCompile(`^[0-9a-f]{8}[0-9a-f-]{0,28}$`)

// uploadTaskRef: the task upload_file's page names, if it names one: its
// whole id; the short id the tools show (or more of the id), a
// [[task:…]] reference or a /tasks?task=… link, when no page goes by the
// name, resolved among the tasks user sees (none, or several, refused:
// never a file for a task the assistant meant left with everyone's). One of
// two of one id is refused by its copy's name: a task's files are found by its
// id alone, so the file could go to the other's space.
func (tl *Tools) uploadTaskRef(user asker.Asker, page string) (id string, isTask bool, err error) {
	ref := strings.ToLower(strings.TrimSpace(page))
	if tasklogic.UUID4RE.MatchString(ref) {
		return ref, true, nil
	}
	if !shortTaskRefRE.MatchString(place.ParseTaskRef(ref).ID) && !taskLinkRE.MatchString(ref) {
		return "", false, nil
	}
	// A page by that name: the file is for it. One that can't be looked at
	// (an unreadable folder) refuses: never a task's then, whose readers
	// may not be the page's.
	if there, err := tl.wk.Pages.PageThere(nil, strings.Trim(page, "/")); err != nil {
		return "", false, err
	} else if there {
		return "", false, nil
	}
	t, err := tl.findTask(ref, user)
	if err != nil {
		return "", false, err
	}
	names, err := tl.wk.Tasks.TaskNames(user)
	if err != nil {
		return "", false, err
	}
	if names.Of(t) != t.ID && strings.ContainsAny(ref, "@%") {
		return "", false, ToolErr("Another task has the same id in another space, and the file might go to that one: nothing was uploaded. Delete one of the two first")
	}
	return t.ID, true, nil
}

// UploadFile: the file a link's target names (as a page has it:
// "/_assets/My%20Deck.pdf", "/uploads/main/My%20Deck.pdf", with or without
// the wiki's address before it; any form Access.UploadAt reads), for
// user: an upload of the main space while they are in it, one of their
// own private ones, one of a made space they are in, or a task's they
// see, as its place and name, which OpenUpload and StatUpload read it by
// (it reads no disk). ok false: a name no file of theirs can have, as for
// one that isn't theirs, and an address that is no place's.
func (tl *Tools) UploadFile(target string, user asker.Asker) (owner wiki.Place, name string, ok bool) {
	if u, err := url.Parse(strings.TrimSpace(target)); err == nil {
		target = u.Path // unescaped, without address, query and fragment
	}
	p, file, ok := tl.wk.Access.UploadAt(target)
	if !ok {
		return wiki.Place{}, "", false
	}
	// Sees, the member's question, which the connection's limit narrows:
	// for a user's or a made space's place, the only kinds UploadAt gives
	// beside the main space's and a task's, what Theirs asks too.
	if !tl.wk.Access.Sees(p, user) {
		return wiki.Place{}, "", false
	}
	if _, ok = tl.wk.Shared.UploadPath(p, file); !ok {
		return wiki.Place{}, "", false
	}
	return p, file, true
}

// pageUploadFile: the file target, a link relative to the page (as page's
// text has it: "_assets/a.png", "../_assets/My%20Deck.pdf"), names, for
// user: ResolveUpload from the page's rel and its place, so only a file of
// that page's own place's uploads, then asked as UploadFile asks (Sees,
// narrowed by the connection, and UploadPath) of that place. Whether the
// page is there isn't asked: the place is all the answer rests on.
func (tl *Tools) pageUploadFile(page, target string, user asker.Asker) (owner wiki.Place, name string, ok bool) {
	rel := strings.Trim(strings.TrimSpace(page), "/")
	if rel == "" {
		return wiki.Place{}, "", false
	}
	if !strings.HasSuffix(rel, ".md") {
		rel += ".md" // its file, as the render resolves the page's links from
	}
	p := tl.wk.Access.PlaceOf(rel)
	if name, ok = pagefiles.ResolveUploadIn(p, rel, strings.TrimSpace(target)); !ok {
		return wiki.Place{}, "", false
	}
	if p.WikiGuide() {
		p = place.Everyone() // the guide's uploads are the main space's (UploadPlace)
	}
	if !tl.wk.Access.Sees(p, user) {
		return wiki.Place{}, "", false
	}
	if _, ok = tl.wk.Shared.UploadPath(p, name); !ok {
		return wiki.Place{}, "", false
	}
	return p, name, true
}

// toolImages: the image types a model is shown (SVG is text).
var toolImages = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// readFileTool: an upload for the assistant: an image as an image, a text
// file as its text; anything else (a PDF, an archive) is only named, with
// the way to fetch it.
func (tl *Tools) readFileTool(args jsonobj.Obj, base string, user asker.Asker) ([]ToolContent, error) {
	target, err := strArg(args, "url", true)
	if err != nil {
		return nil, err
	}
	page, err := strArg(args, "page", false)
	if err != nil {
		return nil, err
	}
	f, name, err := tl.openAsked(page, target, user)
	if errors.Is(err, fs.ErrNotExist) {
		// Not naming it: one that isn't the user's is no file, like one that isn't there.
		return nil, ToolErr("No such file: give a link's target as the page or task has it, e.g. '/_assets/photo.png', " +
			"or a link relative to the page ('_assets/photo.png', '../_assets/photo.png') with that page as page")
	} else if err != nil {
		// Theirs, but the store can't open it (an unreadable folder, a link
		// on the way): said as that, never as a file that isn't there.
		oplog.Logf("read_file can't open %s: %v", name, err)
		return nil, ToolErr("This file can't be read now (see Zonewiki's log)")
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return fileToolContent(f, name, st.Size(), base)
}

// openAsked: the file a link's target names, relative to the page
// (pageUploadFile) or by its address (UploadFile), open, and its name;
// fs.ErrNotExist for none that user may read.
func (tl *Tools) openAsked(page, target string, user asker.Asker) (fs.File, string, error) {
	owner, name, ok := tl.pageUploadFile(page, target, user)
	if !ok {
		owner, name, ok = tl.UploadFile(target, user)
	}
	if !ok {
		return nil, "", fs.ErrNotExist
	}
	f, err := tl.wk.Shared.OpenUpload(owner, name)
	return f, name, err
}

// fileToolContent: read_file's answer for the file name of size bytes,
// read from f: an image as an image, a text file as its text (cut off
// after toolTextMax), anything else only named. A read that fails is the
// tool's error, never a short or empty text shown as the file's.
func fileToolContent(f io.Reader, name string, size int64, base string) ([]ToolContent, error) {
	kind := pagefiles.MediaType(name)
	about := name + " (" + kind + ", " + store.FormatSize(size) + ")"
	if toolImages[kind] {
		if size > toolImageMax {
			return TextContent(about + ": too large to show here (at most " + store.FormatSize(toolImageMax) + "). " + fileRoutesHint(base)), nil
		}
		data, err := io.ReadAll(io.LimitReader(f, toolImageMax+1))
		if err != nil {
			return nil, err
		}
		return []ToolContent{{Type: "text", Text: about},
			{Type: "image", Data: base64.StdEncoding.EncodeToString(data), MimeType: kind}}, nil
	}
	head := make([]byte, toolTextMax+utf8.UTFMax)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, err
	}
	head = head[:n]
	cut := size > toolTextMax
	if cut {
		head = head[:toolTextMax]
		for len(head) > 0 && !utf8.Valid(head) { // not in the middle of a character
			head = head[:len(head)-1]
		}
	}
	if !utf8.Valid(head) || bytes.IndexByte(head, 0) >= 0 {
		return TextContent(about + ": not text or an image, so it can't be shown here. " + fileRoutesHint(base)), nil
	}
	text := about + ":\n\n" + string(head)
	if cut {
		text += "\n\n[cut off after " + store.FormatSize(toolTextMax) + ". " + fileRoutesHint(base) + "]"
	}
	return TextContent(text), nil
}
