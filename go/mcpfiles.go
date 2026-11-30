// Files for assistants: the uploads in _assets/ (uploads.go), read and
// added over MCP (read_file, upload_file) and, for a file too big to pass
// through a tool call or one on the assistant's disk, over HTTP: with an
// upload ticket from upload_file, or with the MCP token in place of a
// session (POST /api/upload, GET /_assets/…).
package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"zonewiki/internal/jsonobj"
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

// ticketHint: how an assistant with a shell sends a file of any size.
const ticketHint = "With a shell, call upload_file with the filename (and page) alone: " +
	"the answer is a curl command that sends the file from disk."

// uploadFileTool: a file into the uploads, from its text or its bytes as
// base64; the answer is the markdown that links it. As the browser's upload
// (apiUpload), but it asks nobody: a taken name gets a number.
func uploadFileTool(args jsonObj, base string, user asker) (string, error) {
	name, err := strArg(args, "filename", true)
	if err != nil {
		return "", err
	}
	if name = uploadName(name); name == "" {
		return "", toolErr("filename must be a file's name, e.g. 'report.pdf'")
	}
	text, err := strArg(args, "text", false)
	if err != nil {
		return "", err
	}
	encoded, err := strArg(args, "content_base64", false)
	if err != nil {
		return "", err
	}
	if args.Has("text") && args.Has("content_base64") {
		return "", toolErr("Give the file as text (a text file) or as content_base64 (any file), not both")
	}
	page, err := strArg(args, "page", false)
	if err != nil {
		return "", err
	}
	owner, ours := uploadPlace(user, page)
	// page names a task by its id: the file is the task's.
	task, isTask, err := uploadTaskRef(user, page)
	if err != nil {
		return "", err
	} else if isTask {
		var ok bool
		if owner, ok = taskUploadPlace(user, task); !ok {
			return "", toolErr("No task with this id")
		}
	} else if !ours {
		return "", toolErr("Nothing uploaded: " + notYours(strings.Trim(page, "/"), user))
	}
	if !args.Has("text") && !args.Has("content_base64") {
		// No content: the file is on the assistant's disk, which sends it
		// itself, with a ticket for this one upload.
		via, _ := jsonobj.As[string](args[viaArg])
		ticket := newUploadTicket(uploadTicket{user: user, via: via, name: name, page: page, task: task})
		return "Nothing uploaded yet. Send the file from a shell within " + itoa(int(ticketLifetime.Minutes())) + " minutes, PATH being where it is on disk:\n" +
			"curl -H 'Authorization: Bearer " + ticket + "' -F file=@PATH " + base + "/api/upload\n" +
			"This works once, for this file alone (at most " + formatSize(settings().uploadMax()) + "): it is saved as " + name +
			" (a taken name gets a number; " + whoOpens(owner) + "), and the answer has the markdown that links it. " +
			"Without a shell, call again with the file as text or content_base64 (at most " + formatSize(toolUploadMax) + ").", nil
	}
	data := []byte(text)
	if args.Has("content_base64") {
		clean := strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, encoded)
		if data, err = base64.StdEncoding.DecodeString(clean); err != nil {
			if data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(clean, "=")); err != nil {
				return "", toolErr("content_base64 isn't base64")
			}
		}
	}
	if len(data) == 0 {
		return "", toolErr("The file is empty")
	}
	if limit := min(int64(toolUploadMax), settings().uploadMax()); int64(len(data)) > limit {
		return "", toolErr("Too large to pass in a tool call: at most " + formatSize(limit) + ". " + ticketHint)
	}
	name = freeUploadName(owner, name)
	if err := storeUpload(user, owner, name, bytes.NewReader(data), mcpMark(args)); err != nil {
		return "", err
	}
	return "Uploaded " + name + " (" + formatSize(int64(len(data))) + "; " + whoOpens(owner) + "). " +
		"It shows on a page or in a task once linked there, as markdown:\n" + uploadMarkdown(owner, name), nil
}

// uploadMarkdown: the markdown that links the upload name of owner: an
// image shown, any other file linked.
func uploadMarkdown(owner place, name string) string {
	link := "[" + name + "](" + uploadURL(owner, name) + ")"
	if strings.HasPrefix(mediaType(name), "image/") {
		link = "!" + link
	}
	return link
}

// whoOpens: who can open an upload of owner, in words for a tool's answer.
func whoOpens(owner place) string {
	switch owner.kind {
	case ofUser:
		return "private: only " + owner.name + " can open it"
	case ofGroup:
		return "the group's: only who is in @" + owner.name + " can open it"
	case ofTask:
		return "the task's: who sees the task can open it"
	}
	return "everyone who uses the wiki can open it"
}

// ---- upload tickets ----

