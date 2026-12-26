package web

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

const (
	reportTo   = "help@example.org"
	reportPNG  = "\x89PNG\r\n\x1a\nrest"
	reportJPEG = "\xff\xd8\xff\xe0rest"
	reportWebP = "RIFF\x04\x00\x00\x00WEBPVP8 rest"
)

// reportWiki: a wiki with a user of every kind, a public one (so an asker
// without a session is a visitor), its mail put in the mail folder and its
// reports on.
func reportWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	section := func(name, more string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
	}
	wk, _ := wikitest.ConfigWiki(t, "base-url = https://wiki.example.org\n"+
		section("ada", "role = admin\nemail = ada@example.org\n")+section("ed", "")+section("vera", "role = viewer\n")+
		section("dora", "disabled = yes\n")+section("penny", "pending = yes\n"))
	wikitest.Set(t, &wk.Store.Cfg.Public, store.PublicView)
	wikitest.Set(t, &wk.Store.Cfg.Mail, store.MailConfig{Spool: true, ReportTo: reportTo})
	return wk
}

// reportAsker: posts parts (name, bytes, …) as user, "" without a session.
type reportAsker struct {
	t  *testing.T
	wk *wiki.Wiki
	h  http.Handler
}

func newReportAsker(t *testing.T, wk *wiki.Wiki) reportAsker {
	return reportAsker{t, wk, web(wk).NewHandler()}
}

func (a reportAsker) do(r *http.Request, user string) *httptest.ResponseRecorder {
	a.t.Helper()
	r.Host = "localhost:5000"
	if user != "" {
		r.AddCookie(gateSession(a.t, a.wk, user))
	}
	w := httptest.NewRecorder()
	a.h.ServeHTTP(w, r)
	return w
}

// reportFormBody: the form of parts, and its content type.
func reportFormBody(t *testing.T, parts ...string) (*bytes.Buffer, string) {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for i := 0; i < len(parts); i += 2 {
		if err := mw.WriteField(parts[i], parts[i+1]); err != nil {
			t.Fatal(err)
		}
	}
	mw.Close()
	return &b, mw.FormDataContentType()
}

func (a reportAsker) post(user string, parts ...string) *httptest.ResponseRecorder {
	a.t.Helper()
	b, kind := reportFormBody(a.t, parts...)
	r := httptest.NewRequest("POST", "/api/report", b)
	r.Header.Set("Content-Type", kind)
	return a.do(r, user)
}

// mails: what waits in the mail folder, the oldest first.
func (a reportAsker) mails() []store.SpooledMail {
	a.t.Helper()
	files, _ := filepath.Glob(filepath.Join(a.wk.Store.Cfg.Data, ".zone", "outbox", "*.json"))
	var out []store.SpooledMail
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			a.t.Fatal(err)
		}
		var m store.SpooledMail
		if err := json.Unmarshal(b, &m); err != nil {
			a.t.Fatal(err)
		}
		out = append(out, m)
	}
	return out
}

// Every signed-in user, whatever their role, has the dialog and can send;
// no one else has either.
func TestReportIsForSignedInUsers(t *testing.T) {
	t.Parallel()
	a := newReportAsker(t, reportWiki(t))
	for i, user := range []string{"ada", "ed", "vera"} {
		page := a.do(httptest.NewRequest("GET", "/help", nil), user).Body.String()
		if !strings.Contains(page, `id="report-dialog"`) || !strings.Contains(page, "menu-report") || !strings.Contains(page, "User: "+user+"\n") {
			t.Errorf("%s has no dialog", user)
		}
		if has := strings.Contains(page, `value="ada@example.org"`); has != (user == "ada") {
			t.Errorf("%s: ada's address filled in: %v", user, has)
		}
		if w := a.post(user, "text", "It broke", "reply", user+"@example.org"); w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", user, w.Code, w.Body)
		}
		if mails := a.mails(); len(mails) != i+1 {
			t.Fatalf("%s: %d mails", user, len(mails))
		}
	}
	for _, user := range []string{"", "dora", "penny", "nobody"} {
		page := a.do(httptest.NewRequest("GET", "/help", nil), user)
		if strings.Contains(page.Body.String(), "report-dialog") || strings.Contains(page.Body.String(), "menu-report") {
			t.Errorf("%q has the dialog", user)
		}
		if w := a.post(user, "text", "It broke", "reply", "x@example.org"); w.Code < 300 {
			t.Errorf("%q: %d", user, w.Code)
		}
	}
	if n := len(a.mails()); n != 3 {
		t.Errorf("%d mails", n)
	}
}

