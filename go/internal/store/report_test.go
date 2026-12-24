package store

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// ZONE_REPORT_TO counts only where mail goes out, and has to be one address.
func TestLoadMailReportTo(t *testing.T) {
	t.Parallel()
	const to = "help@example.org"
	smtp := envMap{"ZONE_SMTP_HOST": "m", "ZONE_MAIL_FROM": "w@example.org", "ZONE_REPORT_TO": to}
	for name, c := range map[string]struct {
		env     envMap
		reports bool
	}{
		"a mail server":   {smtp, true},
		"the mail folder": {envMap{"ZONE_MAIL_SPOOL": "1", "ZONE_REPORT_TO": " " + to + " "}, true},
		"no mail":         {envMap{"ZONE_REPORT_TO": to}, false},
		"no address":      {envMap{"ZONE_MAIL_SPOOL": "1", "ZONE_REPORT_TO": " "}, false},
	} {
		m, err := LoadMail(c.env.get)
		if err != nil || m.Reports() != c.reports || c.reports && m.ReportTo != to {
			t.Errorf("%s: %v %+v", name, err, m)
		}
	}
	for _, bad := range []string{"help", "Help <help@example.org>", "a@example.org, b@example.org", "a@example.org\nBcc: b@example.org"} {
		if _, err := LoadMail(envMap{"ZONE_MAIL_SPOOL": "1", "ZONE_REPORT_TO": bad}.get); err == nil || !strings.Contains(err.Error(), "ZONE_REPORT_TO=") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// The start's log says that ZONE_REPORT_TO does nothing without mail, and
// nothing where it does, or isn't set.
func TestWarnReportsIdle(t *testing.T) {
	for _, c := range []struct {
		m    MailConfig
		says bool
	}{{MailConfig{ReportTo: "help@example.org"}, true}, {MailConfig{ReportTo: "help@example.org", Spool: true}, false}, {MailConfig{}, false}} {
		if said := finishStderr(t, c.m.WarnReportsIdle); strings.Contains(said, "ZONE_REPORT_TO does nothing") != c.says {
			t.Errorf("%+v: %q", c.m, said)
		}
	}
}

// reportRead: a mail as its reader has it: the headers, the text and the
// parts after it.
func reportRead(t *testing.T, data string) (h mail.Header, text string, more []*multipart.Part, bodies [][]byte) {
	t.Helper()
	m, err := mail.ReadMessage(strings.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	plain := func(encoding string, r io.Reader) string {
		if encoding == "quoted-printable" {
			r = quotedprintable.NewReader(r)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	kind, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	if kind == "text/plain" {
		return m.Header, plain(m.Header.Get("Content-Transfer-Encoding"), m.Body), nil, nil
	}
	if kind != "multipart/mixed" {
		t.Fatalf("a mail of %s", kind)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	for i := 0; ; i++ {
		p, err := mr.NextRawPart()
		if err == io.EOF {
			return m.Header, text, more, bodies
		}
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			text = plain(p.Header.Get("Content-Transfer-Encoding"), p)
			continue
		}
		b, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, p))
		if err != nil {
			t.Fatal(err)
		}
		more, bodies = append(more, p), append(bodies, b)
	}
}

// A report through the mail server, as its reader gets it: the reply
// address, the text whole, whatever it holds, and the picture byte for byte
// under a name made here; without a picture a text alone.
func TestSendLetterReport(t *testing.T) {
	t.Parallel()
	st := startedStore(t, nil)
	texts := map[string]string{
		"short":        "It broke.\nGrüße\n",
		"a long line":  strings.Repeat("ü", 5000) + "\n.\nend\n",
		"like a part":  "--x\nContent-Type: text/html\n\n<b>no</b>\n--x--\n",
		"like headers": "Bcc: eve@example.org\n\nTo: eve@example.org\n",
	}
	picture := bytes.Repeat([]byte{0, 1, 0xff, '\n', '.', '\r'}, 400)
	for name, text := range texts {
		for _, withPicture := range []bool{false, true} {
			s := startStoreSMTP(t, false)
			l := Letter{To: "help@example.org", Subject: "Problem report from wiki", Body: text, ReplyTo: "ann@example.org"}
			if withPicture {
				l.Picture, l.PictureType = picture, "image/jpeg"
			}
			if err := st.SendLetter(s.config("none"), l); err != nil {
				t.Fatal(err)
			}
			s.mu.Lock()
			// A line's leading dot is doubled on its way (RFC 5321).
			data, cmds := strings.ReplaceAll(s.data, "\r\n..", "\r\n."), slices.Clone(s.commands)
			s.mu.Unlock()
			for line := range strings.Lines(data) {
				if len(line) > 1000 {
					t.Fatalf("%s: a line of %d bytes", name, len(line))
				}
			}
			h, got, parts, bodies := reportRead(t, data)
			if withPicture {
				got += "\n" // a part's last line end is its boundary's
			}
			if h.Get("Reply-To") != "ann@example.org" || h.Get("To") != "help@example.org" || h.Get("Bcc") != "" || got != text {
				t.Errorf("%s, a picture %v: %v %.80q", name, withPicture, h, got)
			}
			rcpts := slices.DeleteFunc(cmds, func(c string) bool { return !strings.HasPrefix(c, "RCPT") })
			if !slices.Equal(rcpts, []string{"RCPT TO:<help@example.org>"}) {
				t.Errorf("%s: %v", name, rcpts)
			}
			if !withPicture {
				if len(parts) != 0 {
					t.Errorf("%s: %d parts after the text", name, len(parts))
				}
				continue
			}
			if len(parts) != 1 || parts[0].FileName() != "screenshot.jpeg" || parts[0].Header.Get("Content-Type") != "image/jpeg" ||
				!bytes.Equal(bodies[0], picture) {
				t.Errorf("%s: the picture's part: %d parts", name, len(parts))
			}
		}
	}
}

// A report's file in the mail folder has its three fields more; any other
// mail's has the four alone, as whoever fetches them knows it.
func TestSpoolReport(t *testing.T) {
	t.Parallel()
	st := startedStore(t, nil)
	m := MailConfig{Spool: true}
	read := func() map[string]string {
		t.Helper()
		dir := filepath.Join(st.Cfg.Data, ".zone", "outbox")
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 1 {
			t.Fatalf("%v %v", files, err)
		}
		p := filepath.Join(dir, files[0].Name())
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]string // every value a string
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if err := st.SendMail(m, "ann@example.org", "Hello", "x"); err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got) != 4 || got["to"] == "" || got["subject"] == "" || got["body"] == "" || got["at"] == "" {
		t.Errorf("an ordinary mail: %v", got)
	}
	l := Letter{To: "help@example.org", Subject: "s", Body: "b", ReplyTo: "ann@example.org"}
	if err := st.SendLetter(m, l); err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got) != 5 || got["reply_to"] != "ann@example.org" {
		t.Errorf("a report: %v", got)
	}
	l.Picture, l.PictureType = []byte{0xff, 0xd8, 0xff, 0}, "image/jpeg"
	if err := st.SendLetter(m, l); err != nil {
		t.Fatal(err)
	}
	if got := read(); len(got) != 7 || got["picture"] != base64.StdEncoding.EncodeToString(l.Picture) || got["picture_type"] != "image/jpeg" {
		t.Errorf("a report with a picture: %v", got)
	}
}