// uploadTicket: the right to send one file over HTTP, which upload_file
// hands an assistant that has the file on disk and a shell: a tool call
// carries a file only as text in the model's context, and the token routes
// below need the MCP token, which an assistant connected over OAuth never
// holds. It is far less than that token: one POST /api/upload, of the file
// and to the place the call named, within ticketLifetime, as the asker the
// call came from (so with what its connection was given less). Kept in
// memory by its hash, as an authorization code is (oauth.go): a restart
// drops the few that are open.
type uploadTicket struct {
	user    asker
	via     string // the connection's name, for the commit (mcpMark)
	name    string // the file's name in the wiki, whatever it is called on disk
	page    string // where it goes, as upload_file's page said
	task    string // or the task whose file it is (its whole id)
	expires time.Time
}

const (
	ticketLifetime = 5 * time.Minute
	// ticketPrefix tells a ticket from a token, for the refusal of a spent one.
	ticketPrefix = "upload-"
	// ticketsPerUser: how many a user's assistants hold at once; one more
	// ends the oldest, so asking can't fill the memory.
	ticketsPerUser = 20
)

var uploadTickets = struct {
	sync.Mutex
	byHash map[string]uploadTicket
}{byHash: map[string]uploadTicket{}}

func newUploadTicket(t uploadTicket) string {
	ticket := ticketPrefix + newToken()
	t.expires = now().Add(ticketLifetime)
	uploadTickets.Lock()
	defer uploadTickets.Unlock()
	held, oldest := 0, ""
	for hash, old := range uploadTickets.byHash {
		switch {
		case !now().Before(old.expires):
			delete(uploadTickets.byHash, hash)
		case old.user.Name == t.user.Name:
			held++
			if oldest == "" || old.expires.Before(uploadTickets.byHash[oldest].expires) {
				oldest = hash
			}
		}
	}
	if held >= ticketsPerUser {
		delete(uploadTickets.byHash, oldest)
	}
	uploadTickets.byHash[hashToken(ticket)] = t
	return ticket
}

// takeUploadTicket: the ticket the request brings as its bearer token,
// once: it is spent by being shown, whatever becomes of the upload. None
// for any other route, for one that ran out, and for one whose user is no
// more (removed or disabled since).
func takeUploadTicket(r *http.Request) (uploadTicket, bool) {
	given := bearerOf(r)
	if r.Method != http.MethodPost || r.URL.Path != "/api/upload" || !strings.HasPrefix(given, ticketPrefix) {
		return uploadTicket{}, false
	}
	uploadTickets.Lock()
	defer uploadTickets.Unlock()
	hash := hashToken(given)
	t, found := uploadTickets.byHash[hash]
	delete(uploadTickets.byHash, hash)
	if !found || !now().Before(t.expires) || !validGrantUser(settings(), t.user.Name) {
		return uploadTicket{}, false
	}
	return t, true
}

func bearerOf(r *http.Request) string {
	given, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return strings.TrimSpace(given)
}

type uploadTicketKey struct{}

// ticketOf: the ticket the request was let in with, which says what it
// uploads and where: nothing in its form does (apiUpload).
func ticketOf(r *http.Request) (uploadTicket, bool) {
	t, ok := r.Context().Value(uploadTicketKey{}).(uploadTicket)
	return t, ok
}

// shortTaskRefRE: what upload_file's page takes for a task's id short of
// the whole one: the 8-character short id the tools show, or more of it.
var shortTaskRefRE = regexp.MustCompile(`^[0-9a-f]{8}[0-9a-f-]{0,28}$`)

// uploadTaskRef: the task upload_file's page names, if it names one: its
// whole id; the short id the tools show (or more of the id), a
// [[task:…]] reference or a /tasks?task=… link, when no page goes by the
// name, resolved among the tasks user sees (none, or several, refused:
// never a file for a task the assistant meant left with everyone's).
func uploadTaskRef(user asker, page string) (id string, isTask bool, err error) {
	ref := strings.ToLower(strings.TrimSpace(page))
	if uuid4RE.MatchString(ref) {
		return ref, true, nil
	}
	if !shortTaskRefRE.MatchString(ref) && !taskLinkRE.MatchString(ref) {
		return "", false, nil
	}
	if p := safePath(strings.Trim(page, "/")); p != "" && exists(p) {
		return "", false, nil // a page by that name: the file is for it
	}
	t, err := findTask(ref, user)
	if err != nil {
		return "", false, err
	}
	return t.ID, true, nil
}

// The targets of links to uploads: a shared one, a task's (and one in a
// user's or a group's folder, privateUploadRE).
var (
	sharedUploadRE = regexp.MustCompile(`^/_assets/([^/\\]+)$`)
	taskUploadRE   = regexp.MustCompile(`^/` + taskFilesDir + `/([^/\\]+)/_assets/([^/\\]+)$`)
)