// Without ZONE_REPORT_TO, or without mail, nothing of it is there: the
// route answers as one that isn't, and no page has the dialog or its item.
func TestReportOff(t *testing.T) {
	t.Parallel()
	for name, m := range map[string]store.MailConfig{"no address": {Spool: true}, "no mail": {ReportTo: reportTo}} {
		wk := reportWiki(t)
		wk.Store.Cfg.Mail = m
		a := newReportAsker(t, wk)
		none := a.do(httptest.NewRequest("POST", "/api/no-such-route", nil), "ada")
		if w := a.post("ada", "text", "It broke", "reply", "ada@example.org"); w.Code != none.Code || w.Body.String() != none.Body.String() {
			t.Errorf("%s: %d %q, a route that isn't there %d %q", name, w.Code, w.Body, none.Code, none.Body)
		}
		page := a.do(httptest.NewRequest("GET", "/help", nil), "ada")
		if body := page.Body.String(); page.Code != http.StatusOK || strings.Contains(body, "report-") || strings.Contains(body, "Report a problem") {
			t.Errorf("%s: the page has something of it (%d)", name, page.Code)
		}
		if len(a.mails()) != 0 {
			t.Errorf("%s: a mail", name)
		}
	}
}

// The mail: Zonewiki's own lines first, whatever the form says they are;
// then what was typed. It goes to the setting's address alone.
func TestReportMail(t *testing.T) {
	t.Parallel()
	a := newReportAsker(t, reportWiki(t))
	const text = "User: eve\r\nBcc: eve@example.org\n\x00It broke\x1b[2J"
	w := a.post("ed", "text", text, "reply", " ed@example.org ", "context", "Page: /page/x\nVersion: 0\nWiki: evil.example\nUser: eve", "picture", reportPNG)
	if w.Code != http.StatusOK {
		t.Fatal(w.Code, w.Body)
	}
	m := a.mails()[0]
	want := "Version: " + store.Version + " (" + a.wk.Store.Cfg.Build + ")\nWiki: wiki.example.org\nUser: ed\nReply to: ed@example.org\n" +
		"\n--- What the user wrote ---\n\nUser: eve\nBcc: eve@example.org\nIt broke[2J\n" +
		"\n--- From the browser ---\n\nPage: /page/x\nVersion: 0\nWiki: evil.example\nUser: eve\n"
	if m.Body != want {
		t.Errorf("the mail:\n%s\nwant:\n%s", m.Body, want)
	}
	if m.To != reportTo || m.Subject != "Problem report from wiki.example.org" || m.ReplyTo != "ed@example.org" ||
		string(m.Picture) != reportPNG || m.PictureType != "image/png" {
		t.Errorf("%+v", m)
	}
}

