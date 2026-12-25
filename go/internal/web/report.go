// Report a problem (docs/spec/navigation.md, Reporting a problem): a signed-in
// user writes what went wrong, and Zonewiki mails it to whoever runs it
// (ZONE_REPORT_TO), with the context the dialog showed them. Without the
// setting, or without mail, there is no dialog, no menu item and no route.
// Nothing of a report is stored or logged: it is read into memory, mailed
// and forgotten (with ZONE_MAIL_SPOOL the mail's file is the mail on its
// way).

package web

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// What a report may hold. The form's parts are read up to these and no
// further, and the whole of it is bounded before (reportMax).
const (
	reportTextMax    = 10000    // characters of the text (report.html's maxlength)
	reportContextMax = 8 << 10  // bytes of what the page adds
	reportReplyMax   = 254      // bytes of an address (people.ValidEmail)
	reportPictureMax = 5 << 20  // bytes of the picture (js/report.js asks it first)
	reportFormMax    = 64 << 10 // bytes of all but the picture, the parts' headers with them
	reportMax        = reportPictureMax + reportFormMax
)

// reportBodyWait: how long a report's form may take to come, once it is its
// turn, and how long it may wait for its turn: 5 MB over a slow phone's
// line. A var for the tests.
var reportBodyWait = 5 * time.Minute

// reportPictures: the kinds of picture a report takes, told by their bytes.
// No SVG: it can hold a script.
var reportPictures = []string{"image/png", "image/jpeg", "image/webp"}

func (sv *Server) reportRoutes(mux *http.ServeMux) {
	if sv.wk.Store.Cfg.Mail.Reports() {
		mux.HandleFunc("POST /api/report", sv.apiReport)
	}
}

// reportForm: the dialog (report.html): the user's confirmed address, and
// the lines Zonewiki itself adds to the mail (reportFacts).
type reportForm struct {
	Email, Facts string
}

// reportFormOf: the dialog for who asks; nil where reports are off or
// nobody is signed in.
func (sv *Server) reportFormOf(rq *shared.Req) *reportForm {
	u := sv.wk.Store.Settings().Users[rq.User.Name]
	if u == nil || rq.Asked == nil || !sv.wk.Store.Cfg.Mail.Reports() {
		return nil
	}
	return &reportForm{Email: u.Email, Facts: sv.reportFacts(rq.Asked.Host, u.Name)}
}

// reportHost: the wiki's host name: base-url's, else the one the request
// came to (hostAllowed).
func (sv *Server) reportHost(asked string) string {
	if u, err := url.Parse(sv.wk.Store.Settings().BaseURL); err == nil && u.Host != "" {
		return u.Host
	}
	return asked
}

// reportFacts: what Zonewiki says itself of a report, as the dialog shows it
// and the mail has it: nothing of it is taken from the form.
func (sv *Server) reportFacts(host, user string) string {
	return fmt.Sprintf("Version: %s (%s)\nWiki: %s\nUser: %s\n", store.Version, sv.wk.Store.Cfg.Build, sv.reportHost(host), user)
}

// report: a report's form as it was read and checked.
type report struct {
	text, context, reply string
	picture              []byte
	pictureType          string
}

// reportRefused: why a report isn't sent, as the dialog says it.
type reportRefused struct {
	status int
	why    string
}

func (e *reportRefused) Error() string { return e.why }

// reportTooSlow: a form past reportBodyWait, or one that stood still.
func reportTooSlow() error {
	return &reportRefused{http.StatusRequestTimeout, "The report took too long to get here, so it wasn't sent. Try again, or without the screenshot."}
}

// apiReport: POST /api/report, the dialog's form (multipart). It takes a
// user's reports one at a time, and after a few in a row each next one
// waits (reportThrottle, by user), asked before the form is read. A form
// that is refused doesn't count; a report given to the mail server does,
// sent or not. The form may take minutes to come, so whether its sender is
// still signed in, and a user, is asked again before it is mailed. One that
// waited longer than reportBodyWait for the user's reports before it is
// refused unread: many at once would hold their connections for all their
// times in a row.
func (sv *Server) apiReport(w http.ResponseWriter, r *http.Request) {
	user := userOf(r).Name
	if sv.wk.Store.Settings().Users[user] == nil {
		http.NotFound(w, r)
		return
	}
	if r.ContentLength > reportMax {
		tooLargeError(w, reportMax)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, reportMax)
	var err error
	var untold error // whether they still are can't be said
	signedIn := true
	arrived := time.Now()
	_, wait := sv.reportThrottle.TryTold(sv.wk.Store, user, "", func() store.TryOutcome {
		if time.Since(arrived) > reportBodyWait {
			err = reportTooSlow()
			return store.TryNeither
		}
		readWithin(r, reportBodyWait)
		var rep *report
		if rep, err = readReport(r); err != nil {
			return store.TryNeither
		}
		sv.wk.Spaces.ReloadSettings()
		if _, signedIn, _, untold = sv.signedIn(sv.wk.Store.Settings(), r); !signedIn {
			return store.TryNeither
		}
		err = sv.mailReport(r.Host, user, rep)
		return store.TryWrong
	})
	var refused *reportRefused
	switch {
	case wait > 0:
		http.Error(w, reportWait(wait), http.StatusTooManyRequests)
	case untold != nil:
		sessionUntold(w)
	case !signedIn:
		toLogin(w, r) // as checks answers one who isn't
	case errors.As(err, &refused):
		http.Error(w, refused.why, refused.status)
	case tooLarge(err):
		tooLargeError(w, reportMax)
	case err != nil:
		http.Error(w, "The report couldn't be sent: Zonewiki's mail didn't go out. Try again later.", http.StatusBadGateway)
	default:
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}
}

