package store

import (
	"strings"
	"testing"
)

// ZONE_MAIL_SPOOL is a way to send mail by itself: with it mail is on, and
// a mail server beside it is refused.
func TestLoadMailSpool(t *testing.T) {
	t.Parallel()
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