// uploadFile: the file a link's target names (as a page has it:
// "/_assets/My%20Deck.pdf", with or without the wiki's address before it),
// for user: a shared upload, one of their own private ones, or one of a
// group they are in. ok false: no such file, as for one that isn't theirs.
func uploadFile(target string, user asker) (path, name string, ok bool) {
	if u, err := url.Parse(strings.TrimSpace(target)); err == nil {
		target = u.Path // unescaped, without address, query and fragment
	}
	var owner place // no one's, until the target says whose
	if m := sharedUploadRE.FindStringSubmatch(target); m != nil {
		owner, name = everyone(), m[1]
	} else if m := privateUploadRE.FindStringSubmatch(target); m != nil {
		// Its place as its path says it (the name as written: "Alice" is no one's folder here).
		if p := placeOf(m[1] + "/" + m[2] + "/_assets"); p.name == m[2] && p.theirs(user) {
			owner, name = p, m[3]
		}
	} else if m := taskUploadRE.FindStringSubmatch(target); m != nil {
		if p := taskPlace(m[1]); p.sees(user) {
			owner, name = p, m[2]
		}
	}
	path, ok = uploadPath(owner, name)
	if !ok {
		return "", "", false
	}
	if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
		return "", "", false
	}
	return path, name, true
}

// toolImages: the image types a model is shown (SVG is text).
var toolImages = map[string]bool{"image/png": true, "image/jpeg": true, "image/gif": true, "image/webp": true}

// readFileTool: an upload for the assistant: an image as an image, a text
// file as its text; anything else (a PDF, an archive) is only named, with
// the way to fetch it.
func readFileTool(args jsonObj, base string, user asker) ([]toolContent, error) {
	target, err := strArg(args, "url", true)
	if err != nil {
		return nil, err
	}
	path, name, ok := uploadFile(target, user)
	if !ok {
		// Not naming it: one that isn't the user's is no file, like one that isn't there.
		return nil, toolErr("No such file: give a link's target as the page or task has it, e.g. '/_assets/photo.png'")
	}
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	kind, size := mediaType(name), st.Size()
	about := name + " (" + kind + ", " + formatSize(size) + ")"
	if toolImages[kind] {
		if size > toolImageMax {
			return textContent(about + ": too large to show here (at most " + formatSize(toolImageMax) + "). " + fileRoutesHint(base)), nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return []toolContent{{Type: "text", Text: about},
			{Type: "image", Data: base64.StdEncoding.EncodeToString(data), MimeType: kind}}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	head := make([]byte, toolTextMax+utf8.UTFMax)
	n, _ := f.Read(head)
	head = head[:n]
	cut := size > toolTextMax
	if cut {
		head = head[:toolTextMax]
		for len(head) > 0 && !utf8.Valid(head) { // not in the middle of a character
			head = head[:len(head)-1]
		}
	}
	if !utf8.Valid(head) || bytes.IndexByte(head, 0) >= 0 {
		return textContent(about + ": not text or an image, so it can't be shown here. " + fileRoutesHint(base)), nil
	}
	text := about + ":\n\n" + string(head)
	if cut {
		text += "\n\n[cut off after " + formatSize(toolTextMax) + ". " + fileRoutesHint(base) + "]"
	}
	return textContent(text), nil
}

// ---- the file routes with a token ----

// tokenForFiles: the request is an upload or the download of one, and
// brings a bearer token: an assistant's, not a browser's.
func tokenForFiles(r *http.Request) bool {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return false
	}
	p := r.URL.Path
	switch r.Method {
	case http.MethodPost:
		return p == "/api/upload"
	case http.MethodGet, http.MethodHead:
		return sharedUploadRE.MatchString(p) || privateUploadRE.MatchString(p) || taskUploadRE.MatchString(p)
	}
	return false
}

type byTokenKey struct{}

// byToken: the request came with an MCP token or an upload ticket, not a
// session.
func byToken(r *http.Request) bool {
	ok, _ := r.Context().Value(byTokenKey{}).(bool)
	return ok
}

// tokenRequest: r as its token's user, as /mcp takes the token (mcpEndpoint),
// or as the asker its upload ticket was made for: a wrong one is 401 and
// counts against the client like a wrong password. ok false: answered.
func tokenRequest(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	user, via := asker{}, ""
	ticket, ticketed := uploadTicket{}, false
	ok, wait := mcpThrottle.try(clientKey(r), "", func() (ok bool) {
		if ticket, ticketed = takeUploadTicket(r); ticketed {
			user, via = ticket.user, ticket.via
			return true
		}
		user, via, ok = mcpAuthorized(r)
		return ok
	})
	if wait > 0 {
		w.Header().Set("Retry-After", itoa(int(wait.Seconds())+1))
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": waitMessage(wait)})
		return r, false
	}
	if !ok {
		msg := "Unauthorized: wrong bearer token"
		if strings.HasPrefix(bearerOf(r), ticketPrefix) {
			msg = "Unauthorized: this upload ticket was used or ran out. Call upload_file again for a new one"
		}
		w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": msg})
		return r, false
	}
	r = withAsker(r, user, via)
	ctx := context.WithValue(r.Context(), byTokenKey{}, true)
	if ticketed {
		ctx = context.WithValue(ctx, uploadTicketKey{}, ticket)
	}
	return r.WithContext(ctx), true
}
