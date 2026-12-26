// Mail (docs/spec/deployment.md, Mail): Zonewiki sends a mail for sign-up
// (signup.go), to confirm an address (email.go), about a user's tasks
// (news's notify.go and digest.go) and with a problem a user reports
// (web's report.go), through the SMTP server the deployment names in
// ZONE_SMTP_HOST … (.env), or with ZONE_MAIL_SPOOL into a folder of the
// wiki (spool.go). Go's net/smtp, no dependency. The connection is
// encrypted unless ZONE_SMTP_TLS=none says otherwise: STARTTLS, which the
// server must offer (587), or TLS from the start (465).

package store

import (
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
)

// MailConfig: how Zonewiki sends mail: through an SMTP server, or into the
// wiki's mail folder (spool.go), which whoever runs Zonewiki sends from.
// Open to the doors as a type they are handed or fill.
//
//zone:door
type MailConfig struct {
	Spool          bool   // ZONE_MAIL_SPOOL: each mail is a file in .zone/outbox/
	Host           string // the SMTP server; "" and no Spool: Zonewiki sends no mail
	Port           int
	User, Password string // Password only with User: AUTH PLAIN
	From           string // the sender's address (ZONE_MAIL_FROM)
	TLS            string // "starttls", "tls" or "none"
	ReportTo       string // ZONE_REPORT_TO: who gets the problems users report; "": reports are off
}

// On: Zonewiki sends mail, one way or the other. What mail there is (the
// Notifications tab of Settings, sign-up) asks this.
func (m MailConfig) On() bool { return m.Spool || m.Host != "" }

// Reports: users can report a problem: there is someone to mail it to, and
// a way to send mail. The dialog, its menu item and its route ask this.
func (m MailConfig) Reports() bool { return m.On() && m.ReportTo != "" }

// WarnReportsIdle logs, at the start, that ZONE_REPORT_TO does nothing
// where the deployment sends no mail.
func (m MailConfig) WarnReportsIdle() {
	if m.ReportTo != "" && !m.On() {
		oplog.Logf("ZONE_REPORT_TO does nothing without mail: no one can report a problem. " +
			"Set ZONE_SMTP_HOST and ZONE_MAIL_FROM, or ZONE_MAIL_SPOOL (see .env.example), or take ZONE_REPORT_TO out")
	}
}

// LoadMail reads how Zonewiki sends mail (loadMailWay) and ZONE_REPORT_TO,
// or says what is wrong with them.
// What it reads holds the mail's credentials: no door asks it.
func LoadMail(getenv func(string) string) (MailConfig, error) {
	m, err := loadMailWay(getenv)
	if err != nil {
		return m, err
	}
	m.ReportTo = strings.TrimSpace(getenv("ZONE_REPORT_TO"))
	if m.ReportTo != "" && !people.ValidEmail(m.ReportTo) {
		return m, fmt.Errorf("ZONE_REPORT_TO=%s isn't an address (e.g. help@example.org)", m.ReportTo)
	}
	return m, nil
}

