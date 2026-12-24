package web

// Whom a page was opened for: the user its writes name, a script's in a
// header, a form's in its first field, held against who asks before the
// write is read further or anything of it noted (Whom a page was opened for
// in docs/spec/security.md).

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"

	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// pageUserHeader names the user a page was opened for on every write its
// script makes (js/pagewrite.js), "" a visitor's page.
const pageUserHeader = "Zone-Page-User"

// pageUserField names them in a form the browser posts itself: its first
// field, which js/forms.js puts there. First, so that it is read without the
// rest, and before anything is done for who asks.
const pageUserField = "page_user"

// peekMax: how much of a form's body is read for its first field.
const peekMax = 8 << 10

// otherUsersPage: why the write r from a page opened for named (pageNamed) is
// refused, and with which status; "" where it is user's own page's and goes on.
// in: someone is let in, by a session or as a public wiki's visitor. No one
// is (401, not the login page, which a script would read as an answer, and at
// which a form's text would be gone): the page's session is over.
func otherUsersPage(r *http.Request, named, user string, in bool) (why string, status int) {
	if in && pageIsOf(named, user) {
		return "", 0
	}
	why, status = otherPageRefused(named), http.StatusForbidden
	if !in {
		status = http.StatusUnauthorized
	}
	if strings.Contains(r.Header.Get("Accept"), "text/html") && !byScript(r) {
		why = otherFormRefused(named)
	}
	return why, status
}

// unnamedRefused answers a write whose body failed with err as its page's user
// was looked for (pageNamed): it is never taken for one that names no one.
func unnamedRefused(w http.ResponseWriter, err error) {
	if errors.Is(err, os.ErrDeadlineExceeded) {
		http.Error(w, "Not saved: what was sent took too long to arrive. Send it again.", http.StatusRequestTimeout)
		return
	}
	http.Error(w, "Bad Request", http.StatusBadRequest)
}

// pageNamed: the user the write r names as its page's, ok false for none (a
// read; a script's or a form's from before a deploy): the header's,
// else the first field's of a form (POST, urlencoded or multipart). For that
// at most peekMax of the body is read, within stallTime in all, and put back,
// so a route reads what was sent, for as long as it takes. err: the body
// failed otherwise than by its end.
func pageNamed(r *http.Request) (named string, ok bool, err error) {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return "", false, nil
	}
	if h, ok := r.Header[pageUserHeader]; ok {
		return h[0], true, nil
	}
	// Its error is a parameter's, which a form's reading passes over too.
	kind, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	pairs, parts := kind == "application/x-www-form-urlencoded", kind == "multipart/form-data"
	if r.Method != http.MethodPost || r.Body == nil || !pairs && !parts {
		return "", false, nil
	}
	start := &bodyStart{body: r.Body}
	readWithin(r, stallTime)
	if pairs {
		named, ok = firstPair(start)
	} else {
		named, ok = firstPart(start, params["boundary"])
	}
	if start.err != nil {
		return "", false, start.err // its time isn't lifted: nothing more is read
	}
	readAsItComes(r)
	r.Body = struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(start.read), r.Body), r.Body}
	return named, ok, nil
}

// bodyStart reads the first peekMax of body, as if it ended there, and keeps
// what it read; err: how the body failed, but for its end.
type bodyStart struct {
	body io.Reader
	read []byte
	err  error
}

func (s *bodyStart) Read(p []byte) (int, error) {
	p = p[:min(len(p), peekMax-len(s.read))]
	if len(p) == 0 {
		return 0, io.EOF
	}
	n, err := s.body.Read(p)
	s.read = append(s.read, p[:n]...)
	if err != nil && err != io.EOF {
		s.err = err
	}
	return n, err
}

// firstPair: the value of an urlencoded form's first field where that is
// pageUserField.
func firstPair(body io.Reader) (value string, ok bool) {
	pair, _ := bufio.NewReaderSize(body, 1<<10).ReadString('&') // its error: the end, or bodyStart's
	name, value, _ := strings.Cut(strings.TrimSuffix(pair, "&"), "=")
	if name != pageUserField {
		return "", false
	}
	if plain, err := url.QueryUnescape(value); err == nil {
		value = plain // else as sent, which is no user's name
	}
	return value, true
}

// firstPart: firstPair of a multipart form.
func firstPart(body io.Reader, boundary string) (value string, ok bool) {
	part, err := multipart.NewReader(body, boundary).NextPart()
	if err != nil || part.FormName() != pageUserField || part.FileName() != "" {
		return "", false // not parseable: the route says so
	}
	b, _ := io.ReadAll(io.LimitReader(part, 1<<10)) // cut short, no user's name; its error as above
	return string(b), true
}

// pageIsOf: whether a page opened for named ("" a visitor's) is user's, the
// one who asks now.
func pageIsOf(named, user string) bool {
	if user == store.Visitor {
		user = "" // a visitor's page names no one (the shell's data-user)
	}
	return named == user
}

// otherPageRefused: why a write from a page opened for named ("" a
// visitor's) wasn't done, in words that fit any page and are true with the 403
// and the 401 alike: someone else may be signed in now, or no one. A page that
// names no one is refused as someone has signed in since, or as the wiki is no
// longer public. They never say who is signed in now, nor whether anyone is, and
// repeat named only where it is a user's name: it is the request's to make up.
// Nor do they send anyone to a reload with text not copied: an editor's is lost
// by it, its copies in the browser gone as the next user's page loads.
func otherPageRefused(named string) string {
	if named == "" {
		return "Not saved: nothing can be saved from this page as it was opened. Copy anything you typed, then reload the page."
	}
	as := ""
	if place.UserNameRE.MatchString(named) {
		as = " as " + named
	}
	return "Not saved: you’re no longer signed in" + as + " in this browser. Sign in" + as +
		" in another tab, then try again here."
}

// otherFormRefused: otherPageRefused for a form the browser posted, whose
// answer stands in place of the page: the way on is to reload the answer,
// which sends the form again. Not Back, which may put the text into a page
// that is the next user's by then.
func otherFormRefused(named string) string {
	if named == "" {
		return "Not saved: nothing can be saved from this page as it was opened. To send what you entered again, " +
			"make sure in another tab that no one is signed in in this browser, then reload this page and confirm."
	}
	as := ""
	if place.UserNameRE.MatchString(named) {
		as = " as " + named
	}
	return "Not saved: you’re no longer signed in" + as + " in this browser. Nothing you entered is lost: sign in" + as +
		" in another tab, then reload this page and confirm to send it again."
}