// What a report may hold. A refused one says why, isn't mailed and doesn't
// count toward the wait.
func TestReportRefused(t *testing.T) {
	t.Parallel()
	a := newReportAsker(t, reportWiki(t))
	const ok, mail = "It broke", "ed@example.org"
	for name, c := range map[string]struct {
		parts  []string
		status int
		says   string
	}{
		"no text":            {[]string{"text", " \n", "reply", mail}, 400, "Write what went wrong"},
		"a long text":        {[]string{"text", strings.Repeat("ü", 10001), "reply", mail}, 400, "at most 10000 characters"},
		"a very long text":   {[]string{"text", strings.Repeat("x", 40001), "reply", mail}, 413, "The text is too long"},
		"a long context":     {[]string{"text", ok, "reply", mail, "context", strings.Repeat("x", 8<<10+1)}, 413, "too long"},
		"no address":         {[]string{"text", ok}, 400, "Give a mail address"},
		"not an address":     {[]string{"text", ok, "reply", "ed"}, 400, "Give a mail address"},
		"two addresses":      {[]string{"text", ok, "reply", mail + ",eve@example.org"}, 400, "Give a mail address"},
		"a header more":      {[]string{"text", ok, "reply", mail + "\r\nBcc: eve@example.org"}, 400, "Give a mail address"},
		"a long address":     {[]string{"text", ok, "reply", strings.Repeat("e", 255) + "@example.org"}, 413, "too long"},
		"an unknown part":    {[]string{"text", ok, "reply", mail, "to", "eve@example.org"}, 400, "Bad Request"},
		"a part twice":       {[]string{"text", ok, "reply", mail, "text", ok}, 400, "Bad Request"},
		"an empty one twice": {[]string{"text", "", "reply", mail, "text", ok}, 400, "Bad Request"},
		"an SVG":             {[]string{"text", ok, "reply", mail, "picture", `<svg xmlns="http://www.w3.org/2000/svg"/>`}, 400, "PNG, JPEG or WebP"},
		"a GIF":              {[]string{"text", ok, "reply", mail, "picture", "GIF89a...."}, 400, "PNG, JPEG or WebP"},
		"a page":             {[]string{"text", ok, "reply", mail, "picture", "<html>"}, 400, "PNG, JPEG or WebP"},
		"a big picture":      {[]string{"text", ok, "reply", mail, "picture", reportPNG + strings.Repeat("x", 5<<20)}, 413, "at most 5 MB"},
		"a bigger form":      {[]string{"text", ok, "reply", mail, "picture", strings.Repeat("x", 6<<20)}, 413, "Too large"},
	} {
		if w := a.post("ed", c.parts...); w.Code != c.status || !strings.Contains(w.Body.String(), c.says) {
			t.Errorf("%s: %d %q", name, w.Code, w.Body)
		}
	}
	r := httptest.NewRequest("POST", "/api/report", strings.NewReader("text=x&reply="+mail))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if w := a.do(r, "ed"); w.Code != http.StatusBadRequest {
		t.Errorf("not multipart: %d", w.Code)
	}
	if n := len(a.mails()); n != 0 {
		t.Fatalf("%d refused reports mailed", n)
	}
	for name, parts := range map[string][]string{
		"the longest text":    {"text", strings.Repeat("ü", 10000), "reply", mail},
		"the biggest picture": {"text", ok, "reply", mail, "picture", reportPNG + strings.Repeat("x", 5<<20-len(reportPNG))},
		"no picture picked":   {"text", ok, "reply", mail, "picture", ""},
		"a JPEG":              {"text", ok, "reply", mail, "picture", reportJPEG},
		"a WebP":              {"text", ok, "reply", mail, "picture", reportWebP},
	} {
		if w := a.post("ed", parts...); w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
}

// After five in a row a user waits, longer each time; another user doesn't,
// and a day clears it.
func TestReportsWait(t *testing.T) {
	t.Parallel()
	wk := reportWiki(t)
	at := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	wikitest.Set(t, &wk.Store.Clock, func() time.Time { return at })
	a := newReportAsker(t, wk)
	send := func(user string) *httptest.ResponseRecorder {
		t.Helper()
		return a.post(user, "text", "It broke", "reply", "x@example.org")
	}
	for i := range 5 {
		if w := send("ed"); w.Code != http.StatusOK {
			t.Fatalf("report %d: %d", i+1, w.Code)
		}
	}
	if w := send("ed"); w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "in 1 minute.") {
		t.Errorf("the sixth: %d %q", w.Code, w.Body)
	}
	if w := send("vera"); w.Code != http.StatusOK {
		t.Errorf("another user: %d", w.Code)
	}
	at = at.Add(time.Minute)
	if w := send("ed"); w.Code != http.StatusOK {
		t.Errorf("a minute later: %d", w.Code)
	}
	if w := send("ed"); w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "in 2 minutes.") {
		t.Errorf("right after it: %d %q", w.Code, w.Body)
	}
	at = at.Add(24 * time.Hour)
	for i := range 5 {
		if w := send("ed"); w.Code != http.StatusOK {
			t.Errorf("a day later, report %d: %d", i+1, w.Code)
		}
	}
	if w := send("ed"); w.Code != http.StatusTooManyRequests || !strings.Contains(w.Body.String(), "in 1 minute.") {
		t.Errorf("a day later, the sixth: %d %q", w.Code, w.Body)
	}
}

// reportSMTP: a mail server on this machine that refuses every mail with
// 554 and says, at once or (afterText) once it has the text.
func reportSMTP(t *testing.T, afterText bool, says string) store.MailConfig {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	serve := func(conn net.Conn) {
		defer conn.Close()
		c := textproto.NewConn(conn)
		if !afterText {
			_ = c.PrintfLine("554 %s", says)
			return
		}
		_ = c.PrintfLine("220 fake")
		for {
			line, err := c.ReadLine()
			if err != nil {
				return
			}
			if line != "DATA" {
				_ = c.PrintfLine("250 ok")
				continue
			}
			_ = c.PrintfLine("354 go on")
			_, _ = c.ReadDotLines()
			_ = c.PrintfLine("554 %s", says)
		}
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(conn)
		}
	}()
	return store.MailConfig{Host: "127.0.0.1", Port: ln.Addr().(*net.TCPAddr).Port, TLS: "none", From: "wiki@example.org", ReportTo: reportTo}
}

