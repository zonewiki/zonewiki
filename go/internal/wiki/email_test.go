package wiki

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// ZONE_MAIL_SPOOL is a way to send mail by itself: with it mail is on, and
// a mail server beside it is refused.
func TestLoadMailSpool(t *testing.T) {
	m, err := LoadMail(envMap{"ZONE_MAIL_SPOOL": "1"}.get)
	if err != nil || !m.Spool || !m.On() || m.Host != "" {
		t.Errorf("spool: %v %+v", err, m)
	}
	if m, _ := LoadMail(envMap{}.get); m.On() {
		t.Error("mail is on with nothing set")
	}
	if m, _ := LoadMail(envMap{"ZONE_SMTP_HOST": "m", "ZONE_MAIL_FROM": "w@example.org"}.get); !m.On() || m.Spool {
		t.Errorf("a server: %+v", m)
	}
	for _, key := range []string{"ZONE_SMTP_HOST", "ZONE_SMTP_PASSWORD", "ZONE_MAIL_FROM"} {
		_, err := LoadMail(envMap{"ZONE_MAIL_SPOOL": "yes", key: "x"}.get)
		if err == nil || !strings.Contains(err.Error(), "ZONE_MAIL_SPOOL and "+key+" are both set") {
			t.Errorf("%s beside the folder: %v", key, err)
		}
	}
}

// A mail in the folder: one line of subject, no carriage return, a name
// that sorts by its time; the 501st is dropped and said so.
func TestSpoolMail(t *testing.T) {
	wk := testWiki(t, nil)
	at := time.Date(2026, 11, 25, 19, 32, 48, 5, time.UTC)
	set(t, &wk.Clock, func() time.Time { return at })
	if err := wk.SpoolMail("bob@example.org", "Two\r\nBcc: x@example.org lines", "Hello\r\nthere\n"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(wk.Cfg.Data, ".zone", "outbox")
	files, _ := os.ReadDir(dir)
	if len(files) != 1 || !regexp.MustCompile(`^20261125T193248\.000000005Z-[0-9a-f]{16}\.json$`).MatchString(files[0].Name()) {
		t.Fatalf("files: %v", files)
	}
	b, _ := os.ReadFile(filepath.Join(dir, files[0].Name()))
	var m SpooledMail
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	want := SpooledMail{To: "bob@example.org", Subject: "Two Bcc: x@example.org lines", Body: "Hello\nthere\n", At: "2026-11-25T19:32:48Z"}
	if m != want {
		t.Errorf("mail = %+v, want %+v", m, want)
	}
	for i := 1; i < SpoolMax; i++ {
		at = at.Add(time.Second)
		if err := wk.SpoolMail("bob@example.org", "s", "b"); err != nil {
			t.Fatal(err)
		}
	}
	err := wk.SpoolMail("carol@example.org", "One too many", "b")
	if err == nil || !strings.Contains(err.Error(), "holds 500 mails that nobody fetched: dropped the mail to carol@example.org (One too many)") {
		t.Errorf("the 501st: %v", err)
	}
	if files, _ = os.ReadDir(dir); len(files) != SpoolMax {
		t.Errorf("%d files", len(files))
	}
	// Oldest first by name.
	if first, _ := os.ReadFile(filepath.Join(dir, files[0].Name())); !strings.Contains(string(first), "Two Bcc") {
		t.Errorf("the first file is %s", first)
	}
}