// loadMailWay reads ZONE_MAIL_SPOOL, or ZONE_SMTP_HOST, _PORT, _USER,
// _PASSWORD, _TLS and ZONE_MAIL_FROM, or says what is wrong with them.
//
//zone:complex 24
func loadMailWay(getenv func(string) string) (MailConfig, error) {
	if people.Truthy(getenv("ZONE_MAIL_SPOOL")) {
		for _, key := range []string{"ZONE_SMTP_HOST", "ZONE_SMTP_PORT", "ZONE_SMTP_USER", "ZONE_SMTP_PASSWORD", "ZONE_SMTP_TLS", "ZONE_MAIL_FROM"} {
			if getenv(key) != "" {
				return MailConfig{}, fmt.Errorf("ZONE_MAIL_SPOOL and %s are both set: Zonewiki sends mail through a server "+
					"(ZONE_SMTP_HOST …) or puts it in the wiki's mail folder (ZONE_MAIL_SPOOL), not both", key)
			}
		}
		return MailConfig{Spool: true}, nil
	}
	m := MailConfig{Host: strings.TrimSpace(getenv("ZONE_SMTP_HOST")), User: getenv("ZONE_SMTP_USER"),
		Password: getenv("ZONE_SMTP_PASSWORD"), From: strings.TrimSpace(getenv("ZONE_MAIL_FROM")),
		TLS: strings.ToLower(strings.TrimSpace(getenv("ZONE_SMTP_TLS")))}
	port := strings.TrimSpace(getenv("ZONE_SMTP_PORT"))
	if m.Host == "" {
		for _, key := range []string{"ZONE_SMTP_PORT", "ZONE_SMTP_USER", "ZONE_SMTP_PASSWORD", "ZONE_SMTP_TLS", "ZONE_MAIL_FROM"} {
			if getenv(key) != "" {
				return m, fmt.Errorf("%s is set, but ZONE_SMTP_HOST isn't: set the mail server's name too", key)
			}
		}
		return m, nil
	}
	if port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return m, fmt.Errorf("ZONE_SMTP_PORT=%s isn't a port (e.g. 587)", port)
		}
		m.Port = n
	}
	switch {
	case m.TLS == "" && m.Port == 465:
		m.TLS = "tls"
	case m.TLS == "":
		m.TLS = "starttls"
	case m.TLS != "starttls" && m.TLS != "tls" && m.TLS != "none":
		return m, fmt.Errorf("ZONE_SMTP_TLS=%s isn't known: use starttls (the default), tls or none", m.TLS)
	}
	if m.Port == 0 {
		m.Port = 587
		if m.TLS == "tls" {
			m.Port = 465
		}
	}
	if m.Password != "" && m.User == "" {
		return m, errors.New("ZONE_SMTP_PASSWORD is set, but ZONE_SMTP_USER isn't: set the user it belongs to")
	}
	if m.From == "" {
		return m, errors.New("ZONE_SMTP_HOST is set, but ZONE_MAIL_FROM isn't: set the address Zonewiki's mail comes from " +
			"(e.g. ZONE_MAIL_FROM=wiki@example.org)")
	}
	if a, err := mail.ParseAddress(m.From); err != nil || a.Name != "" {
		return m, fmt.Errorf("ZONE_MAIL_FROM=%s isn't an address (e.g. wiki@example.org)", m.From)
	}
	return m, nil
}

// How long a mail may take: to connect, and in all.
var (
	mailDialTimeout = 20 * time.Second
	mailTimeout     = time.Minute
)

// Letter: what a mail says and to whom. ReplyTo and Picture are a problem
// report's (SendLetter); every other mail is a text alone.
// Open to the doors as a type they are handed or fill.
//
//zone:door
type Letter struct {
	To, Subject, Body string
	ReplyTo           string // a checked address (people.ValidEmail), or ""
	Picture           []byte // a picture sent along, or nil
	PictureType       string // with Picture: image/png, image/jpeg or image/webp
}

// SendMail sends a plain-text mail to the address to.
// Open to web for its mail, no page.
//
//zone:door web
func (st *Store) SendMail(m MailConfig, to, subject, body string) error {
	return st.SendLetter(m, Letter{To: to, Subject: subject, Body: body})
}

// mailError: why a mail didn't go out, and the step it failed at, a fixed
// word of Zonewiki's (MailFailure).
type mailError struct {
	step string
	err  error
}

func (e *mailError) Error() string { return e.err.Error() }
func (e *mailError) Unwrap() error { return e.err }

// MailFailure: what SendLetter's err says without anyone else's words: the
// step it failed at and, where the mail server refused, its reply code. For
// the log of a mail whose text and addresses mustn't be in it: a server's
// answer may quote them.
// Open to the doors as a pure function.
//
//zone:door
func MailFailure(err error) string {
	step := "mail folder" // SpoolMail's, but for a full folder
	var at *mailError
	if errors.As(err, &at) {
		step = at.step
	}
	var reply *textproto.Error
	if errors.As(err, &reply) {
		return fmt.Sprintf("%s, reply code %d", step, reply.Code)
	}
	return step
}