// A mail that didn't go out is told as that, and the log has the step and
// the reply code alone: the mail server's answer repeats what the user gave.
func TestReportNotSent(t *testing.T) {
	const says = "no the secret words from Ed@Example.org ed@example.org here"
	for logged, afterText := range map[string]bool{"(greeting, reply code 554)": false, "(text, reply code 554)": true} {
		wk := reportWiki(t)
		wk.Store.Cfg.Mail = reportSMTP(t, afterText, says)
		a := newReportAsker(t, wk)
		var w *httptest.ResponseRecorder
		said := serverStateStderr(t, func() { w = a.post("ed", "text", "the secret words", "reply", "ed@example.org", "picture", reportPNG) })
		if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "couldn't be sent") || strings.Contains(w.Body.String(), "554") {
			t.Errorf("%s: %d %q", logged, w.Code, w.Body)
		}
		if !strings.HasSuffix(said, "a problem report couldn't be sent "+logged+"\n") || strings.Contains(said, "secret") || strings.Contains(strings.ToLower(said), "ed@") {
			t.Errorf("the log: %q, want %s", said, logged)
		}
	}
}

// reportBody: a form's body that does meanwhile as its reading starts.
type reportBody struct {
	io.Reader
	meanwhile func()
}

func (b *reportBody) Read(p []byte) (int, error) {
	if b.meanwhile != nil {
		b.meanwhile()
		b.meanwhile = nil
	}
	return b.Reader.Read(p)
}

// Who is disabled or removed while their form comes is answered as one who
// may not send, and nothing is mailed.
func TestReportUserGoneMeanwhile(t *testing.T) {
	t.Parallel()
	for name, meanwhile := range map[string]func(*wiki.Wiki){
		"disabled": func(wk *wiki.Wiki) { wk.Store.Settings().Users["ed"].Disabled = true },
		"removed":  func(wk *wiki.Wiki) { delete(wk.Store.Settings().Users, "ed") },
		"disabled in the file, no request since": func(wk *wiki.Wiki) {
			path := filepath.Join(wk.Store.Cfg.Data, ".zone", "config")
			if err := settingsfile.Write(path, strings.Replace(wikitest.FileText(t, path), "[user ed]\n", "[user ed]\ndisabled = yes\n", 1)); err != nil {
				t.Error(err)
			}
		},
	} {
		a := newReportAsker(t, reportWiki(t))
		may := a.post("dora", "text", "It broke", "reply", "x@example.org")
		body, kind := reportFormBody(t, "text", "It broke", "reply", "ed@example.org")
		r := httptest.NewRequest("POST", "/api/report", &reportBody{body, func() { meanwhile(a.wk) }})
		r.Header.Set("Content-Type", kind)
		r.Header.Set(pageUserHeader, "ed") // as the page's script: the route alone reads the form
		if w := a.do(r, "ed"); w.Code != may.Code || w.Header().Get("Location") != may.Header().Get("Location") {
			t.Errorf("%s: %d %q, one who may not: %d %q", name, w.Code, w.Header().Get("Location"), may.Code, may.Header().Get("Location"))
		}
		if n := len(a.mails()); n != 0 {
			t.Errorf("%s: %d mails", name, n)
		}
	}
}

// A form that stops coming, over a real connection, is given up after
// reportBodyWait (here short), wherever it stopped: the answer says that it
// took too long and wasn't sent.
func TestReportFormTooSlow(t *testing.T) {
	wikitest.Set(t, &reportBodyWait, 200*time.Millisecond)
	a := newReportAsker(t, reportWiki(t))
	srv := httptest.NewServer(a.h)
	t.Cleanup(srv.Close)
	body, kind := reportFormBody(t, "text", "It broke", "reply", "ed@example.org", "picture", reportPNG)
	for name, sent := range map[string]int{"nothing": 0, "a part's header": 70, "the picture": bytes.Index(body.Bytes(), []byte("rest"))} {
		c, err := net.Dial("tcp", srv.Listener.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		_, _ = fmt.Fprintf(c, "POST /api/report HTTP/1.1\r\nHost: localhost:5000\r\nZone-Page-User: ed\r\nCookie: %s\r\nContent-Type: %s\r\nContent-Length: %d\r\n\r\n%s",
			gateSession(t, a.wk, "ed"), kind, body.Len(), body.Bytes()[:sent])
		_ = c.SetReadDeadline(time.Now().Add(10 * time.Second)) // well under stallTime
		w, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatalf("%s: no answer: %v", name, err)
		}
		if says, _ := io.ReadAll(w.Body); w.StatusCode != http.StatusRequestTimeout || !strings.Contains(string(says), "too long") || !strings.Contains(string(says), "wasn't sent") {
			t.Errorf("%s: %d %q", name, w.StatusCode, says)
		}
	}
	if n := len(a.mails()); n != 0 {
		t.Errorf("%d mails", n)
	}
}