// reportWait: the answer to a user who sent several reports in a row.
func reportWait(d time.Duration) string {
	minutes := max(1, int(d.Round(time.Minute)/time.Minute))
	s := "s"
	if minutes == 1 {
		s = ""
	}
	return fmt.Sprintf("You sent several reports in a row. Try again in %d minute%s.", minutes, s)
}

// readReport reads the form part by part, each up to its limit, and checks
// what it says. Never ParseMultipartForm, which keeps a big part in a file.
func readReport(r *http.Request) (*report, error) {
	bad := &reportRefused{http.StatusBadRequest, "Bad Request"}
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, bad
	}
	limits := map[string]int{"text": 4 * reportTextMax, "context": reportContextMax, "reply": reportReplyMax, "picture": reportPictureMax}
	got := map[string][]byte{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, unreadReport(r, err, bad)
		}
		name := part.FormName()
		limit, known := limits[name]
		if _, twice := got[name]; !known || twice {
			return nil, bad
		}
		if got[name], err = readReportPart(part, name, limit); err != nil {
			return nil, unreadReport(r, err, bad)
		}
	}
	return checkReport(got)
}

// unreadReport: err of reading r's form as apiReport takes it: over a limit
// or too slow is said, anything else is a form that isn't one (bad). How the
// body ended is asked of the body, whose http.MaxBytesReader keeps it: a
// part's header cut short is told as a bad header.
func unreadReport(r *http.Request, err error, bad *reportRefused) error {
	var refused *reportRefused
	_, ended := r.Body.Read(nil)
	switch {
	case errors.As(err, &refused):
		return err
	case tooLarge(ended):
		return ended
	case errors.Is(ended, os.ErrDeadlineExceeded):
		return reportTooSlow()
	}
	return bad
}

// readReportPart: a part's bytes, refused when it has more than limit.
func readReportPart(part *multipart.Part, name string, limit int) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(part, int64(limit)+1))
	if err != nil {
		return nil, err
	}
	if len(b) > limit {
		what := map[string]string{"text": "The text", "context": "What the page adds", "reply": "The reply address", "picture": "The picture"}[name]
		why := what + " is too long"
		if name == "picture" {
			why = what + " is too large: at most " + store.FormatSize(reportPictureMax)
		}
		return nil, &reportRefused{http.StatusRequestEntityTooLarge, why}
	}
	return b, nil
}

// checkReport: the report of the form's parts, or why it isn't one: a text,
// an address to answer to, and a picture that is one by its bytes.
func checkReport(got map[string][]byte) (*report, error) {
	refuse := func(why string) (*report, error) { return nil, &reportRefused{http.StatusBadRequest, why} }
	rep := &report{text: plainText(got["text"]), context: plainText(got["context"]), reply: strings.TrimSpace(string(got["reply"]))}
	switch {
	case rep.text == "":
		return refuse("Write what went wrong")
	case utf8.RuneCountInString(rep.text) > reportTextMax:
		return refuse(fmt.Sprintf("The text is too long: at most %d characters", reportTextMax))
	case !people.ValidEmail(rep.reply):
		return refuse("Give a mail address to answer to, like ann@example.org")
	}
	if len(got["picture"]) > 0 { // a file field left empty is an empty part
		rep.picture, rep.pictureType = got["picture"], http.DetectContentType(got["picture"])
		if !slices.Contains(reportPictures, rep.pictureType) {
			return refuse("The picture has to be a PNG, JPEG or WebP file")
		}
	}
	return rep, nil
}

// plainText: what was typed, as a mail's text: valid UTF-8, line ends "\n",
// no control character but a tab, no space around it.
func plainText(b []byte) string {
	s := strings.ReplaceAll(strings.ToValidUTF8(string(b), "\uFFFD"), "\r\n", "\n")
	return strings.TrimSpace(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) && c != '\n' && c != '\t' {
			return -1
		}
		return c
	}, s))
}

// mailReport mails the report of user, at the host asked for. Zonewiki's own
// lines come first, where nothing typed can stand in for them. A failure is
// logged without the mail server's words: they may quote the text or an
// address (store.MailFailure).
func (sv *Server) mailReport(asked, user string, rep *report) error {
	mail := sv.wk.Store.Cfg.Mail
	var b strings.Builder
	b.WriteString(sv.reportFacts(asked, user))
	b.WriteString("Reply to: " + rep.reply + "\n")
	b.WriteString("\n--- What the user wrote ---\n\n" + rep.text + "\n")
	if rep.context != "" {
		b.WriteString("\n--- From the browser ---\n\n" + rep.context + "\n")
	}
	err := sv.wk.Store.SendLetter(mail, store.Letter{To: mail.ReportTo, Subject: "Problem report from " + sv.reportHost(asked), Body: b.String(),
		ReplyTo: rep.reply, Picture: rep.picture, PictureType: rep.pictureType})
	if err != nil {
		oplog.Logf("a problem report couldn't be sent (%s)", store.MailFailure(err))
	}
	return err
}