// SendLetter sends l: through the SMTP server, or as a file in the wiki's
// mail folder (SpoolMail).
// Open to web for its mail, no page.
//
//zone:complex 16
//zone:door web
func (st *Store) SendLetter(m MailConfig, l Letter) error {
	if m.Spool {
		return st.SpoolMail(l)
	}
	to := l.To
	if m.Host == "" {
		return &mailError{"no mail server", errors.New("Zonewiki has no mail server (ZONE_SMTP_HOST)")}
	}
	addr := net.JoinHostPort(m.Host, strconv.Itoa(m.Port))
	failed := func(step, doing string, err error) error {
		return &mailError{step, fmt.Errorf("mail server %s: %s%w", addr, doing, err)}
	}
	dialer := &net.Dialer{Timeout: mailDialTimeout}
	tlsConfig := &tls.Config{ServerName: m.Host, MinVersion: tls.VersionTLS12}
	var conn net.Conn
	var err error
	if m.TLS == "tls" {
		conn, err = tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
	} else {
		conn, err = dialer.Dial("tcp", addr)
	}
	if err != nil {
		return failed("connection", "", err)
	}
	_ = conn.SetDeadline(time.Now().Add(mailTimeout))
	c, err := smtp.NewClient(conn, m.Host)
	if err != nil {
		conn.Close()
		return failed("greeting", "", err)
	}
	defer c.Close()
	if m.TLS == "starttls" {
		if ok, _ := c.Extension("STARTTLS"); !ok {
			return &mailError{"no STARTTLS", fmt.Errorf("mail server %s doesn't offer STARTTLS: use ZONE_SMTP_TLS=tls for port 465, "+
				"or none for a server that takes mail unencrypted", addr)}
		}
		if err := c.StartTLS(tlsConfig); err != nil {
			return failed("STARTTLS", "STARTTLS: ", err)
		}
	}
	if m.User != "" {
		// PlainAuth refuses to send the password unencrypted, except to
		// this machine.
		if err := c.Auth(smtp.PlainAuth("", m.User, m.Password, m.Host)); err != nil {
			return failed("signing in", "signing in as "+m.User+": ", err)
		}
	}
	if err := c.Mail(m.From); err != nil {
		return failed("sender", "from "+m.From+": ", err)
	}
	if err := c.Rcpt(to); err != nil {
		return failed("recipient", "to "+to+": ", err)
	}
	w, err := c.Data()
	if err != nil {
		return failed("text", "", err)
	}
	if _, err := w.Write([]byte(st.mailMessage(m.From, l))); err != nil {
		return failed("text", "", err)
	}
	if err := w.Close(); err != nil {
		return failed("text", "", err)
	}
	_ = c.Quit() // the server has the mail: how it says goodbye changes nothing
	return nil
}

// mailMessage: the mail's headers and what it says (net/smtp turns its line
// ends into CRLF). from, l.To and l.ReplyTo are checked addresses; the
// subject is Zonewiki's, encoded when it isn't ASCII. With a picture it is
// two parts, the text and the picture, whose file name is made here.
func (st *Store) mailMessage(from string, l Letter) string {
	_, domain, _ := strings.Cut(from, "@")
	var b strings.Builder
	head := func(name, value string) { b.WriteString(name + ": " + value + "\n") }
	head("From", from)
	head("To", l.To)
	if l.ReplyTo != "" {
		head("Reply-To", l.ReplyTo)
	}
	head("Subject", mime.QEncoding.Encode("utf-8", l.Subject))
	head("Date", st.Now().Format(time.RFC1123Z))
	head("Message-ID", "<"+randomHex(12)+"@"+domain+">")
	head("MIME-Version", "1.0")
	head("Auto-Submitted", "auto-generated")
	if l.Picture == nil {
		b.WriteString(textPart(l.Body))
		return b.String()
	}
	// Random, so no text can hold it and end its part.
	boundary := randomHex(24)
	head("Content-Type", "multipart/mixed; boundary="+boundary)
	b.WriteString("\n--" + boundary + "\n" + textPart(l.Body) + "--" + boundary + "\n")
	name := "screenshot." + strings.TrimPrefix(l.PictureType, "image/")
	head("Content-Type", l.PictureType)
	head("Content-Transfer-Encoding", "base64")
	head("Content-Disposition", "attachment; filename="+name)
	b.WriteString("\n")
	for enc := base64.StdEncoding.EncodeToString(l.Picture); enc != ""; {
		n := min(76, len(enc))
		b.WriteString(enc[:n] + "\n")
		enc = enc[n:]
	}
	b.WriteString("--" + boundary + "--\n")
	return b.String()
}

// mailLineMax: the longest line a mail's text goes with as it is; a mail
// server need take no line over 998 bytes (RFC 5322).
const mailLineMax = 990

// textPart: a mail's text with the headers that say how it is written: as
// it is, or, with a line too long for a mail server, quoted-printable.
func textPart(body string) string {
	body = strings.ReplaceAll(body, "\r", "")
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	encoding := "8bit"
	for line := range strings.Lines(body) {
		if len(line) > mailLineMax {
			encoding = "quoted-printable"
			var b strings.Builder
			w := quotedprintable.NewWriter(&b)
			_, _ = w.Write([]byte(body)) // to memory: no error
			_ = w.Close()
			body = strings.ReplaceAll(b.String(), "\r", "")
			break
		}
	}
	return "Content-Type: text/plain; charset=utf-8\nContent-Transfer-Encoding: " + encoding + "\n\n" + body
}

// randomHex: n random bytes, in hex.
func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