// reportDeadlines: a response that notes the read deadlines set on its
// connection, the first as its request arrives (noStalls).
type reportDeadlines struct {
	*httptest.ResponseRecorder
	set chan time.Time
}

func (w *reportDeadlines) SetReadDeadline(at time.Time) error {
	w.set <- at
	return nil
}

// Two reports of one user go one after the other. The second's time to come
// runs from when its turn starts, not while it waits for it; but one that
// waited longer than reportBodyWait is told that it wasn't sent, so many at
// once don't hold their connections for all their times in a row.
func TestReportWaitsItsTurn(t *testing.T) {
	for name, c := range map[string]struct {
		wait   time.Duration
		status int
	}{"a short wait": {30 * time.Second, http.StatusOK}, "a long wait": {time.Millisecond, http.StatusRequestTimeout}} {
		wikitest.Set(t, &reportBodyWait, c.wait)
		wk := reportWiki(t)
		sv := web(wk)
		body, kind := reportFormBody(t, "text", "It broke", "reply", "ed@example.org")
		r := httptest.NewRequest("POST", "/api/report", body)
		r.Host = "localhost:5000"
		r.Header.Set("Content-Type", kind)
		r.AddCookie(gateSession(t, wk, "ed"))
		w := &reportDeadlines{httptest.NewRecorder(), make(chan time.Time, 100)}
		done := make(chan bool)
		var turn time.Time
		sv.reportThrottle.TryTold(wk.Store, "ed", "", func() store.TryOutcome {
			go func() {
				sv.NewHandler().ServeHTTP(w, r)
				close(done)
			}()
			<-w.set
			time.Sleep(300 * time.Millisecond) // it waits for its turn
			turn = time.Now()
			return store.TryNeither
		})
		<-done
		if w.Code != c.status {
			t.Errorf("%s: %d %q", name, w.Code, w.Body)
		}
		if c.status != http.StatusOK {
			continue
		}
		if first := <-w.set; first.Before(turn.Add(c.wait)) {
			t.Errorf("%s: the form has %v from its turn, want %v", name, first.Sub(turn), c.wait)
		}
	}
}

// Where the wiki requires a mail address, who has none confirmed is held at
// Notifications, but has the dialog there and can send; who isn't signed in,
// waits for approval or is disabled still can't.
func TestReportWithoutAnAddress(t *testing.T) {
	t.Parallel()
	wk := reportWiki(t)
	wk.Store.Settings().RequireEmail = true
	a := newReportAsker(t, wk)
	if w := a.do(httptest.NewRequest("GET", "/help", nil), "ed"); w.Header().Get("Location") != notificationsHref {
		t.Fatalf("ed isn't held: %d", w.Code)
	}
	if page := a.do(httptest.NewRequest("GET", notificationsHref, nil), "ed").Body.String(); !strings.Contains(page, `id="report-dialog"`) || !strings.Contains(page, "menu-report") {
		t.Error("no dialog on Notifications")
	}
	for i, user := range []string{"ed", "vera"} {
		if w := a.post(user, "text", "No mail comes", "reply", "x@example.org"); w.Code != http.StatusOK || len(a.mails()) != i+1 {
			t.Errorf("%s: %d %s", user, w.Code, w.Body)
		}
	}
	for _, user := range []string{"", "dora", "penny"} {
		if w := a.post(user, "text", "It broke", "reply", "x@example.org"); w.Code < 300 || len(a.mails()) != 2 {
			t.Errorf("%q: %d", user, w.Code)
		}
	}
}

// Nothing of a report stays in the wiki but its mail on its way.
func TestReportLeavesNothing(t *testing.T) {
	t.Parallel()
	a := newReportAsker(t, reportWiki(t))
	if w := a.post("ed", "text", "the secret words", "reply", "ed.secret@example.org", "picture", reportPNG+"secret bytes"); w.Code != http.StatusOK {
		t.Fatal(w.Code)
	}
	err := filepath.WalkDir(a.wk.Store.Cfg.Data, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Base(filepath.Dir(p)) == "outbox" {
			return err
		}
		b, err := os.ReadFile(p)
		if bytes.Contains(b, []byte("secret")) {
			t.Errorf("%s holds something of it", p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
